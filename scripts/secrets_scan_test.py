"""secrets_scan_test.py - tests for scripts/secrets-scan.py, the Claude Code hook and the git hook.

Run with `make test-scripts`. Every secret below is an obviously fake value built at run time, so
this file itself never looks like a secret to the scanner. No test reads the repository's own .env:
each one works in a temporary folder.
"""

import importlib.util
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(HERE)
SCANNER = os.path.join(HERE, "secrets-scan.py")
HOOK = os.path.join(REPO, ".claude", "hooks", "secrets-guard.py")
PRE_COMMIT = os.path.join(HERE, "git-hooks", "pre-commit")

spec = importlib.util.spec_from_file_location("secrets_scan", SCANNER)
scan = importlib.util.module_from_spec(spec)
spec.loader.exec_module(scan)


def fake(prefix, n, ch="x"):
    """A made-up token: a known prefix and a run of one character."""
    return prefix + ch * n


FAKE_ENV_VALUE = "FAKE" + "-not-a-real-key-" + "0000"
FAKE_JWT = ".".join(["ey" + "J" + "x" * 12, "ey" + "J" + "y" * 12, "z" * 12])
FAKE_GITHUB = fake("gh" + "p_", 36)
FAKE_AWS = "AK" + "IA" + "X" * 16
FAKE_SK = fake("s" + "k-", 40)


def run_scanner(root, text, *args):
    return subprocess.run([sys.executable, "-I", SCANNER, "--root", root] + list(args),
                          input=text.encode(), capture_output=True)


class Tmp(unittest.TestCase):
    def setUp(self):
        self.root = tempfile.mkdtemp(prefix="pb-secrets-test-")
        self.addCleanup(shutil.rmtree, self.root, True)

    def write(self, rel, body):
        p = os.path.join(self.root, rel)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w") as f:
            f.write(body)
        return p


