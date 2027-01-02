#!/usr/bin/env python3
"""Everyday commands for working on apron-ask. The Makefile runs them.

    python3 scripts/dev.py <command> [arguments]

Every program is started from a list of arguments, never through a shell,
so no setting or file name is read as a command. Nothing secret is written
here, printed, or put on a command line: the key for the model's API is
passed on in the environment it came in, and the bot's token is read from
its file and handed to the container as an environment variable.

One command sends a secret somewhere, and it is the only one that asks
anything of a network itself: `renew` sends the bot's renewal key to the
address that APRON_RENEW_URL gives, over TLS, and puts the token it gets
in the bot's token file. The bot and its container never hold that key.

Settings, each from the environment, or from make's command line
(`make start APRON_ASK_ROOM=help`):

    APRON_SERVER_DIR   a checkout of apron-server-go    ../apron-server-go
    APRON_ASK_DEV_DIR  the local server's database      ~/.local/share/apron-ask-dev
    APRON_TOKEN_FILE   the bot's token                  ~/.config/apron-ask/bot.token
    APRON_ASK_CONFIG   the bot's configuration          ~/.config/apron-ask/config.toml
    APRON_URL          the server                       this machine, port 8080
    ANTHROPIC_API_KEY  the key for the model's API      (none)
    APRON_ASK_BOT_NAME the name the bot gives its account  (the account's own)
    APRON_ASK_DEBUG_ROOM the debug room, by id or title    (the configuration's)
    APRON_ASK_ANSWER   all, or addressed: only what is meant for the bot  (the configuration's)
    ONLY               for `eval`: ask only the questions with this text   (all of them)
    EVAL_MAX           for `eval`: the dollars a branch's evals may cost   0.50
    APRON_ASK_EVAL_DIR where what they have cost is kept       ~/.local/state/apron-ask-eval

and for `renew`, on a server that gives a bot short tokens:

    APRON_RENEW_URL       where it gives a new token for the renewal key  (none)
    APRON_RENEW_KEY_FILE  the renewal key, in a file of yours alone       (none)
    APRON_RENEW_KEY       or the key itself, in the environment           (none)
    APRON_RENEW_LIFETIME  how long the new token is to last               168h

and for the container alone:

    ENGINE             docker or podman                 docker when it answers
    APRON_ASK_NAME     the container's name             apron-ask
    APRON_ASK_VOLUME   the volume that holds its state  apron-ask-state
    APRON_ASK_ROOM     the room it answers in           ask
    APRON_ASK_ALLOW    the user_ids it answers          user_1
    DEPLOY             a deployment, whose file holds   (none)
                       the settings of one container
    APRON_ASK_DEPLOY_DIR  where those files are         ~/.config/apron-ask/deploy

A deployment is one container on one server. Its settings are in a file of
the owner's, outside the repository, so that they are not typed each time:
`make restart DEPLOY=demo` reads demo.env in that folder. The file says where the container runs and whom it answers, as NAME=value
lines, and holds no secret's value: the token stays in its own file, named
by APRON_TOKEN_FILE, the renewal key in the one that APRON_RENEW_KEY_FILE
names, and the key comes in the environment as always.

It needs python3 and nothing beyond its standard library.
"""

import http.client
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
HOME = Path.home()
STATE_IN_CONTAINER = "/var/lib/apron-ask"
# Where aprond listens unless told otherwise.
SERVER_ADDRESS = ("127.0.0.1", 8080)


def setting(name, default):
    """The environment's value of name, or default when it has none."""
    return os.environ.get(name) or str(default)


