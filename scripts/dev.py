#!/usr/bin/env python3
"""Everyday commands for working on apron-ask. The Makefile runs them.

    python3 scripts/dev.py <command> [arguments]

Every program is started from a list of arguments, never through a shell,
so no setting or file name is read as a command. Nothing secret is written
here, printed, or put on a command line: the key for the model's API is
passed on in the environment it came in, and the bot's token is read from
its file and handed to the container as an environment variable.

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

and for the container alone:

    ENGINE             docker or podman                 docker when it answers
    APRON_ASK_NAME     the container's name             apron-ask
    APRON_ASK_VOLUME   the volume that holds its state  apron-ask-state
    APRON_ASK_ROOM     the room it answers in           ask
    APRON_ASK_ALLOW    the user_ids it answers          user_1

It needs python3 and nothing beyond its standard library.
"""

import os
import shutil
import socket
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
HOME = Path.home()
STATE_IN_CONTAINER = "/var/lib/apron-ask"
# Where aprond listens unless told otherwise.
SERVER_ADDRESS = ("127.0.0.1", 8080)


def setting(name, default):
    """The environment's value of name, or default when it has none."""
    return os.environ.get(name) or str(default)


SERVER_DIR = Path(setting("APRON_SERVER_DIR", ROOT.parent / "apron-server-go"))
DEV_DIR = Path(setting("APRON_ASK_DEV_DIR", HOME / ".local/share/apron-ask-dev"))
TOKEN_FILE = Path(setting("APRON_TOKEN_FILE", HOME / ".config/apron-ask/bot.token"))
CONFIG = Path(setting("APRON_ASK_CONFIG", HOME / ".config/apron-ask/config.toml"))
NAME = setting("APRON_ASK_NAME", "apron-ask")
VOLUME = setting("APRON_ASK_VOLUME", "apron-ask-state")
ROOM = setting("APRON_ASK_ROOM", "ask")
ALLOW = setting("APRON_ASK_ALLOW", "user_1")


def stop(message):
    """Ends with a message and a failing status."""
    print(message, file=sys.stderr)
    sys.exit(1)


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
    """What CI checks of the code: gofmt, go vet, go test -race."""
    listed = run(["gofmt", "-l", "."], capture_output=True, text=True).stdout.strip()
    if listed:
        stop("Not gofmt'ed:\n" + listed)
    run(["go", "vet", "./..."])
    run(["go", "test", "-race", "./..."])


# From source, against a server on this machine.


def server(_):
    """Runs a local aprond in this terminal. It writes the bot's token."""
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


def bot(arguments):
    """Runs the bot from source, or one of its commands (tokens, eval, trace)."""
    env = os.environ.copy()
    env.setdefault("APRON_URL", "ws://127.0.0.1:8080/ws")
    if not env.get("APRON_TOKEN"):
        env["APRON_TOKEN_FILE"] = str(TOKEN_FILE)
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


def secrets(tool):
    """The environment the container takes its secrets from, or the end when one is missing."""
    env = os.environ.copy()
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
    # The name the bot is to go by and its debug room, when one is given:
    # taken from env the same way, as it is, whatever spaces it holds.
    for given in ("APRON_ASK_BOT_NAME", "APRON_ASK_DEBUG_ROOM"):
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


COMMANDS = {
    "check": check,
    "server": server,
    "bot": bot,
    "image": image,
    "start": start,
    "foreground": foreground,
    "stop": halt,
    "restart": restart,
    "logs": logs,
    "status": status,
    "ctrace": ctrace,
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
