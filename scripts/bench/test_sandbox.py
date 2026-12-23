"""Tests for sandbox.py and pbwrap.py: made-up repositories in temp folders, no network."""
import io
import json
import os
import stat
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path

import pbwrap
import sandbox


def write(p, text="x"):
    p = Path(p)
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(text)


def fake_repo(root):
    r = Path(root)
    write(r / "AGENTS.md", "agents")
    write(r / ".env", "SECRET=1")
    write(r / ".env.local", "SECRET=2")
    write(r / ".git" / "HEAD", "ref")
    write(r / ".claude" / "settings.local.json", "{}")
    write(r / ".agents" / "skills" / "s" / "SKILL.md", "skill")
    os.symlink("../.agents/skills", r / ".claude" / "skills")
    write(r / ".opencode" / "agents" / "tst-agent.md",
          "---\nmode: subagent\nmodel: p/m\npermissions:\n  - { action: \"*\", resource: \"*\", effect: deny }\n"
          "  - { action: edit, resource: \"*\", effect: allow }\n  - { action: shell, resource: \"*\", effect: allow }\n"
          "  - { action: read, resource: \"*.env\", effect: ask }\n---\nbody\n")
    write(r / "opencode.jsonc", '{\n  "$schema": "https://example.test/config.json", // a comment\n  "model": "p/m",\n'
          '  "permissions": [\n    { "action": "shell", "resource": "*", "effect": "ask" },\n  ],\n}\n')
    for d in ("portfolio", "secrets", "memory", "sessions", "bench", "report"):
        write(r / "data" / d / "f.yaml", "account: XX0000000001")
    write(r / "data" / "private_extra" / "f.yaml", "private")
    write(r / "data" / "stocks" / "TSTA" / "financial_data.yaml", "price: 1")
    write(r / "data" / "stocks" / "TSTA" / "edgar.yaml", "filings: []\n")
    write(r / "data" / "runs" / "2031-03-08" / "moat_review.md", "# Moat")
    write(r / "data" / "runs" / "2031-03-08" / "ceo_review.md", "# CEO")
    write(r / "data" / "runs" / "2031-02-01" / "old.md", "old")
    write(r / ".bench-exclude", "# a fork's private folders\ndata/private_extra\nblock: tstbroker sync\n")
    write(r / "pb", "#!/bin/sh\necho real \"$@\"\n")
    (r / "pb").chmod(0o755)
    return r


class SandboxTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.repo = fake_repo(Path(self.tmp.name) / "repo")
        self.dest = Path(self.tmp.name) / "box"

    def tearDown(self):
        self.tmp.cleanup()

    def build(self, **kw):
        return sandbox.build(self.repo, self.dest, **kw)

    def test_never_copies_the_account_or_secrets(self):
        r = self.build(reference_run="2031-03-08", drop=["ceo_review.md"])
        for d in ("portfolio", "secrets", "memory", "sessions", "bench", "report", "private_extra"):
            self.assertFalse((self.dest / "data" / d).exists(), d)
        for f in (".env", ".env.local", ".git", ".claude/settings.local.json"):
            self.assertFalse((self.dest / f).exists(), f)
        self.assertTrue((self.dest / "data/stocks/TSTA/financial_data.yaml").exists())
        self.assertTrue((self.dest / "AGENTS.md").exists())
        self.assertTrue((self.dest / ".claude/skills").is_symlink())
        self.assertIn("data/private_extra", r["skipped"])
        self.assertIn("tstbroker sync", r["blocked_commands"])

    def test_reference_run_only_and_drop(self):
        self.build(reference_run="2031-03-08", run_date="2031-04-01", drop=["ceo_review.md"])
        run = self.dest / "data/runs/2031-04-01"
        self.assertTrue((run / "moat_review.md").exists())
        self.assertFalse((run / "ceo_review.md").exists())
        self.assertFalse((self.dest / "data/runs/2031-02-01").exists())
        self.assertFalse((self.dest / "data/runs/2031-03-08").exists())

    def test_refuses_a_destination_inside_the_repo(self):
        with self.assertRaises(SystemExit):
            sandbox.build(self.repo, self.repo / "box")
        with self.assertRaises(SystemExit):
            sandbox.build(self.repo, self.repo)

    def test_refuses_a_non_empty_destination_without_force(self):
        write(self.dest / "keep.txt")
        with self.assertRaises(SystemExit):
            self.build()
        self.build(force=True)
        self.assertFalse((self.dest / "keep.txt").exists())

    def test_offline_opencode_and_wrapper(self):
        self.build()
        doc = json.loads(sandbox.strip_jsonc((self.dest / "opencode.jsonc").read_text()))
        self.assertEqual(doc["permissions"][0]["effect"], "deny")  # "ask" became "deny"
        self.assertIn({"action": "shell", "resource": "./pb *", "effect": "allow"}, doc["permissions"])
        self.assertIn({"action": "webfetch", "resource": "*", "effect": "deny"}, doc["permissions"])
        a = (self.dest / ".opencode/agents/tst-agent.md").read_text()
        self.assertIn("mode: all", a)
        self.assertIn('resource: "./pb *", effect: allow', a)
        self.assertIn('resource: "data/**", effect: allow', a)
        self.assertNotIn("effect: ask", a)
        self.assertTrue(os.access(self.dest / "pb", os.X_OK))
        self.assertTrue((self.dest / "pb.real").exists())

    def test_strip_jsonc_keeps_slashes_in_strings(self):
        self.assertEqual(json.loads(sandbox.strip_jsonc('{"u": "https://a/b", /* c */ "v": [1,],}')), {"u": "https://a/b", "v": [1]})


class WrapperTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.repo = fake_repo(Path(self.tmp.name) / "repo")
        self.dest = Path(self.tmp.name) / "box"
        sandbox.build(self.repo, self.dest)
        self.cfg = json.loads((self.dest / "bench.json").read_text())

    def tearDown(self):
        self.tmp.cleanup()

    def test_decisions(self):
        d = lambda *a: pbwrap.decide(list(a), self.cfg, self.dest)[0]
        self.assertEqual(d("search", "q"), "BLOCKED")
        self.assertEqual(d("fetch-url", "https://example.test"), "BLOCKED")
        self.assertEqual(d("news", "search", "TSTA"), "BLOCKED")
        self.assertEqual(d("--data", "data", "news", "read", "TSTA", "1"), "BLOCKED")
        self.assertEqual(d("ly", "screen", "stocks"), "BLOCKED")
        self.assertEqual(d("tstbroker", "sync"), "BLOCKED")
        self.assertEqual(d("news", "list", "TSTA"), "ALLOWED")
        self.assertEqual(d("ep", "fetch", "TSTA"), "MOCKED")
        self.assertEqual(d("ep", "quota"), "MOCKED")
        self.assertEqual(d("ep", "--help"), "ALLOWED")
        self.assertEqual(d("edgar", "TSTA"), "STORED")
        self.assertEqual(d("edgar", "TSTB"), "BLOCKED")
        self.assertEqual(d("edgar", "--watchlist"), "BLOCKED")
        self.assertEqual(d("derive", "TSTA", "--md"), "ALLOWED")

    def test_runs_pb_real_and_logs_each_call(self):
        env = dict(os.environ, PB_BENCH_STEP="1-moat")
        out = subprocess.run([sys.executable, "-I", str(self.dest / "pb"), "derive", "TSTA"], cwd=self.dest,
                             capture_output=True, text=True, env=env)
        self.assertEqual(out.stdout.strip(), "real derive TSTA")
        out = subprocess.run([sys.executable, "-I", str(self.dest / "pb"), "search", "q"], cwd=self.dest,
                             capture_output=True, text=True, env=env)
        self.assertEqual(out.returncode, 2)
        self.assertIn("disabled", json.loads(out.stdout)["error"])
        log = [json.loads(l) for l in (self.dest / "bench_logs/pb_calls.jsonl").read_text().splitlines()]
        self.assertEqual([(r["action"], r["step"]) for r in log], [("ALLOWED", "1-moat"), ("BLOCKED", "1-moat")])


if __name__ == "__main__":
    unittest.main()
