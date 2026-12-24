"""Runs cage-agent as a subprocess, with a throwaway HOME and a fake `codex`."""
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import tomllib
import unittest

SOURCE = Path(__file__).with_name("agent-accounts.py")
SECRET = "sk-very-secret"
# Records each call. Signed in means auth.json exists, as with the real CLI.
FAKE_CODEX = f"""#!{sys.executable}
import json, os, pathlib, sys, time
home = pathlib.Path(os.environ["CODEX_HOME"])
args = sys.argv[1:]
with open(os.environ["FAKE_LOG"], "a") as log:
    log.write(json.dumps({{"args": args, "home": str(home), "cwd": os.getcwd()}}) + "\\n")
if args == ["login", "status"]:
    if (home / "hang").exists():
        time.sleep(60)
    print("{SECRET}")
    print("{SECRET}", file=sys.stderr)
    sys.exit(0 if (home / "auth.json").exists() else 1)
if args[:1] == ["login"]:
    if os.environ.get("FAKE_REFUSE"):
        sys.exit(3)
    key = sys.stdin.read() if "--with-api-key" in args else "browser"
    (home / "auth.json").write_text(key)
    sys.exit(0)
sys.exit(7)
"""
FAKE_NPM = """#!/bin/sh
echo "$@" >> "$HOME/npm.log"
mkdir -p "$HOME/.local/bin" && cp "$HOME/codex.src" "$HOME/.local/bin/codex"
"""