class ScannerTest(Tmp):
    def test_env_value_is_reported_by_key_only(self):
        self.write(".env", "# comment\nEXAMPLE_API_KEY=%s\nSHORT=abc\nEMPTY=\n" % FAKE_ENV_VALUE)
        r = run_scanner(self.root, "config: %s\n" % FAKE_ENV_VALUE)
        self.assertEqual(r.returncode, 2)
        err = r.stderr.decode()
        self.assertIn("blocked: looks like a value from .env (.env key EXAMPLE_API_KEY)", err)
        self.assertNotIn(FAKE_ENV_VALUE, err + r.stdout.decode())

    def test_short_and_quoted_env_values(self):
        self.write(".env", "SHORT=abc1234\nexport QUOTED=\"%s\"\n" % FAKE_ENV_VALUE)
        self.assertEqual(run_scanner(self.root, "abc1234 is short\n").returncode, 0)
        r = run_scanner(self.root, "x %s y" % FAKE_ENV_VALUE)
        self.assertEqual(r.returncode, 2)
        self.assertIn(".env key QUOTED", r.stderr.decode())

    def test_a_slug_is_no_key(self):
        slug = "-".join(["sk", "hynix", "and", "the", "memory", "makers", "of", "the", "world"])
        for url in ("https://news.example/a-day-for-" + slug, "https://news.example/" + slug):
            self.assertEqual(run_scanner(self.root, url + "\n").returncode, 0, url)
        self.assertEqual(run_scanner(self.root, 'key="%s"\n' % FAKE_SK).returncode, 2)

    def test_shapes(self):
        cases = {
            "a private key block": "-----BEGIN " + "RSA PRIVATE KEY-----\nxxxx\n",
            "an Authorization: Bearer header": "curl -H 'Authorization: " + "Bearer " + "x" * 20 + "'",
            "a Cookie header": "Cook" + "ie: session=" + "x" * 16,
            "a Set-Cookie header": "Set-Cook" + "ie: sid=" + "x" * 16 + "; Path=/",
            "a JWT": "token " + FAKE_JWT,
            "a GitHub token": FAKE_GITHUB,
            "an AWS access key id": FAKE_AWS,
            "an sk- API key": FAKE_SK,
        }
        for kind, text in cases.items():
            r = run_scanner(self.root, text)
            self.assertEqual(r.returncode, 2, kind)
            self.assertIn("looks like " + kind, r.stderr.decode(), kind)
            self.assertNotIn(text.strip().split()[-1].strip("'"), r.stderr.decode(), kind)

    def test_clean_text_passes(self):
        for text in ["", "req.Header.Set(\"Authorization\", \"Bearer \"+key)\n", "the cookie: none here\n",
                     "EULERPOOL_API_KEY=\n", "task-" + "x" * 40, "a sk- prefix alone\n"]:
            self.assertEqual(run_scanner(self.root, text).returncode, 0, text)

    def test_extra_patterns_file(self):
        self.write("data/secrets/patterns.txt", "# account ids\n\\bACCT-[0-9]{6}\\b\n(unclosed\n")
        r = run_scanner(self.root, "id ACCT-" + "1" * 6 + "\n")
        self.assertEqual(r.returncode, 2)
        err = r.stderr.decode()
        self.assertIn("a pattern from data/secrets/patterns.txt (line 2)", err)
        self.assertIn("line 3 is not a valid regex", err)
        self.assertNotIn("ACCT-1", err)

    def test_diff_mode_scans_added_lines_only(self):
        diff = "\n".join([
            "diff --git a/cfg.txt b/cfg.txt", "--- a/cfg.txt", "+++ b/cfg.txt", "@@ -3,1 +3,2 @@",
            "-old " + FAKE_GITHUB, " context", "+new " + FAKE_AWS, ""])
        r = run_scanner(self.root, diff, "--diff")
        self.assertEqual(r.returncode, 2)
        err = r.stderr.decode()
        self.assertIn("AWS access key id at cfg.txt:4", err)
        self.assertNotIn("GitHub", err)
        removal_only = "\n".join(["--- a/x", "+++ b/x", "@@ -1 +1 @@", "-" + FAKE_GITHUB, "+clean", ""])
        self.assertEqual(run_scanner(self.root, removal_only, "--diff").returncode, 0)

    def test_files_and_missing_file(self):
        p = self.write("note.md", "line one\nkey " + FAKE_SK + "\n")
        r = subprocess.run([sys.executable, "-I", SCANNER, "--root", self.root, p], capture_output=True)
        self.assertEqual(r.returncode, 2)
        self.assertIn("note.md:2", r.stderr.decode())
        r = subprocess.run([sys.executable, "-I", SCANNER, "--root", self.root, p + ".missing"], capture_output=True)
        self.assertEqual(r.returncode, 1)

    def test_scanner_class(self):
        self.write(".env", "K=%s\n" % FAKE_ENV_VALUE)
        sc = scan.Scanner(self.root)
        self.assertEqual(sc.scan_line("x " + FAKE_ENV_VALUE), [("a value from .env", "K")])