# Where the files of deployments are, one <name>.env each.
DEPLOY_DIR = Path(setting("APRON_ASK_DEPLOY_DIR", HOME / ".config/apron-ask/deploy"))
# What such a file may set: where a container runs and whom it answers.
DEPLOY_SETTINGS = (
    "APRON_URL",
    "APRON_TOKEN_FILE",
    "APRON_ASK_NAME",
    "APRON_ASK_VOLUME",
    "APRON_ASK_ROOM",
    "APRON_ASK_ALLOW",
    "APRON_ASK_BOT_NAME",
    "APRON_ASK_DEBUG_ROOM",
    "APRON_ASK_ANSWER",
    "APRON_RENEW_URL",
    "APRON_RENEW_KEY_FILE",
    "APRON_RENEW_LIFETIME",
)
# What it may not: these are secrets themselves.
DEPLOY_SECRETS = ("ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "APRON_TOKEN", "APRON_RENEW_KEY")


def stop(message):
    """Ends with a message and a failing status."""
    print(message, file=sys.stderr)
    sys.exit(1)


def deployment(path):
    """The settings in a deployment's file. A ValueError says what is wrong
    with the file, by the name of a setting and its line and never by its
    value: a server's address is not for a terminal or a log."""
    try:
        mode = path.stat().st_mode
    except OSError:
        raise ValueError(f"there is no file {path}") from None
    if mode & 0o077:
        raise ValueError(f"{path} can be read by others on this machine: `chmod 600` it")
    settings = {}
    for number, line in enumerate(path.read_text().splitlines(), 1):
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        name, found, value = line.partition("=")
        name, value, where = name.strip(), value.strip(), f"{path}:{number}"
        if not found:
            raise ValueError(f"{where}: not a NAME=value line")
        if name in DEPLOY_SECRETS:
            raise ValueError(f"{where}: {name} is a secret, and none goes in this file: give it in the environment")
        if name not in DEPLOY_SETTINGS:
            raise ValueError(f"{where}: {name} is not a setting of a deployment, which are " + ", ".join(DEPLOY_SETTINGS))
        if name in settings:
            raise ValueError(f"{where}: {name} is set twice")
        # The value is taken as it is, but for quotes around the whole of
        # it: nothing in it is expanded, and no shell reads it.
        if len(value) >= 2 and value[0] == value[-1] and value[0] in "\"'":
            value = value[1:-1]
        if not value:
            raise ValueError(f"{where}: {name} has no value")
        if name in ("APRON_TOKEN_FILE", "APRON_RENEW_KEY_FILE"):
            value = str(Path(value).expanduser())
        settings[name] = value
    return settings


def deploy(name):
    """Puts the settings of the deployment called name into the environment."""
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]*", name):
        stop("DEPLOY names a deployment in lower-case letters, digits and dashes, such as demo")
    path = DEPLOY_DIR / f"{name}.env"
    if not path.is_file():
        there = sorted(found.stem for found in DEPLOY_DIR.glob("*.env")) if DEPLOY_DIR.is_dir() else []
        stop(f"there is no deployment {name}: its settings go in {path}" + (f" (there: {', '.join(there)})" if there else ""))
    try:
        settings = deployment(path)
    except ValueError as wrong:
        stop(str(wrong))
    for key, value in settings.items():
        # Neither wins over the other without a word: a variable left in
        # a shell would send the container to another room or server.
        if os.environ.get(key) not in (None, "", value):
            stop(f"{key} is set in the environment, and to something else in {path}: leave one of them out")
        os.environ[key] = value


DEPLOY = os.environ.get("DEPLOY", "")
if DEPLOY:
    deploy(DEPLOY)

SERVER_DIR = Path(setting("APRON_SERVER_DIR", ROOT.parent / "apron-server-go"))
DEV_DIR = Path(setting("APRON_ASK_DEV_DIR", HOME / ".local/share/apron-ask-dev"))
TOKEN_FILE = Path(setting("APRON_TOKEN_FILE", HOME / ".config/apron-ask/bot.token"))
CONFIG = Path(setting("APRON_ASK_CONFIG", HOME / ".config/apron-ask/config.toml"))
# What the evals of each branch have cost, and the dollars they may cost
# unless EVAL_MAX says another amount.
EVAL_DIR = Path(setting("APRON_ASK_EVAL_DIR", HOME / ".local/state/apron-ask-eval"))
EVAL_MAX = "0.50"
NAME = setting("APRON_ASK_NAME", "apron-ask")
VOLUME = setting("APRON_ASK_VOLUME", "apron-ask-state")
ROOM = setting("APRON_ASK_ROOM", "ask")
ALLOW = setting("APRON_ASK_ALLOW", "user_1")


