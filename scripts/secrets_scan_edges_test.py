"""secrets_scan_edges_test.py - the secrets scan where a miss would be silent: every shape it knows, the
forms a .env line takes, odd lines of a diff, and what a commit would record.

Every secret below is an obviously fake value built at run time (see secrets_scan_test.py).
"""

import os
import shutil
import subprocess
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import secrets_scan_test as base  # noqa: E402

VALUE, GITHUB, AWS, SK = base.FAKE_ENV_VALUE, base.FAKE_GITHUB, base.FAKE_AWS, base.FAKE_SK


class EdgesTest(base.Tmp):
    def kinds(self, text, *args):
        r = base.run_scanner(self.root, text, *args)
        err = r.stderr.decode()
        self.assertEqual(r.returncode, 2 if "blocked:" in err else 0, err)
        return [ln.replace("blocked: looks like ", "") for ln in err.splitlines()]

    def test_every_shape_on_its_own(self):
        x = "x" * 40
        for kind, text in [
            ("a private key block", "-----BEGIN " + "PRIVATE KEY-----"),
            ("a private key block", "-----BEGIN " + "PGP PRIVATE KEY BLOCK-----"),
            ("a private key block", "-----BEGIN " + "OPENSSH PRIVATE KEY-----"),
            ("an Authorization: Bearer header", "authorization:bear" + "er " + x),
            ("an Authorization: Basic header", "AUTHORIZATION: Bas" + "ic " + x),
            ("a Set-Cookie header", "set-cook" + "ie: a=" + x),
            ("a Cookie header", "cook" + "ie: a=" + x),
            ("an AWS access key id", "AS" + "IA" + "X" * 16),
            ("a GitHub token", "gh" + "o_" + x),
            ("a GitHub token", "github" + "_pat_" + x),
            ("a GitLab token", "gl" + "pat-" + x),
            ("a Slack token", "xo" + "xb-" + x),
            ("a Slack token", "xo" + "xp-" + x),
            ("a Google API key", "AI" + "za" + "x" * 35),
            ("a Stripe key", "sk" + "_live_" + x),
            ("a Stripe key", "rk" + "_test_" + x),
            ("a Tavily API key", "tv" + "ly-" + x),
        ]:
            self.assertEqual(self.kinds("a = '%s'" % text), ["%s at stdin:1" % kind], kind)

    def test_the_forms_of_an_env_line(self):
        for line in ["K=%s", "  export  K = %s  ", "K='%s'", 'K="%s"', 'K="%s" # my key', "K='%s' # my key", "K=%s # my key"]:
            self.write(".env", "# K=commented-out\n" + line % VALUE + "\n")
            self.assertEqual(self.kinds("x %s y" % VALUE), ["a value from .env (.env key K) at stdin:1"], line)
            self.assertEqual(self.kinds("commented-out"), [], line)
        self.write(".env", "SEVEN=abcdefg\nEIGHT=stuvwxyz\nHASH=mno#pqrst\n")
        self.assertEqual(self.kinds("abcdefg\nstuvwxyz mno#pqrst"), ["a value from .env (.env key EIGHT) at stdin:2", "a value from .env (.env key HASH) at stdin:2"])

    def test_no_added_line_of_a_diff_is_skipped(self):
        diff = "--- a/x\n+++ b/x\n@@ -7,2 +7,6 @@\n one\n-gone\n+two\n+++ %s\n+a\rb %s\n+last %s\n" % (GITHUB, AWS, SK)
        got = self.kinds(diff, "--diff")
        self.assertEqual([k.split(" at ")[0] for k in got], ["a GitHub token", "an AWS access key id", "an sk- API key"])
        two = "+++ b/x\n@@ -7 +7,3 @@\n one\n+two\n+%s\n+++ b/y\n@@ -0,0 +1 @@\n+%s\n" % (AWS, SK)
        self.assertEqual(self.kinds(two, "--diff"), ["an AWS access key id at x:9", "an sk- API key at y:1"])

    def test_every_file_is_scanned(self):
        bad, good = self.write("bad.md", "k " + AWS), self.write("good.md", "fine")
        with open(self.write("odd.bin", ""), "wb") as f:
            f.write(b"\xff\xfe " + SK.encode())
        r = base.run_scanner(self.root, "", bad, good, f.name)
        self.assertEqual((r.returncode, r.stderr.decode().count("blocked:")), (2, 2))
        r = base.run_scanner(self.root, "", "--diff", self.write("a.diff", "+++ b/x\n@@ -1 +1 @@\n-%s\n+ok\n" % AWS))
        self.assertEqual(r.returncode, 0)
        r = subprocess.run([sys.executable, "-I", base.SCANNER, "--root", self.root], input=b"\xff " + AWS.encode(), capture_output=True)
        self.assertEqual(r.returncode, 2)
        self.assertEqual(base.run_scanner(self.root, "", "--no-such-flag").returncode, 1)


class HookEdgesTest(base.HookTest):
    """The Claude Code hook; the inherited tests run only in secrets_scan_test.py."""

    def test_where_a_secret_may_be_written(self):
        write = lambda p: self.call({"tool_name": "Write", "tool_input": {"file_path": p, "content": GITHUB}})
        for home in [".env.local", "data/secrets/deep/x", "./data/x/../secrets/y"]:
            self.assertIsNone(write(home), home)
        for open_place in ["data/secrets.md", "docs/secrets/x", ".envrc", "data/secrets/../x", ""]:
            self.assertIsNotNone(write(open_place), open_place)

    @unittest.skipUnless(shutil.which("git"), "git not installed")
    def test_a_commit_that_stages_by_itself(self):
        git = lambda *a: subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"] + list(a),
                                        cwd=self.root, capture_output=True, check=True)
        commit = lambda cmd: self.call({"tool_name": "Bash", "tool_input": {"command": cmd}})
        git("init", "-q")
        self.write("cfg.txt", "one\n")
        git("add", "cfg.txt")
        git("commit", "-qm", "x")
        self.write("cfg.txt", "one\nkey " + AWS + "\n")
        self.assertIsNone(commit("git commit -m x"))
        for cmd in ["git commit -am x", "git commit --all -m x", "git add -u && git commit -m x"]:
            self.assertIn("AWS access key id at cfg.txt:2", (commit(cmd) or {}).get("permissionDecisionReason", ""), cmd)
        self.write("cfg.txt", "one\n")
        self.write("long.txt", "x" * 5000 + "\n" + SK + "\n")
        self.assertIn("sk- API key at long.txt:2", commit("git add long.txt; git commit -m x")["permissionDecisionReason"])


for name in [n for n in dir(base.HookTest) if n.startswith("test_")]:
    setattr(HookEdgesTest, name, None)


if __name__ == "__main__":
    unittest.main()
