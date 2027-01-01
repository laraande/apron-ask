#!/usr/bin/env python3
"""Tests of scripts/dev.py. `make check` runs them, and so does CI:

    python3 -I -B scripts/test_dev.py

They start no program and need no network.
"""

import contextlib
import importlib.util
import io
import os
import tempfile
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

    def test_refuses_a_file_that_others_can_read(self):
        for mode in (0o640, 0o604, 0o660):
            self.assertIn("chmod 600", self.refused(f"APRON_URL={ADDRESS}\n", mode))

    def test_refuses_a_secret(self):
        for name in ("ANTHROPIC_API_KEY", "APRON_TOKEN", "ANTHROPIC_AUTH_TOKEN"):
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
