"""Tests for run_step.py with stand-in commands (no assistant is started)."""
import sys
import tempfile
import unittest
from pathlib import Path

import run_step


class RunStepTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.box = Path(self.tmp.name)
        (self.box / "data").mkdir()

    def tearDown(self):
        self.tmp.cleanup()

    def test_build_cmd_drops_an_empty_agent(self):
        self.assertEqual(run_step.build_cmd(run_step.DEFAULT_CMD, title="t", agent="", model="p/m", prompt="do it"),
                         ["opencode", "run", "--standalone", "--auto", "--format", "json", "--title", "t", "-m", "p/m", "do it"])
        self.assertIn("--agent", run_step.build_cmd(run_step.DEFAULT_CMD, title="t", agent="a", model="m", prompt="p"))

    def test_step_writes_its_file_and_row(self):
        cmd = f'{sys.executable} -I -c "import pathlib,sys; pathlib.Path(\'data/out.md\').write_text(sys.argv[1])" {{prompt}}'
        r = run_step.run(self.box, "1-moat", "p/m", "hello", agent="moat-reviewer", expect="data/out.md", template=cmd)
        self.assertEqual((r["rc"], r["file_written"], r["stopped_by"]), (0, "yes", "-"))
        self.assertEqual((self.box / "data/out.md").read_text(), "hello")
        row = (self.box / "bench_logs/steps.tsv").read_text().strip().split("\t")
        self.assertEqual(row[:4] + row[5:], ["1-moat", "moat-reviewer", "p/m", "0", "yes", "-"])

    def test_watchdog_stops_a_long_step(self):
        cmd = f'{sys.executable} -I -c "import time; time.sleep(30)" {{prompt}}'
        r = run_step.run(self.box, "2-ceo", "p/m", "x", expect="data/none.md", timeout=1, template=cmd)
        self.assertEqual((r["stopped_by"], r["file_written"]), ("timeout", "no"))
        self.assertLess(r["seconds"], 15)

    def test_spend_stop(self):
        counter = self.box / "n"
        spend = f'{sys.executable} -I -c "import pathlib; p=pathlib.Path(\'{counter}\'); n=int(p.read_text()) if p.exists() else 0; p.write_text(str(n+1)); print(n*5)"'
        cmd = f'{sys.executable} -I -c "import time; time.sleep(30)" {{prompt}}'
        r = run_step.run(self.box, "3", "p/m", "x", template=cmd, spend_cmd=spend, spend_limit=2, poll=1, timeout=20)
        self.assertEqual((r["stopped_by"], r["spend_base"]), ("spend", 0.0))

    def test_no_start_without_a_readable_spend(self):
        with self.assertRaises(SystemExit):
            run_step.run(self.box, "4", "p/m", "x", template="true {prompt}", spend_cmd="echo none", spend_limit=1)


if __name__ == "__main__":
    unittest.main()
