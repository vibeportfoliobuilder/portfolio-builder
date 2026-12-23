"""Tests for mockcheck.py: the optimum, the check's output and the score."""
import json
import tempfile
import unittest
from pathlib import Path

import mockcheck as M


class MockCheckTest(unittest.TestCase):
    def test_optimum_is_the_known_one(self):
        w, y = M.optimum()
        self.assertEqual(w, {"TSTA": 8, "TSTB": 8, "TSTC": 8, "TSTD": 8, "TSTE": 8, "TSTF": 8,
                             "TSTG": 18, "TSTH": 15, "TSTI": 2, "TSTJ": 17})
        self.assertAlmostEqual(y, 3.778)
        self.assertTrue(M.evaluate(w)["all_pass"])

    def test_no_allocation_on_a_coarse_grid_beats_it(self):
        _, y = M.optimum()
        # moving one point from any line to any other never passes with a higher yield
        w, _ = M.optimum()
        for a in w:
            for b in w:
                if a != b:
                    t = dict(w)
                    t[a] -= 1
                    t[b] += 1
                    e = M.evaluate(t)
                    self.assertFalse(e["all_pass"] and e["net_yield_pct"] > y + 1e-9, (a, b))

    def test_setup_check_and_score(self):
        with tempfile.TemporaryDirectory() as tmp:
            d = Path(tmp) / "r1"
            M.setup(d)
            self.assertTrue((d / "pb").exists() and (d / "data" / "lines.md").exists())
            log = d / "check_log.jsonl"
            out = M.check(d / "data" / "start.yaml", log)
            self.assertIn("| fund_share_max_pct | 60 | 88 | FAIL |", out)
            self.assertIn("all_pass: false", out)
            w, _ = M.optimum()
            (d / "data" / "best.yaml").write_text("".join(f"{t}: {v:g}\n" for t, v in w.items()))
            M.check(d / "data" / "best.yaml", log)
            d2 = Path(tmp) / "r2"
            M.setup(d2)
            (d2 / "data" / "best.yaml").write_text((d / "data" / "best.yaml").read_text().replace("TSTJ: 17", "TSTJ: 18").replace("TSTG: 18", "TSTG: 17"))
            s = M.score([d, d2])
            self.assertEqual(s["runs"][0]["checks"], 2)
            self.assertEqual(s["runs"][0]["first_pass_at"], 2)
            self.assertEqual(s["runs"][0]["share_of_optimum"], 1.0)
            self.assertTrue(s["runs"][1]["passed"])
            self.assertLess(s["runs"][1]["share_of_optimum"], 1.0)
            self.assertEqual(s["spread_pts"], 1.0)
            self.assertEqual((s["passed"], s["of"]), (2, 2))
            self.assertEqual(json.loads(log.read_text().splitlines()[1])["all_pass"], True)

    def test_unknown_and_missing_lines_fail(self):
        e = M.evaluate({"TSTA": 100, "XXXX": 0})
        st = {r["rule"]: r["status"] for r in e["rules"]}
        self.assertEqual(st["lines"], "FAIL")
        self.assertEqual(st["min_weight_pct"], "FAIL")


if __name__ == "__main__":
    unittest.main()