class CageAgent(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.home = Path(temporary.name).resolve()
        self.bin = self.home / "bin"
        self.bin.mkdir()
        self.log = self.home / "calls.log"
        self.executable(self.bin / "codex", FAKE_CODEX)
        self.agents = self.home / ".cage-agents"

    def executable(self, path, text):
        path.write_text(text)
        path.chmod(0o755)

    def agent(self, *args, stdin="", **env):
        return subprocess.run([sys.executable, "-I", str(SOURCE), *args], input=stdin, text=True,
                              capture_output=True, timeout=30, cwd=self.home,
                              env={"HOME": str(self.home), "PATH": f"{self.bin}:/usr/bin:/bin",
                                   "FAKE_LOG": str(self.log), **env})

    def login(self, name, *args, **kwargs):
        result = self.agent("login", "codex", name, *args, **kwargs)
        self.assertEqual(result.returncode, 0, result.stderr)
        return self.agents / "codex" / name

    def calls(self):
        return [json.loads(line) for line in self.log.read_text().splitlines()] if self.log.exists() else []

    def listing(self):
        result = self.agent("list", "--json")
        self.assertEqual(result.returncode, 0, result.stderr)
        return json.loads(result.stdout)

    def test_login_creates_a_private_folder_with_file_storage(self):
        path = self.login("work", "--label", "Büro")
        for folder in (self.agents, path.parent, path):
            self.assertEqual(stat.S_IMODE(folder.stat().st_mode), 0o700)
        self.assertEqual(tomllib.loads((path / "config.toml").read_text()), {"cli_auth_credentials_store": "file"})
        self.assertEqual(self.calls()[0]["args"], ["login"])
        self.assertEqual(self.calls()[0]["home"], str(path))
        self.assertEqual(self.listing(), [{"id": "codex/work", "provider": "codex", "provider_name": "Codex",
                                           "name": "work", "label": "Büro", "ready": True,
                                           "home_env": "CODEX_HOME"}])

    def test_login_methods(self):
        self.login("device", "--device")
        self.assertEqual(self.calls()[0]["args"], ["login", "--device-auth"])
        result = self.agent("login", "codex", "key", "--token", stdin=SECRET)
        self.assertEqual(result.returncode, 0, result.stderr)
        path = self.agents / "codex/key"
        self.assertEqual((path / "auth.json").read_text(), SECRET)
        self.assertNotIn(SECRET, result.stdout + result.stderr)
        # Only the CLI stored the key.
        holders = [p.name for p in path.iterdir() if SECRET in p.read_text()]
        self.assertEqual(holders, ["auth.json"])
        self.assertNotIn(SECRET, self.log.read_text())

    def test_login_again_keeps_the_users_settings_and_label(self):
        path = self.login("work", "--label", "Office")
        created = json.loads((path / "cage-agent.json").read_text())["created"]
        (path / "config.toml").write_text('model = "x"\n[tui]\na = 1\n')
        self.login("work")
        self.assertEqual(tomllib.loads((path / "config.toml").read_text()),
                         {"cli_auth_credentials_store": "file", "model": "x", "tui": {"a": 1}})
        self.assertEqual(json.loads((path / "cage-agent.json").read_text()), {"label": "Office", "created": created})

    def test_login_stops_on_a_conflicting_credential_store(self):
        path = self.login("work")
        (path / "config.toml").write_text('cli_auth_credentials_store = "keyring"\n')
        before = len(self.calls())
        self.assertEqual(self.agent("login", "codex", "work").returncode, 1)
        self.assertEqual(len(self.calls()), before)

    def test_failed_login_reports_the_clis_exit_code(self):
        result = self.agent("login", "codex", "work", FAKE_REFUSE="1")
        self.assertEqual(result.returncode, 3)
        self.assertIn("isn't signed in", result.stderr)
        self.assertFalse(self.listing()[0]["ready"])

    def test_login_installs_a_missing_cli(self):
        (self.bin / "codex").rename(self.home / "codex.src")
        self.executable(self.bin / "npm", FAKE_NPM)
        # Nothing but the fakes on PATH, so a codex installed on this machine can't be found.
        for tool in ("sh", "mkdir", "cp"):
            (self.bin / tool).symlink_to(f"/bin/{tool}")
        self.login("work", PATH=str(self.bin))
        self.assertEqual((self.home / "npm.log").read_text(), "install --global @openai/codex\n")

    def test_list_never_prints_cli_output_and_accepts_handmade_folders(self):
        self.assertEqual(self.listing(), [])
        for name in ("account_a", "Not Valid"):
            (self.agents / "codex" / name).mkdir(parents=True)
        (self.agents / "codex/linked").symlink_to(self.agents / "codex/account_a")
        self.login("work")
        result = self.agent("list", "--json")
        self.assertNotIn(SECRET, result.stdout + result.stderr)
        self.assertEqual([(a["id"], a["label"], a["ready"]) for a in json.loads(result.stdout)],
                         [("codex/account_a", "account_a", False), ("codex/work", "work", True)])
        self.assertIn("codex/work\tsigned in", self.agent("list").stdout)

    def test_a_hanging_status_check_counts_as_signed_out(self):
        (self.login("work") / "hang").touch()
        self.assertFalse(self.listing()[0]["ready"])

    def test_run_passes_arguments_directory_and_exit_code_through(self):
        path = self.login("work")
        result = self.agent("run", "codex/work", "exec", "--json", "-h", "--", "a b")
        self.assertEqual(result.returncode, 7, result.stderr)
        self.assertEqual(self.calls()[-1], {"args": ["exec", "--json", "-h", "--", "a b"],
                                            "home": str(path), "cwd": str(self.home)})

    def test_bad_names_are_rejected_before_anything_happens(self):
        for name in ("", "..", "../x", "a/b", "A", "a b", "_a", "a;b", "a\n", "x" * 33):
            with self.subTest(name=name):
                self.assertNotEqual(self.agent("login", "codex", name).returncode, 0)
                self.assertEqual(self.agent("run", f"codex/{name}").returncode, 1)
        for account in ("codex", "other/work", "codex/missing"):
            self.assertEqual(self.agent("run", account).returncode, 1)
        self.assertFalse(self.agents.exists())
        self.assertEqual(self.calls(), [])

    def test_remove_needs_confirmation(self):
        path, other = self.login("work"), self.login("personal")
        for answer in ("", "y\n"):
            self.assertEqual(self.agent("remove", "codex/work", stdin=answer).returncode, 1)
            self.assertTrue(path.exists())
        self.assertEqual(self.agent("remove", "codex/work", stdin="codex/work\n").returncode, 0)
        self.assertFalse(path.exists())
        self.assertTrue(other.exists())


if __name__ == "__main__":
    unittest.main()
