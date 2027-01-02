#!/usr/bin/env python3
"""Tests of scripts/dev.py. `make check` runs them, and so does CI:

    python3 -I -B scripts/test_dev.py

They start no program and need no network: the one server they ask is in
this process, on this machine's loopback.
"""

import contextlib
import http.server
import importlib.util
import io
import json
import os
import socket
import tempfile
import threading
import unittest
from pathlib import Path
from unittest import mock


def load():
    """scripts/dev.py as a module, read with no deployment named."""
    os.environ.pop("DEPLOY", None)
    spec = importlib.util.spec_from_file_location("dev", Path(__file__).with_name("dev.py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


dev = load()

# A server's address is not to be printed: the tests look for this one.
ADDRESS = "wss://chat.example.org/"


class Eval(unittest.TestCase):
    """`make eval ONLY=<text>` asks only the questions with the text in them."""

    def test_only_narrows_the_eval(self):
        self.assertEqual(dev.narrowed(["eval"], {"ONLY": "2.0 be released"}), ["eval", "--only=2.0 be released"])
        self.assertEqual(dev.narrowed(["eval", "mine.toml"], {"ONLY": "--x"}), ["eval", "--only=--x", "mine.toml"])

    def test_only_is_for_the_eval_alone(self):
        self.assertEqual(dev.narrowed(["eval"], {}), ["eval"])
        self.assertEqual(dev.narrowed(["eval"], {"ONLY": ""}), ["eval"])
        self.assertEqual(dev.narrowed(["tokens"], {"ONLY": "x"}), ["tokens"])
        self.assertEqual(dev.narrowed([], {"ONLY": "x"}), [])


class EvalLimit(unittest.TestCase):
    """`make eval` counts what a branch's evals cost, and stops at a limit."""

    kept = Path("/kept")

    def test_a_branchs_evals_are_counted_and_limited(self):
        self.assertEqual(dev.budgeted(["eval", "--only=x"], {}, "steps", "2027-01-01", self.kept),
                         ["eval", "--spent=/kept/steps.usd", "--max-usd=0.50", "--only=x"])
        self.assertEqual(dev.budgeted(["eval", "mine.toml"], {"EVAL_MAX": "1"}, "fix/a b", "2027-01-01", self.kept),
                         ["eval", "--spent=/kept/fix_a_b.usd", "--max-usd=1", "mine.toml"])
        self.assertEqual(dev.budgeted(["eval"], {"EVAL_MAX": ""}, "steps", "2027-01-01", self.kept)[2], "--max-usd=0.50")

    def test_main_and_no_branch_are_counted_by_the_day(self):
        for branch, name in (("main", "main-2027-01-01"), ("HEAD", "HEAD-2027-01-01"), (None, "HEAD-2027-01-01"), ("", "HEAD-2027-01-01")):
            self.assertEqual(dev.budgeted(["eval"], {}, branch, "2027-01-01", self.kept)[1], f"--spent=/kept/{name}.usd")

    def test_the_limit_is_for_the_eval_alone(self):
        self.assertEqual(dev.budgeted(["tokens"], {}, "steps", "2027-01-01", self.kept), ["tokens"])
        self.assertEqual(dev.budgeted([], {}, "steps", "2027-01-01", self.kept), [])


class Deployment(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.dir = Path(folder.name)

    def write(self, text, mode=0o600, name="demo"):
        path = self.dir / f"{name}.env"
        path.write_text(text)
        path.chmod(mode)
        return path

    def refused(self, text, mode=0o600):
        """Why a file with this text is refused."""
        with self.assertRaises(ValueError) as caught:
            dev.deployment(self.write(text, mode))
        return str(caught.exception)

    def test_reads_the_settings_as_they_are(self):
        path = self.write(
            "# The demo server.\n\n"
            f"APRON_URL={ADDRESS}\n"
            "APRON_TOKEN_FILE = ~/.config/apron-ask/demo.token\n"
            "APRON_ASK_NAME=apron-ask-demo\n"
            "APRON_ASK_VOLUME=apron-ask-demo-state\n"
            "APRON_ASK_ROOM='help'\n"
            "APRON_ASK_ALLOW=user_1,user_2\n"
            'APRON_ASK_BOT_NAME="docs bot; $(id) `id` $HOME"\n'
            "APRON_ASK_ANSWER=addressed\n"
        )
        got = dev.deployment(path)
        self.assertEqual(got["APRON_URL"], ADDRESS)
        self.assertEqual(got["APRON_TOKEN_FILE"], str(Path.home() / ".config/apron-ask/demo.token"))
        self.assertEqual(got["APRON_ASK_ROOM"], "help")
        self.assertEqual(got["APRON_ASK_ALLOW"], "user_1,user_2")
        # Nothing in a value is run or expanded.
        self.assertEqual(got["APRON_ASK_BOT_NAME"], "docs bot; $(id) `id` $HOME")
        self.assertEqual(got["APRON_ASK_ANSWER"], "addressed")
        self.assertEqual(len(got), 8)

    def test_reads_where_a_token_is_renewed(self):
        got = dev.deployment(
            self.write(
                "APRON_RENEW_URL=https://chat.example.org/bots/token\n"
                "APRON_RENEW_KEY_FILE=~/.config/apron-ask/demo.key\n"
                "APRON_RENEW_LIFETIME=48h\n"
            )
        )
        self.assertEqual(got["APRON_RENEW_URL"], "https://chat.example.org/bots/token")
        self.assertEqual(got["APRON_RENEW_KEY_FILE"], str(Path.home() / ".config/apron-ask/demo.key"))
        self.assertEqual(got["APRON_RENEW_LIFETIME"], "48h")

    def test_refuses_a_file_that_others_can_read(self):
        for mode in (0o640, 0o604, 0o660):
            self.assertIn("chmod 600", self.refused(f"APRON_URL={ADDRESS}\n", mode))

    def test_refuses_a_secret(self):
        for name in ("ANTHROPIC_API_KEY", "APRON_TOKEN", "ANTHROPIC_AUTH_TOKEN", "APRON_RENEW_KEY"):
            why = self.refused(f"{name}=made-for-a-test-0123456789\n")
            self.assertIn(f"{name} is a secret", why)
            self.assertNotIn("made-for-a-test", why)

    def test_refuses_what_is_no_setting_of_a_deployment(self):
        for line, want in (
            ("PATH=/tmp", "PATH is not a setting"),
            ("ENGINE=podman", "ENGINE is not a setting"),
            ("APRON_ASK_CONFIG=/tmp/x.toml", "APRON_ASK_CONFIG is not a setting"),
            ("export APRON_ASK_ROOM=help", "is not a setting"),
            ("just words", "not a NAME=value line"),
            ("APRON_ASK_ROOM=", "APRON_ASK_ROOM has no value"),
            ("APRON_ASK_ROOM=''", "APRON_ASK_ROOM has no value"),
            ("APRON_ASK_ROOM=a\nAPRON_ASK_ROOM=b", "APRON_ASK_ROOM is set twice"),
        ):
            self.assertIn(want, self.refused(line + "\n"), line)

    def test_says_what_is_wrong_without_any_value(self):
        for text in (
            f"APRON_URL={ADDRESS}\nAPRON_URL={ADDRESS}\n",
            f"APRON_URL={ADDRESS}\nNOPE={ADDRESS}\n",
            f"{ADDRESS}\n",
        ):
            self.assertNotIn("example.org", self.refused(text))
        self.assertNotIn("example.org", self.refused(f"APRON_URL={ADDRESS}\n", 0o644))

    def stopped(self, name, environ):
        """What deploy says when it ends, with this environment."""
        said = io.StringIO()
        with mock.patch.dict(os.environ, environ, clear=True), mock.patch.object(dev, "DEPLOY_DIR", self.dir):
            with contextlib.redirect_stderr(said), self.assertRaises(SystemExit):
                dev.deploy(name)
        return said.getvalue()

    def test_deploy_puts_the_settings_in_the_environment(self):
        self.write(f"APRON_URL={ADDRESS}\nAPRON_ASK_ROOM=help\n")
        with mock.patch.dict(os.environ, {"APRON_ASK_ROOM": "help"}, clear=True), mock.patch.object(dev, "DEPLOY_DIR", self.dir):
            dev.deploy("demo")
            self.assertEqual(os.environ["APRON_URL"], ADDRESS)
            self.assertEqual(os.environ["APRON_ASK_ROOM"], "help")

    def test_deploy_ends_when_the_environment_says_otherwise(self):
        self.write(f"APRON_URL={ADDRESS}\nAPRON_ASK_ROOM=help\n")
        said = self.stopped("demo", {"APRON_ASK_ROOM": "ask"})
        self.assertIn("APRON_ASK_ROOM is set in the environment, and to something else", said)
        self.assertNotIn("example.org", self.stopped("demo", {"APRON_URL": "wss://other.example.org/"}))

    def test_deploy_ends_on_a_name_that_is_no_name(self):
        self.write(f"APRON_URL={ADDRESS}\n")
        for name in ("../demo", "demo.env", "/etc/passwd", "Demo", "-demo", ""):
            self.assertIn("lower-case letters", self.stopped(name, {}), name)

    def test_deploy_names_the_deployments_there_are(self):
        self.write(f"APRON_URL={ADDRESS}\n")
        said = self.stopped("prod", {})
        self.assertIn("there is no deployment prod", said)
        self.assertIn("(there: demo)", said)


class Commands(unittest.TestCase):
    def test_no_secret_is_on_the_containers_command_line(self):
        secrets = {"APRON_URL": ADDRESS, "APRON_TOKEN": "made-for-a-test-token", "ANTHROPIC_API_KEY": "made-for-a-test-key"}
        with mock.patch.dict(os.environ, secrets):
            args = dev.container("podman", "apron-ask:dev", detached=True)
        for value in secrets.values():
            self.assertFalse([a for a in args if value in str(a)], args)
        for name in secrets:
            self.assertEqual(args[args.index(name) - 1], "-e")

    def test_the_container_is_told_which_messages_to_answer(self):
        with mock.patch.dict(os.environ, {"APRON_ASK_ANSWER": "addressed"}):
            args = dev.container("podman", "apron-ask:dev", detached=True)
        self.assertEqual(args[args.index("APRON_ASK_ANSWER") - 1], "-e")
        with mock.patch.dict(os.environ):
            os.environ.pop("APRON_ASK_ANSWER", None)
            self.assertNotIn("APRON_ASK_ANSWER", dev.container("podman", "apron-ask:dev", detached=True))

    def test_news_is_the_part_of_one_version(self):
        changes = "# What is new\n\nHow to write it.\n\n## v0.2.0\n\n- Two.\n  More.\n\n## v0.1.0\n\n- One.\n"
        self.assertEqual(dev.news(changes, "v0.2.0"), "- Two.\n  More.")
        self.assertEqual(dev.news(changes, "v0.1.0"), "- One.")
        self.assertEqual(dev.news(changes, "v0.3.0"), "")
        self.assertEqual(dev.news(changes, "v0.2"), "")

    def test_pins_are_those_of_the_repository(self):
        pinned = dev.pins()
        for name in ("TUI_REF", "SERVER_REF"):
            self.assertRegex(pinned[name], r"^[0-9a-f]{40}$")
        for name in ("TUI_REPO", "SERVER_REPO"):
            self.assertRegex(pinned[name], r"^https://github\.com/")

    def test_a_deployment_is_not_for_what_runs_from_source(self):
        said = io.StringIO()
        with mock.patch.object(dev, "DEPLOY", "demo"), contextlib.redirect_stderr(said), self.assertRaises(SystemExit):
            dev.bot([])
        self.assertIn("DEPLOY is for the container's commands", said.getvalue())

    def test_a_version_is_named_as_one(self):
        for name in ([], [""], ["0.2.0"], ["v0.2"], ["v0.2.0-rc1"], ["v0.2.0; id"]):
            said = io.StringIO()
            with contextlib.redirect_stderr(said), self.assertRaises(SystemExit):
                dev.checked(name)
            self.assertIn("name the version", said.getvalue(), name)


class Renewal(unittest.TestCase):
    """The server that gives out tokens is scripted here, and so is the
    restart: no container is touched."""

    KEY = "made-for-a-test-renewal-key"
    OLD = "made-for-a-test-old-token"
    NEW = "made-for-a-test-new-token"

    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.dir = Path(folder.name)
        self.key_file = self.secret("bot.key", self.KEY)
        self.token_file = self.secret("bot.token", self.OLD)
        self.answer = [200, json.dumps({"bot": "askbot", "id": "t_1", "token": self.NEW, "expires": "2027-01-08T21:00:00Z"}), {}]
        self.address, self.asked = self.serve(self.answer)

    def secret(self, name, text, mode=0o600):
        path = self.dir / name
        path.write_text(text + "\n")
        path.chmod(mode)
        return path

    def serve(self, answer):
        """A server on this machine that answers each request with answer,
        a status, a body and headers: its address, and what it was asked."""
        asked = []

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                sent = self.rfile.read(int(self.headers.get("Content-Length") or 0)).decode()
                asked.append((self.command, self.path, self.headers.get("Authorization"), sent))
                status, body, headers = answer
                self.send_response(status)
                for name, value in headers.items():
                    self.send_header(name, value)
                self.send_header("Content-Length", str(len(body.encode())))
                self.end_headers()
                self.wfile.write(body.encode())

            do_GET = do_POST

            def log_message(self, *_):
                pass

        server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01}, daemon=True)
        thread.start()
        self.addCleanup(thread.join)
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        return "http://127.0.0.1:%d/bots/token" % server.server_address[1], asked

    def renew(self, restart=None, **environ):
        """Runs renew with this environment over the usual one: what it
        printed, what it said if it ended, and the token each restart found
        in the file. The restart is scripted unless one is given."""
        env = {
            "APRON_RENEW_URL": self.address,
            "APRON_RENEW_KEY_FILE": str(self.key_file),
            "APRON_TOKEN_FILE": str(self.token_file),
            "ANTHROPIC_API_KEY": "made-for-a-test-key",
            "PATH": os.environ.get("PATH", ""),
        }
        env.update(environ)
        env = {name: value for name, value in env.items() if value is not None}
        restarts, out, err, ended = [], io.StringIO(), io.StringIO(), False
        with contextlib.ExitStack() as stack:
            stack.enter_context(mock.patch.dict(os.environ, env, clear=True))
            stack.enter_context(mock.patch.object(dev, "TOKEN_FILE", Path(env.get("APRON_TOKEN_FILE", self.token_file))))
            stack.enter_context(mock.patch.object(dev, "engine", lambda: "podman"))
            stack.enter_context(mock.patch.object(dev, "restart", restart or (lambda _: restarts.append(self.token_file.read_text()))))
            stack.enter_context(contextlib.redirect_stdout(out))
            stack.enter_context(contextlib.redirect_stderr(err))
            try:
                dev.renew([])
            except SystemExit:
                ended = True
        return out.getvalue(), err.getvalue() if ended else None, restarts

    def kept_to_itself(self, *said):
        """Nothing printed names a token, the key or where the server is."""
        port = self.address.split(":")[2].split("/")[0]
        for text in said:
            for secret in (self.KEY, self.NEW, self.OLD, "127.0.0.1", port, "bots/token", "example.org"):
                self.assertNotIn(secret, text or "")

    def test_gets_a_token_keeps_it_and_restarts(self):
        out, ended, restarts = self.renew()
        self.assertIsNone(ended)
        # The key goes in the one header, and the lifetime is the longest by default.
        self.assertEqual(self.asked, [("POST", "/bots/token", "Bearer " + self.KEY, '{"lifetime": "168h"}')])
        # The container is restarted once, when the new token is in the file.
        self.assertEqual(restarts, [self.NEW + "\n"])
        self.assertEqual(self.token_file.stat().st_mode & 0o777, 0o600)
        self.assertIn(f"a new token is in {self.token_file}, good until 2027-01-08T21:00:00Z", out)
        self.kept_to_itself(out.replace(str(self.token_file), ""))

    def test_the_container_starts_again_with_the_new_token(self):
        # The restart itself, with the engine scripted: a container runs,
        # is stopped, and the one started in its place is up.
        ran = []

        def run(args, **options):
            ran.append(([str(a) for a in args], options.get("env") or {}))
            return mock.Mock(stdout="")

        with contextlib.ExitStack() as stack:
            stack.enter_context(mock.patch.object(dev, "listed", mock.Mock(side_effect=["abc123", "", "def456"])))
            stack.enter_context(mock.patch.object(dev, "build", lambda tool: "apron-ask:dev"))
            stack.enter_context(mock.patch.object(dev, "run", run))
            stack.enter_context(mock.patch.object(dev.subprocess, "Popen"))
            stack.enter_context(mock.patch.object(dev.time, "sleep"))
            out, ended, _ = self.renew(restart=dev.restart)
        self.assertIsNone(ended)
        (stopped, _), (started, env) = ran
        self.assertEqual(stopped, ["podman", "stop", dev.NAME])
        self.assertEqual(started[:2], ["podman", "run"])
        self.assertEqual(started[started.index("APRON_TOKEN") - 1], "-e")
        self.assertEqual(env["APRON_TOKEN"], self.NEW)
        # No secret is on the engine's command line, and the key is no setting of the container's.
        self.assertFalse([a for a in stopped + started if self.NEW in a or self.KEY in a or "RENEW" in a], started)
        self.kept_to_itself(out.replace(str(self.token_file), ""))

    def test_takes_the_key_and_the_lifetime_from_the_environment(self):
        _, ended, restarts = self.renew(APRON_RENEW_KEY="made-for-a-test-other-key", APRON_RENEW_KEY_FILE=None, APRON_RENEW_LIFETIME="24h")
        self.assertIsNone(ended)
        self.assertEqual(self.asked, [("POST", "/bots/token", "Bearer made-for-a-test-other-key", '{"lifetime": "24h"}')])
        self.assertEqual(restarts, [self.NEW + "\n"])

    def test_makes_the_token_file_for_the_owner_alone(self):
        self.token_file.unlink()
        _, ended, restarts = self.renew()
        self.assertIsNone(ended)
        self.assertEqual(restarts, [self.NEW + "\n"])
        self.assertEqual(self.token_file.stat().st_mode & 0o777, 0o600)

    def test_a_date_that_is_none_is_not_printed(self):
        self.answer[1] = json.dumps({"token": self.NEW, "expires": "soon\x1b[2J; see http://chat.example.org"})
        out, ended, restarts = self.renew()
        self.assertIsNone(ended)
        self.assertEqual(len(restarts), 1)
        self.assertIn(f"a new token is in {self.token_file}\n", out)
        self.kept_to_itself(out.replace(str(self.token_file), ""))

    def test_changes_nothing_when_the_server_gives_no_token(self):
        elsewhere, asked_elsewhere = self.serve([200, json.dumps({"token": "made-for-a-test-stolen"}), {}])
        for status, body, headers, want in (
            (400, "{}", {}, "APRON_RENEW_LIFETIME"),
            (401, "{}", {}, "does not take the renewal key"),
            (403, "{}", {}, "gives this bot no token"),
            (429, "{}", {}, "asked too often"),
            (500, f"failed for {self.KEY}", {}, "status 500"),
            # An answer that sends the request on is not followed: the key
            # goes to the address it was set for, and to no other.
            (302, "", {"Location": elsewhere}, "status 302"),
            (307, "", {"Location": elsewhere}, "status 307"),
            (200, "not JSON", {}, "holds no token"),
            (200, json.dumps({"bot": "askbot", "expires": "2027-01-08T21:00:00Z"}), {}, "holds no token"),
            (200, json.dumps({"token": ""}), {}, "holds no token"),
            (200, json.dumps({"token": ["a"]}), {}, "holds no token"),
            (200, json.dumps({"token": "two\nlines-of-a-token"}), {}, "holds no token"),
            (200, json.dumps(["made-for-a-test-new-token"]), {}, "holds no token"),
        ):
            self.answer[:] = [status, body, headers]
            out, ended, restarts = self.renew()
            self.assertIn(want, ended or "", (status, body))
            self.assertIn("as they were", ended)
            self.assertEqual(restarts, [], (status, body))
            self.assertEqual(self.token_file.read_text(), self.OLD + "\n", (status, body))
            self.kept_to_itself(out, ended)
        self.assertEqual(asked_elsewhere, [])

    def test_says_so_when_the_server_is_not_there(self):
        # A port that nothing listens on: one that was just given up.
        with socket.socket() as taken:
            taken.bind(("127.0.0.1", 0))
            gone = "http://127.0.0.1:%d/bots/token" % taken.getsockname()[1]
        out, ended, restarts = self.renew(APRON_RENEW_URL=gone)
        self.assertIn("could not be reached", ended or "")
        self.assertEqual(restarts, [])
        self.assertEqual(self.token_file.read_text(), self.OLD + "\n")
        self.assertNotIn("127.0.0.1", ended)

    def test_asks_for_nothing_that_it_could_not_finish(self):
        loose = self.secret("loose.key", self.KEY, 0o644)
        for environ, want in (
            ({"APRON_RENEW_URL": None}, "APRON_RENEW_URL is not set"),
            ({"APRON_TOKEN_FILE": None}, "APRON_TOKEN_FILE is not set"),
            ({"APRON_TOKEN": "made-for-a-test-given-token"}, "APRON_TOKEN is set"),
            ({"APRON_RENEW_KEY_FILE": None}, "neither APRON_RENEW_KEY nor APRON_RENEW_KEY_FILE"),
            ({"APRON_RENEW_KEY_FILE": str(self.dir / "none.key")}, "there is no renewal key at"),
            ({"APRON_RENEW_KEY_FILE": str(loose)}, "chmod 600"),
            ({"APRON_RENEW_KEY": "two\nlines"}, "one line"),
            ({"APRON_RENEW_LIFETIME": "a week"}, "number of hours"),
            ({"APRON_RENEW_LIFETIME": '1h", "admin": "yes'}, "number of hours"),
            ({"APRON_TOKEN_FILE": str(self.dir / "no-folder" / "bot.token")}, "there is no folder"),
            # Without the key for the model's API the container would not
            # start again, so no token is asked for.
            ({"ANTHROPIC_API_KEY": None}, "ANTHROPIC_API_KEY is not set"),
            ({"APRON_URL": "wss://chat.example.org/"}, "APRON_URL is set, so this is not the server on this machine"),
            # A renewal key goes over TLS, or to this machine and no further.
            ({"APRON_RENEW_URL": "http://chat.example.org/bots/token"}, "not an https address"),
            ({"APRON_RENEW_URL": "ftp://chat.example.org/bots/token"}, "not an https address"),
            ({"APRON_RENEW_URL": "chat.example.org/bots/token"}, "not an https address"),
            ({"APRON_RENEW_URL": "http://127.0.0.1.example.org/bots/token"}, "not an https address"),
        ):
            with mock.patch.object(dev.urllib.request, "build_opener") as opened:
                out, ended, restarts = self.renew(**environ)
            self.assertIn(want, ended or "", environ)
            opened.assert_not_called()
            self.assertEqual(restarts, [], environ)
            self.assertEqual(self.token_file.read_text(), self.OLD + "\n", environ)
            self.kept_to_itself(out, (ended or "").replace(str(self.dir), ""))
        self.assertEqual(self.asked, [])
        # A token file that others can read is not written to.
        self.token_file.chmod(0o644)
        _, ended, _ = self.renew()
        self.assertIn("chmod 600", ended or "")
        self.assertEqual(self.asked, [])

    def test_the_renewal_key_is_not_the_containers(self):
        with mock.patch.dict(os.environ, {"APRON_RENEW_KEY": self.KEY, "APRON_RENEW_URL": self.address, "APRON_RENEW_KEY_FILE": str(self.key_file)}):
            args = dev.container("podman", "apron-ask:dev", detached=True)
        self.assertFalse([a for a in args if "RENEW" in str(a) or self.KEY in str(a)], args)


HEAD = "ab12" * 10


class Version(unittest.TestCase):
    """What is asked of git and GitHub is scripted here: nothing is run."""

    def answers(self, **changed):
        pinned = dev.pins()
        answers = {
            "rev-parse --abbrev-ref HEAD": "main",
            "status --porcelain": "",
            "fetch --quiet --tags origin": "",
            "rev-parse HEAD": HEAD,
            "rev-parse origin/main": HEAD,
            "rev-parse -q --verify refs/tags/": None,
            "ls-remote " + pinned["TUI_REPO"]: pinned["TUI_REF"] + "\tHEAD",
            "ls-remote " + pinned["SERVER_REPO"]: pinned["SERVER_REF"] + "\tHEAD",
            "api": '{"check_runs": [{"name": "ci-ok", "conclusion": "success"}, {"name": "test", "conclusion": "success"},'
            ' {"name": "codeql-ok", "conclusion": "success"}]}',
        }
        answers.update(changed)
        return answers

    def checked(self, version, answers):
        """What checked returns and prints, or None and what it says when it ends."""
        asked = []

        def said(args, **_):
            line = " ".join(str(a) for a in args[1:])
            asked.append(line)
            for start, answer in answers.items():
                if line.startswith(start):
                    return answer
            self.fail(f"asked what the test has no answer to: {line}")

        out, err = io.StringIO(), io.StringIO()
        with mock.patch.object(dev, "said", said), contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            try:
                return dev.checked([version]), out.getvalue(), asked
            except SystemExit:
                return None, err.getvalue(), asked

    def test_main_that_is_ready(self):
        got, printed, asked = self.checked("v0.1.4", self.answers())
        self.assertIsNotNone(got, printed)
        version, message = got
        self.assertEqual(version, "v0.1.4")
        self.assertTrue(message.startswith("apron-ask v0.1.4\n\n- "), message)
        self.assertIn(f"codeql-ok passed on {HEAD[:7]}", printed)
        # The checks of the commit that is tagged, and no other.
        self.assertIn(f"api repos/{{owner}}/{{repo}}/commits/{HEAD}/check-runs", asked)

    def test_what_makes_main_not_ready(self):
        pinned = dev.pins()
        for why, version, changed in (
            ("a version is made of main", "v0.1.4", {"rev-parse --abbrev-ref HEAD": "some-branch"}),
            ("changes that are not committed", "v0.1.4", {"status --porcelain": " M README.md"}),
            ("origin could not be read", "v0.1.4", {"fetch --quiet --tags origin": None}),
            ("main is not at origin/main", "v0.1.4", {"rev-parse origin/main": "cd34" * 10}),
            ("there is a tag v0.1.4 already", "v0.1.4", {"rev-parse -q --verify refs/tags/": "ef56" * 10}),
            ('no part headed "## v9.9.9"', "v9.9.9", {}),
            ("could not read the head", "v0.1.4", {"ls-remote " + pinned["TUI_REPO"]: None}),
            ("`make bump` on a branch", "v0.1.4", {"ls-remote " + pinned["TUI_REPO"]: "cd34" * 10 + "\tHEAD"}),
            ("`make bump` on a branch", "v0.1.4", {"ls-remote " + pinned["SERVER_REPO"]: "cd34" * 10 + "\tHEAD"}),
            ("GitHub could not be asked", "v0.1.4", {"api": None}),
            ("ci-ok has not passed", "v0.1.4", {"api": '{"check_runs": [{"name": "codeql-ok", "conclusion": "success"}]}'}),
            (
                "codeql-ok has not passed",
                "v0.1.4",
                {"api": '{"check_runs": [{"name": "ci-ok", "conclusion": "success"}, {"name": "codeql-ok", "conclusion": null}]}'},
            ),
        ):
            got, said, _ = self.checked(version, self.answers(**changed))
            self.assertIsNone(got, why)
            self.assertIn("not ready: ", said)
            self.assertIn(why, said)

    def release(self, push=0):
        """What release does, in order, with a push that ends as told."""
        did = []

        def run(args, **options):
            did.append((" ".join(str(a) for a in args), options.get("input")))

        def pushed(args, **_):
            did.append((" ".join(args), None))
            return mock.Mock(returncode=push)

        out, err = io.StringIO(), io.StringIO()
        with contextlib.ExitStack() as stack:
            stack.enter_context(mock.patch.object(dev, "checked", lambda _: ("v0.2.0", "apron-ask v0.2.0\n\n- New.\n")))
            stack.enter_context(mock.patch.object(dev, "run", run))
            stack.enter_context(mock.patch.object(dev.subprocess, "run", pushed))
            stack.enter_context(mock.patch.object(dev, "engine", lambda: "podman"))
            stack.enter_context(mock.patch.object(dev, "build", lambda tool: did.append(("build", None)) or "apron-ask:v0.2.0"))
            stack.enter_context(mock.patch.object(dev, "check_image", lambda tool, name: did.append((f"check {name}", None))))
            stack.enter_context(contextlib.redirect_stdout(out))
            stack.enter_context(contextlib.redirect_stderr(err))
            try:
                dev.release(["v0.2.0"])
            except SystemExit:
                pass
        return did, err.getvalue()

    def test_release_tags_signed_then_pushes_builds_and_checks(self):
        did, _ = self.release()
        self.assertEqual(
            did,
            [
                ("git tag -s v0.2.0 -F -", "apron-ask v0.2.0\n\n- New.\n"),
                ("git push --quiet origin refs/tags/v0.2.0", None),
                ("build", None),
                ("check apron-ask:v0.2.0", None),
            ],
        )

    def test_release_says_so_when_the_tag_is_not_pushed(self):
        did, said = self.release(push=1)
        self.assertEqual(len(did), 2)
        self.assertIn("made here and not pushed", said)


if __name__ == "__main__":
    unittest.main()