def run(args, **options):
    """Runs a program in the repository and ends with its status if it fails."""
    done = subprocess.run([str(a) for a in args], cwd=options.pop("cwd", ROOT), **options)
    if done.returncode != 0:
        sys.exit(done.returncode)
    return done


def become(args, env=None, cwd=ROOT):
    """Replaces this process with a program, so that Ctrl-C reaches it alone."""
    program = shutil.which(str(args[0]))
    if program is None:
        stop(f"{args[0]} is not installed")
    os.chdir(cwd)
    os.execve(program, [str(a) for a in args], env or os.environ.copy())


# The code.


def check(_):
    """What CI checks of the code: gofmt, go vet, go test -race, and this script's tests."""
    listed = run(["gofmt", "-l", "."], capture_output=True, text=True).stdout.strip()
    if listed:
        stop("Not gofmt'ed:\n" + listed)
    run(["go", "vet", "./..."])
    run(["go", "test", "-race", "./..."])
    run([sys.executable, "-I", "-B", Path(__file__).with_name("test_dev.py")])


# From source, against a server on this machine.


def local(what):
    """Ends when a deployment is named: its settings are a container's."""
    if DEPLOY:
        stop(f"DEPLOY is for the container's commands, such as `make restart`: {what} runs from source, with the state and configuration of this machine's bot")


def server(_):
    """Runs a local aprond in this terminal. It writes the bot's token."""
    local("the server")
    if not (SERVER_DIR / "cmd" / "aprond").is_dir():
        stop(f"{SERVER_DIR} is no checkout of apron-server-go: set APRON_SERVER_DIR")
    # aprond writes a new token to the file before it listens. One that
    # then finds the port taken leaves a token there that the server which
    # holds the port does not take, and no bot can sign in.
    try:
        socket.create_connection(SERVER_ADDRESS, timeout=1).close()
    except OSError:
        pass
    else:
        stop("a server is listening on %s:%d already: stop it first, with Ctrl-C where it runs" % SERVER_ADDRESS)
    DEV_DIR.mkdir(parents=True, exist_ok=True)
    TOKEN_FILE.parent.mkdir(parents=True, exist_ok=True)
    become(
        ["go", "run", "./cmd/aprond", "--store", f"sqlite:{DEV_DIR / 'aprond.db'}", "--admin-token-file", TOKEN_FILE],
        cwd=SERVER_DIR,
    )


def budgeted(arguments, env, branch, day, folder):
    """The arguments of one of the bot's commands, with the eval told where
    what this branch's evals have cost is kept, and the most they may cost:
    it asks nothing more once that is reached. A branch stands for a pull
    request. main, and a checkout of no branch, are counted by the day."""
    if arguments[:1] != ["eval"]:
        return arguments
    work = branch if branch and branch not in ("main", "HEAD") else f"{branch or 'HEAD'}-{day}"
    kept = folder / (re.sub(r"[^A-Za-z0-9._-]", "_", work) + ".usd")
    return ["eval", f"--spent={kept}", f"--max-usd={env.get('EVAL_MAX') or EVAL_MAX}", *arguments[1:]]


def narrowed(arguments, env):
    """The arguments of one of the bot's commands, with the eval narrowed to
    the questions that have the text of ONLY in them."""
    if arguments[:1] == ["eval"] and env.get("ONLY"):
        return ["eval", "--only=" + env["ONLY"], *arguments[1:]]
    return arguments


def bot(arguments):
    """Runs the bot from source, or one of its commands (tokens, eval, trace)."""
    local("the bot")
    env = os.environ.copy()
    env.setdefault("APRON_URL", "ws://127.0.0.1:8080/ws")
    if not env.get("APRON_TOKEN"):
        env["APRON_TOKEN_FILE"] = str(TOKEN_FILE)
    arguments = narrowed(arguments, env)
    if arguments[:1] == ["eval"]:
        branch = said(["git", "rev-parse", "--abbrev-ref", "HEAD"])
        arguments = budgeted(arguments, env, branch, time.strftime("%Y-%m-%d"), EVAL_DIR)
    become(["go", "run", "./cmd/apron-ask", "-config", CONFIG, *arguments], env=env)