class HookTest(Tmp):
    """The Claude Code hook, copied with the scanner into a temporary project."""

    def setUp(self):
        super().setUp()
        os.makedirs(os.path.join(self.root, ".claude", "hooks"))
        os.makedirs(os.path.join(self.root, "scripts"))
        self.hook = os.path.join(self.root, ".claude", "hooks", "secrets-guard.py")
        shutil.copy(HOOK, self.hook)
        shutil.copy(SCANNER, os.path.join(self.root, "scripts", "secrets-scan.py"))

    def call(self, event, raw=None):
        body = raw if raw is not None else json.dumps(dict(event, cwd=self.root))
        r = subprocess.run([sys.executable, "-I", self.hook], input=body.encode(), capture_output=True, cwd=self.root)
        self.assertEqual(r.returncode, 0, r.stderr)
        out = r.stdout.decode().strip()
        return json.loads(out)["hookSpecificOutput"] if out else None

    def test_write_with_a_secret_is_denied(self):
        d = self.call({"tool_name": "Write", "tool_input": {"file_path": "notes.md", "content": "k " + FAKE_GITHUB}})
        self.assertEqual(d["permissionDecision"], "deny")
        self.assertIn("GitHub token", d["permissionDecisionReason"])
        self.assertNotIn(FAKE_GITHUB, d["permissionDecisionReason"])

    def test_edit_multiedit_and_bash(self):
        self.write(".env", "MY_TOKEN=%s\n" % FAKE_ENV_VALUE)
        d = self.call({"tool_name": "Edit", "tool_input": {"file_path": "a.go", "old_string": "x", "new_string": FAKE_ENV_VALUE}})
        self.assertIn(".env key MY_TOKEN", d["permissionDecisionReason"])
        d = self.call({"tool_name": "MultiEdit", "tool_input": {"file_path": "a.go", "edits": [{"old_string": "a", "new_string": "b"}, {"old_string": "c", "new_string": FAKE_JWT}]}})
        self.assertIn("a JWT", d["permissionDecisionReason"])
        d = self.call({"tool_name": "Bash", "tool_input": {"command": "curl -H 'Authorization: Bearer " + "x" * 24 + "' https://example.invalid"}})
        self.assertIn("Bearer", d["permissionDecisionReason"])
        # Removing a secret is fine: only the new text is scanned.
        self.assertIsNone(self.call({"tool_name": "Edit", "tool_input": {"file_path": "a.go", "old_string": FAKE_JWT, "new_string": "x"}}))

    def test_clean_calls_and_secret_homes_pass(self):
        self.assertIsNone(self.call({"tool_name": "Write", "tool_input": {"file_path": "a.md", "content": "hello"}}))
        self.assertIsNone(self.call({"tool_name": "Bash", "tool_input": {"command": "./pb packs"}}))
        self.assertIsNone(self.call({"tool_name": "Read", "tool_input": {"file_path": "a.md"}}))
        for home in [".env", "data/secrets/broker.yaml", os.path.join(self.root, "data", "secrets", "x")]:
            self.assertIsNone(self.call({"tool_name": "Write", "tool_input": {"file_path": home, "content": FAKE_GITHUB}}), home)
        # .env.example is committed, so it is scanned.
        self.assertIsNotNone(self.call({"tool_name": "Write", "tool_input": {"file_path": ".env.example", "content": FAKE_GITHUB}}))

    def test_fails_open_on_its_own_errors(self):
        self.assertIsNone(self.call({}, raw="not json"))
        os.remove(os.path.join(self.root, "scripts", "secrets-scan.py"))
        self.assertIsNone(self.call({"tool_name": "Write", "tool_input": {"file_path": "a.md", "content": FAKE_GITHUB}}))

    @unittest.skipUnless(shutil.which("git"), "git not installed")
    def test_git_commit_scans_the_staged_diff(self):
        git = lambda *a: subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.invalid"] + list(a),
                                        cwd=self.root, capture_output=True, check=True)
        git("init", "-q")
        self.write("cfg.txt", "key " + FAKE_AWS + "\n")
        self.write("new.txt", "key " + FAKE_SK + "\n")
        git("add", "cfg.txt")
        d = self.call({"tool_name": "Bash", "tool_input": {"command": "git commit -m 'add config'"}})
        self.assertIn("AWS access key id at cfg.txt:1", d["permissionDecisionReason"])
        self.assertNotIn("sk- API key", d["permissionDecisionReason"])
        # git add in the same command: the new file is scanned too.
        d = self.call({"tool_name": "Bash", "tool_input": {"command": "git add new.txt && git commit -m x"}})
        self.assertIn("sk- API key at new.txt", d["permissionDecisionReason"])
        git("reset", "-q")
        self.assertIsNone(self.call({"tool_name": "Bash", "tool_input": {"command": "git commit -m x"}}))


@unittest.skipUnless(shutil.which("git") and shutil.which("sh"), "git or sh not installed")
class PreCommitTest(Tmp):
    def test_pre_commit_blocks_a_staged_secret(self):
        os.makedirs(os.path.join(self.root, "scripts", "git-hooks"))
        shutil.copy(SCANNER, os.path.join(self.root, "scripts", "secrets-scan.py"))
        shutil.copy(PRE_COMMIT, os.path.join(self.root, "scripts", "git-hooks", "pre-commit"))
        os.chmod(os.path.join(self.root, "scripts", "git-hooks", "pre-commit"), 0o755)
        git = lambda *a: subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"] + list(a),
                                        cwd=self.root, capture_output=True)
        git("init", "-q")
        git("config", "core.hooksPath", "scripts/git-hooks")
        self.write("ok.txt", "hello\n")
        git("add", "-A")
        self.assertEqual(git("commit", "-qm", "clean").returncode, 0)
        self.write("bad.txt", "t " + FAKE_GITHUB + "\n")
        git("add", "bad.txt")
        r = git("commit", "-qm", "bad")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("GitHub token at bad.txt:1", r.stderr.decode())
        self.assertNotIn(FAKE_GITHUB, r.stderr.decode())


if __name__ == "__main__":
    unittest.main()