# As a container.


def engine():
    """The program that runs containers: ENGINE, docker when it answers, else podman."""
    named = os.environ.get("ENGINE")
    if named:
        if shutil.which(named) is None:
            stop(f"{named} is not installed")
        return named
    if shutil.which("docker") and subprocess.run(["docker", "info"], capture_output=True).returncode == 0:
        return "docker"
    if shutil.which("podman"):
        return "podman"
    stop("neither docker nor podman is here to run a container")


def listed(tool, *more):
    """What the engine lists of the container named NAME, as text."""
    done = subprocess.run([tool, "ps", *more, "--filter", f"name=^{NAME}$"], capture_output=True, text=True)
    if done.returncode != 0:
        stop(done.stderr.strip() or f"{tool} could not list its containers")
    return done.stdout.strip()


def image(_):
    """Builds the image of this tree and prints its name."""
    print(build(engine()))


def build(tool):
    done = run([ROOT / "deploy" / "build.sh"], env={**os.environ, "ENGINE": tool}, stdout=subprocess.PIPE, text=True)
    return done.stdout.strip().splitlines()[-1]


def settled():
    """Ends unless the environment says what a container needs besides the bot's token."""
    env = os.environ
    if env.get("APRON_URL"):
        # Another server than the one on this machine. Its room and people are
        # not the local ones, and its state is not the local bot's, so none of
        # the defaults for those is right there: each has to be said.
        needed = ("APRON_ASK_ROOM", "APRON_ASK_ALLOW", "APRON_ASK_NAME", "APRON_ASK_VOLUME")
        missing = [name for name in needed if not env.get(name)]
        if missing:
            stop(
                "APRON_URL is set, so this is not the server on this machine: set "
                + ", ".join(missing)
                + " too (the room, the user_ids it answers, and a container name and a volume of its own)"
            )
    if not env.get("ANTHROPIC_API_KEY"):
        stop("ANTHROPIC_API_KEY is not set: give it in the environment of this command")


def secrets(tool):
    """The environment the container takes its secrets from, or the end when one is missing."""
    settled()
    env = os.environ.copy()
    if not env.get("APRON_TOKEN"):
        if not TOKEN_FILE.is_file():
            stop(f"there is no token at {TOKEN_FILE}: `make server` writes one")
        env["APRON_TOKEN"] = TOKEN_FILE.read_text().strip()
    # A container reaches a server on this machine by the engine's name for it.
    host = "host.containers.internal" if tool == "podman" else "host.docker.internal"
    env.setdefault("APRON_URL", f"ws://{host}:8080/ws")
    return env


def container(tool, name_of_image, detached):
    """The command that runs the container."""
    args = [tool, "run", "--rm", "--name", NAME, "--read-only", "-v", f"{VOLUME}:{STATE_IN_CONTAINER}"]
    if detached:
        args.append("-d")
    # Named without a value, a variable is taken from env: it is on no command line.
    for secret in ("APRON_URL", "APRON_TOKEN", "ANTHROPIC_API_KEY"):
        args += ["-e", secret]
    # The name the bot is to go by, its debug room and which messages it
    # answers, when one is given: taken from env the same way, as it is,
    # whatever spaces it holds.
    for given in ("APRON_ASK_BOT_NAME", "APRON_ASK_DEBUG_ROOM", "APRON_ASK_ANSWER"):
        if os.environ.get(given):
            args += ["-e", given]
    args += ["-e", f"APRON_ASK_ROOM={ROOM}", "-e", f"APRON_ASK_ALLOW={ALLOW}", name_of_image]
    return args


def start(_):
    """Builds the image and starts it as a container in the background."""
    tool = engine()
    if listed(tool, "-q"):
        stop(f"{NAME} is running: `make stop` first, or `make restart`")
    env = secrets(tool)  # before the build, which takes a while
    name_of_image = build(tool)
    run(container(tool, name_of_image, detached=True), env=env, stdout=subprocess.DEVNULL)
    # Its first lines say whether it is up. The container is removed when it
    # ends, and its log with it, so they are shown while they can be.
    following = subprocess.Popen([tool, "logs", "-f", NAME])
    time.sleep(4)
    following.terminate()
    following.wait()
    if not listed(tool, "-q"):
        stop(f"{NAME} did not stay up. What it said is above; `make foreground` runs it in this terminal.")
    print(f"{NAME} is running {name_of_image} in #{ROOM}: `make logs`, `make stop`")


def foreground(_):
    """Builds the image and runs it in this terminal, until Ctrl-C."""
    tool = engine()
    if listed(tool, "-q"):
        stop(f"{NAME} is running: `make stop` first")
    env = secrets(tool)
    become(container(tool, build(tool), detached=False), env=env)


def halt(_):
    """Stops the container. The engine removes it, and keeps the volume."""
    tool = engine()
    if not listed(tool, "-q"):
        print(f"{NAME} is not running")
        return
    run([tool, "stop", NAME], stdout=subprocess.DEVNULL)
    print(f"{NAME} is stopped")


def restart(arguments):
    """Stops the container, builds, and starts it again."""
    halt(arguments)
    start(arguments)


# A new token, on a server that gives a bot short ones.

# Why a server gave no token, by the status of its answer.
RENEW_REFUSALS = {
    400: "the server does not take the request: APRON_RENEW_LIFETIME may be more or less than it allows",
    401: "the server does not take the renewal key: it is unknown there, has expired or was revoked",
    403: "the server gives this bot no token: ask whoever runs it",
    429: "the server is asked too often: try again in a minute",
}


class NoRedirect(urllib.request.HTTPRedirectHandler):
    """An answer that sends the request on is not followed: the renewal key
    goes to the address it was set for, and to no other."""

    def redirect_request(self, *_):
        return None


def fresh(address, key, lifetime):
    """A new token for the bot, and the date it ends when the server gave
    one, asked for with the renewal key. A ValueError says why there is
    none, and names neither the address nor the key, nor anything the
    server said."""
    where = urllib.parse.urlsplit(address)
    here = where.hostname in ("127.0.0.1", "::1", "localhost")
    if where.scheme != "https" and not (where.scheme == "http" and here):
        raise ValueError("APRON_RENEW_URL is not an https address, and a renewal key is sent over nothing else")
    request = urllib.request.Request(
        address,
        data=json.dumps({"lifetime": lifetime}).encode(),
        method="POST",
        headers={"Authorization": f"Bearer {key}", "Content-Type": "application/json", "Accept": "application/json", "User-Agent": "apron-ask"},
    )
    # A server on this machine is asked directly, whatever proxy is set.
    handlers = [NoRedirect()] + ([urllib.request.ProxyHandler({})] if here else [])
    try:
        with urllib.request.build_opener(*handlers).open(request, timeout=30) as answer:
            body = answer.read(1 << 16)
    except urllib.error.HTTPError as refused:
        refused.close()
        raise ValueError(RENEW_REFUSALS.get(refused.code, f"the server answered with status {refused.code}")) from None
    except (OSError, http.client.HTTPException) as failed:
        why = getattr(failed, "reason", failed)
        raise ValueError(f"the server could not be reached ({type(why).__name__})") from None
    try:
        found = json.loads(body)
        token, expires = found["token"], found.get("expires")
    except (ValueError, KeyError, TypeError, AttributeError):
        raise ValueError("the server's answer holds no token") from None
    if not isinstance(token, str) or not re.fullmatch(r"[\x21-\x7e]{8,4096}", token):
        raise ValueError("the server's answer holds no token")
    # The date is the server's text: printed only when it reads as a date.
    if not isinstance(expires, str) or not re.fullmatch(r"[0-9][0-9TZ:.+-]{9,39}", expires):
        expires = ""
    return token, expires


def renewal_key():
    """The bot's renewal key, from the environment or from a file that only its owner may read."""
    key, named = os.environ.get("APRON_RENEW_KEY"), os.environ.get("APRON_RENEW_KEY_FILE")
    if not key:
        if not named:
            stop("neither APRON_RENEW_KEY nor APRON_RENEW_KEY_FILE is set: the bot's renewal key, or the file that holds it")
        path = Path(named).expanduser()
        if not path.is_file():
            stop(f"there is no renewal key at {path}")
        if path.stat().st_mode & 0o077:
            stop(f"{path} can be read by others on this machine: `chmod 600` it")
        key = path.read_text().strip()
    if not re.fullmatch(r"[\x21-\x7e]+", key):
        stop("the renewal key is to be one line, with no space in it")
    return key


def renew(arguments):
    """Gets the bot a new token with its renewal key, keeps it in the token file, and restarts the container with it."""
    address = os.environ.get("APRON_RENEW_URL")
    if not address:
        stop("APRON_RENEW_URL is not set: where the server gives a bot a new token for its renewal key")
    if not os.environ.get("APRON_TOKEN_FILE"):
        stop("APRON_TOKEN_FILE is not set: the file the new token goes in, which the container then starts with")
    if os.environ.get("APRON_TOKEN"):
        stop("APRON_TOKEN is set, and the container would start with it: leave it out, since the new token goes in the file that APRON_TOKEN_FILE names")
    lifetime = setting("APRON_RENEW_LIFETIME", "168h")
    if not re.fullmatch(r"[1-9][0-9]{0,3}h", lifetime):
        stop("APRON_RENEW_LIFETIME is a number of hours, such as 168h")
    key = renewal_key()
    if not TOKEN_FILE.parent.is_dir():
        stop(f"there is no folder {TOKEN_FILE.parent} to keep the token in")
    if TOKEN_FILE.exists() and TOKEN_FILE.stat().st_mode & 0o077:
        stop(f"{TOKEN_FILE} can be read by others on this machine: `chmod 600` it")
    # What the restart needs is looked at first, so that no token is asked
    # for that no container would start with.
    engine()
    settled()
    try:
        token, expires = fresh(address, key, lifetime)
    except ValueError as why:
        stop(f"no new token: {why}. The token file and the container are as they were.")
    try:
        # Made for its owner alone where there is none; one that is there
        # keeps its mode, which was looked at above.
        with os.fdopen(os.open(TOKEN_FILE, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as file:
            file.write(token + "\n")
    except OSError as failed:
        stop(f"the new token could not be written to {TOKEN_FILE} ({type(failed).__name__}): run this again")
    print(f"a new token is in {TOKEN_FILE}" + (f", good until {expires}" if expires else ""), flush=True)
    restart(arguments)


def logs(_):
    """Follows the container's log. Ctrl-C leaves it running."""
    become([engine(), "logs", "-f", "--tail", "50", NAME])


def status(_):
    """Says whether the container runs, and from which image."""
    print(listed(engine(), "--format", "{{.Names}}: {{.Status}}, {{.Image}}") or f"{NAME} is not running")


def zone():
    """This machine's time zone by name, for a container to print times in; None when it can't be told."""
    if os.environ.get("TZ"):
        return os.environ["TZ"]
    try:
        link = os.readlink("/etc/localtime")
    except OSError:
        return None
    _, found, name = link.partition("zoneinfo/")
    return name if found else None


def ctrace(arguments):
    """Lists the container's answers, or prints one: its traces are in the volume."""
    tool = engine()
    # The engine makes a volume that is named and not there, which would
    # leave an empty one behind and say that there are no traces.
    if subprocess.run([tool, "volume", "inspect", VOLUME], capture_output=True).returncode != 0:
        stop(f"there is no volume {VOLUME}: the container has not run here, or APRON_ASK_VOLUME names another")
    # The image the container runs has the command; with none running, the
    # image of this tree. It runs once, beside the bot or without it, and
    # with the volume mounted so that it can write nothing there.
    name_of_image = listed(tool, "--format", "{{.Image}}") or build(tool)
    args = [tool, "run", "--rm", "--read-only", "-v", f"{VOLUME}:{STATE_IN_CONTAINER}:ro"]
    if zone():
        args += ["-e", f"TZ={zone()}"]
    args += ["-e", f"APRON_ASK_ROOM={ROOM}", "-e", f"APRON_ASK_ALLOW={ALLOW}", name_of_image, "trace", *arguments]
    become(args)


# The image, checked.


def pins():
    """The repositories and commits of deploy/sources.env."""
    found = {}
    for line in (ROOT / "deploy" / "sources.env").read_text().splitlines():
        name, is_setting, value = line.strip().partition("=")
        if is_setting and not name.startswith("#"):
            found[name] = value
    return found


def tried(tool, name, *command):
    """Runs the image once, read-only, with no key, token or server: how it
    ended, and what it said."""
    args = [tool, "run", "--rm", "--read-only", "-e", "APRON_ASK_ROOM=ask", "-e", "APRON_ASK_ALLOW=someone", name, *command]
    done = subprocess.run(args, capture_output=True, text=True)
    return done.returncode, (done.stdout + done.stderr).strip()


def check_image(tool, name):
    """Ends unless the image is one to run. CI checks its image with this."""

    def good(passed, what, output=""):
        if not passed:
            stop(f"{name}: {what}" + (f"\n{output}" if output else ""))
        print(f"  ok  {what}")

    about = subprocess.run([tool, "image", "inspect", name, "--format", "{{json .Config}}"], capture_output=True, text=True)
    if about.returncode != 0:
        stop(f"there is no image {name}")
    config = json.loads(about.stdout)
    good(config.get("User") == "nonroot", "it does not run as root")
    code, output = tried(tool, name, "trace")
    good(code == 0 and output == "There are no traces yet.", "the bot runs in it, read-only", output)
    code, output = tried(tool, name, "version")
    pinned, made = pins(), r", made 20[0-9-]+ [0-9:]+ UTC"
    knows = (
        code == 0
        and re.search(r"tui-docs.*: commit " + pinned["TUI_REF"][:12] + made, output)
        and re.search(r"server: commit " + pinned["SERVER_REF"][:12] + made, output)
        and re.search(r"protocol: commit [0-9a-f]{12}" + made, output)
    )
    good(knows, "it knows which commits it answers from, and when they were made", output)
    # The origin of each repository is in the image, which the links under
    # an answer are made from.
    linked = re.search(r"on GitHub, where a reference can be linked: .*\btui-docs\b.*\bserver\b", output)
    good(linked, "it can link a reference to its lines on GitHub", output)
    version = (config.get("Labels") or {}).get("org.opencontainers.image.version")
    if version:
        good(output.splitlines()[0] == f"apron-ask {version}", f"it says that it is {version}", output)
    # No key for the model's API. It gets this far only after it has opened
    # every folder of sources, so they are in the image.
    code, output = tried(tool, name)
    good(code != 0 and "the model's API cannot be used" in output, "it does not start without a key", output)


def smoke(arguments):
    """Checks an image as CI does: the one named, or this tree's, built first."""
    tool = engine()
    name = arguments[0] if arguments else build(tool)
    check_image(tool, name)
    print(f"{name} is good")


# A version.


def said(args, **options):
    """What a program prints, or None when it fails."""
    done = subprocess.run([str(a) for a in args], cwd=ROOT, capture_output=True, text=True, **options)
    return done.stdout.strip() if done.returncode == 0 else None


def news(changes, version):
    """The part of CHANGES.md for a version: what is under its heading."""
    part, inside = [], False
    for line in changes.splitlines():
        if line.startswith("## "):
            inside = line.strip() == f"## {version}"
        elif inside:
            part.append(line)
    return "\n".join(part).strip()


def checked(arguments):
    """The version named and what to say of it in its tag, or the end when
    main is not ready to be released as it. It changes nothing."""
    version = arguments[0] if arguments else ""
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", version):
        stop("name the version, such as `make release VERSION=v0.2.0`")

    def good(passed, what, otherwise):
        if not passed:
            stop(f"not ready: {otherwise}")
        print(f"  ok  {what}")

    good(said(["git", "rev-parse", "--abbrev-ref", "HEAD"]) == "main", "on main", "a version is made of main: `git switch main`")
    good(said(["git", "status", "--porcelain"]) == "", "nothing uncommitted", "the working tree has changes that are not committed")
    quiet = {**os.environ, "GIT_TERMINAL_PROMPT": "0"}
    good(said(["git", "fetch", "--quiet", "--tags", "origin"], env=quiet) is not None, "read origin", "origin could not be read")
    head = said(["git", "rev-parse", "HEAD"])
    good(head and head == said(["git", "rev-parse", "origin/main"]), "main is what origin has", "main is not at origin/main: `git pull`")
    good(said(["git", "rev-parse", "-q", "--verify", f"refs/tags/{version}"]) is None, f"no tag {version} yet", f"there is a tag {version} already")
    part = news((ROOT / "cmd" / "apron-ask" / "CHANGES.md").read_text(), version)
    good(part, f"CHANGES.md says what is new in {version}", f"cmd/apron-ask/CHANGES.md has no part headed \"## {version}\"")
    # Every version takes the newest docs and code.
    pinned = pins()
    for repo, ref in (("TUI_REPO", "TUI_REF"), ("SERVER_REPO", "SERVER_REF")):
        newest = (said(["git", "ls-remote", pinned[repo], "HEAD"], env={**quiet, "GIT_CONFIG_GLOBAL": os.devnull}) or "").split("\t")[0]
        good(re.fullmatch(r"[0-9a-f]{40}", newest), f"read the head of {pinned[repo]}", f"could not read the head of {pinned[repo]}")
        good(newest == pinned[ref], f"{ref} is the newest commit", f"deploy/sources.env is behind {pinned[repo]}: `make bump` on a branch, and merge that first")
    # What CI said of this commit, as the pull request's checks are named.
    runs = said(["gh", "api", f"repos/{{owner}}/{{repo}}/commits/{head}/check-runs"])
    good(runs is not None, "asked GitHub for the checks", "GitHub could not be asked for the checks of this commit: `gh auth status`")
    passed = {run["name"] for run in json.loads(runs)["check_runs"] if run["conclusion"] == "success"}
    for check in ("ci-ok", "codeql-ok"):
        good(check in passed, f"{check} passed on {head[:7]}", f"{check} has not passed on {head[:7]}: wait for it, or look at it")
    return version, f"apron-ask {version}\n\n{part}\n"


def ready(arguments):
    """Says whether main can be released as the version named. It changes nothing."""
    version, _ = checked(arguments)
    print(f"main is ready to be {version}: `make release VERSION={version}`")


def release(arguments):
    """Tags main as the version named, signed, pushes the tag, and builds and checks the image."""
    version, message = checked(arguments)
    run(["git", "tag", "-s", version, "-F", "-"], input=message, text=True)
    print(f"  ok  tagged {version}, signed")
    if subprocess.run(["git", "push", "--quiet", "origin", f"refs/tags/{version}"], cwd=ROOT).returncode != 0:
        stop(f"the tag {version} is made here and not pushed: `git push origin {version}` when origin answers")
    print(f"  ok  pushed the tag {version}")
    tool = engine()
    name = build(tool)
    if name != f"apron-ask:{version}":
        stop(f"the image built is {name}, not apron-ask:{version}")
    check_image(tool, name)
    print(f"{name} is built and good. To run it: `make restart`, with DEPLOY=<name> for a deployment.")


COMMANDS = {
    "check": check,
    "server": server,
    "bot": bot,
    "image": image,
    "start": start,
    "foreground": foreground,
    "stop": halt,
    "restart": restart,
    "renew": renew,
    "logs": logs,
    "status": status,
    "ctrace": ctrace,
    "smoke": smoke,
    "ready": ready,
    "release": release,
}


def main(arguments):
    if not arguments or arguments[0] not in COMMANDS:
        print(__doc__.strip().split("\n\n")[1].strip(), file=sys.stderr)
        for name, command in COMMANDS.items():
            print(f"  {name:11} {command.__doc__.splitlines()[0]}", file=sys.stderr)
        sys.exit(2)
    try:
        COMMANDS[arguments[0]](arguments[1:])
    except KeyboardInterrupt:
        sys.exit(130)


if __name__ == "__main__":
    main(sys.argv[1:])
