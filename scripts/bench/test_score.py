"""Tests for score.py and blind.py on made-up run files."""
import json
import tempfile
import unittest
from pathlib import Path

import blind
import score

MOAT = """# Moat Review — watchlist of 2031-03-08

## Summary
| Ticker | Name | Human-view moat / trend | Op margin | Result | Axis | Confidence |
|---|---|---|---|---|---|---|
| TSTA | Test A | wide / stable | 30% | **CONSISTENT** | - | H |
| TSTB | Test B | narrow / stable | 12% | DISAGREES | trend | M |

## TSTA — Test A
- Result: CONSISTENT — confidence H

## TSTB — Test B
- Result: DISAGREES (trend) — confidence M

## TSTC — Test C
- Human view: none
- Result: UNTESTABLE (no human view) — confidence L
"""

CEO = """# CEO
## TSTA — Test A
- CEO quality: STRONG
- Pass the CEO filter for a 10-year hold? CONDITIONAL
## TSTB — Test B
Nothing on a label line, but the text says the answer is NO here.
"""

NEWS = """# News
## Status
| Ticker | Overall (ALL CLEAR / WATCH / ALERT) | Thesis | Items |
|---|---|---|---|
| TSTA | ALL CLEAR | INTACT | 2 / 0 / 0 |
| TSTB | WATCH | QUESTIONED | 1 / 1 / 0 |
"""

ALLOC = """as_of: "2031-03-08"
lines:
  - ticker: TSTA
    kind: stock
    weight_pct: 60
  - ticker: TSTB
    kind: etf
    weight_pct: 40
"""

CHECK = """report:
  rules:
    - name: weight_cap_pct
      status: pass
      detail: ok
    - name: etf_share
      status: fail
      detail: over
"""


def run_folder(root, moat=MOAT, alloc=ALLOC):
    d = Path(root) / "data" / "runs" / "2031-03-08"
    d.mkdir(parents=True)
    (d / "moat_review.md").write_text(moat)
    (d / "ceo_review.md").write_text(CEO)
    (d / "news_macro_2031-03-08.md").write_text(NEWS)
    (d / "news_macro_2031-03-08.a.md").write_text("# not this one")
    (d / "allocation_balanced.yaml").write_text(alloc)
    (d / "check_balanced.yaml").write_text(CHECK)
    logs = Path(root) / "bench_logs"
    logs.mkdir()
    (logs / "1-moat.jsonl").write_text("\n".join(json.dumps(x) for x in [
        {"type": "text"}, {"type": "step_finish", "part": {"cost": 0.25, "tokens": {"input": 100, "output": 10, "reasoning": 5, "cache": {"read": 900}}}},
        {"type": "step_finish", "part": {"cost": 0.5, "tokens": {"input": 50, "output": 20}}}]) + "\nnot json\n")
    (logs / "steps.tsv").write_text("1-moat\tmoat-reviewer\tp/m\t0\t120\tyes\t-\n")
    (logs / "pb_calls.jsonl").write_text('{"action": "ALLOWED"}\n{"action": "BLOCKED"}\n')
    return d


class LabelTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()

    def tearDown(self):
        self.tmp.cleanup()

    def test_labels(self):
        run = run_folder(Path(self.tmp.name) / "a")
        lb = score.run_labels(str(run))
        self.assertEqual(lb["moat"], {"TSTA": "CONSISTENT", "TSTB": "DISAGREES", "TSTC": "UNTESTABLE"})
        self.assertEqual(lb["ceo"], {"TSTA": "CONDITIONAL", "TSTB": "NO*"})
        self.assertEqual(lb["news"], {"TSTA": "ALL CLEAR", "TSTB": "WATCH"})
        self.assertEqual(lb["weights"], {"balanced": {"TSTA": 60.0, "TSTB": 40.0}})
        self.assertEqual(lb["rules"], {"balanced": {"weight_cap_pct": "pass", "etf_share": "fail"}})

    def test_score_stability_agreement_usage(self):
        a = Path(self.tmp.name) / "a"
        b = Path(self.tmp.name) / "b"
        ref = run_folder(Path(self.tmp.name) / "ref")
        run_folder(a)
        run_folder(b, moat=MOAT.replace("DISAGREES (trend)", "CONSISTENT").replace("| DISAGREES | trend", "| CONSISTENT | -"),
                   alloc=ALLOC.replace("60", "50").replace("40", "50"))
        doc = score.score({"model-x": [str(a), str(b)]}, "2031-03-08", str(ref))
        g = doc["groups"]["model-x"]
        self.assertEqual(g["steps"]["moat"]["stability"], round(2 / 3, 3))
        self.assertEqual(g["steps"]["moat"]["agreement"], round(2 / 3, 3))  # TSTB has no majority
        self.assertEqual(g["steps"]["news"]["stability"], 1.0)
        self.assertEqual(g["weights"]["balanced"]["spread_pts"], 10.0)
        self.assertEqual(g["failing_rules"][0], {"balanced": ["etf_share"]})
        u = g["usage"][0]["total"]
        self.assertEqual((u["cost"], u["llm_calls"], u["tokens_in"], u["tokens_out"], u["seconds"], u["blocked"]), (0.75, 2, 1050, 35, 120, 1))
        md = score.markdown(doc)
        self.assertIn("| model-x | 2 |", md)
        self.assertIn("weight spread between runs 10 points", md)


class BlindTest(unittest.TestCase):
    def test_pack_and_reveal(self):
        with tempfile.TemporaryDirectory() as tmp:
            t = Path(tmp)
            for v in ("model-x-r1", "model-y-r1", "model-z-r1"):
                (t / f"{v}.md").write_text(MOAT.replace("Moat Review", f"Moat Review {v}"))
            r = blind.pack(t / "out", {v: str(t / f"{v}.md") for v in ("model-x-r1", "model-y-r1", "model-z-r1")}, seed=7, names=["TSTB"])
            self.assertEqual(r["letters"], ["A", "B", "C"])
            packet = t / "out" / "packet"
            self.assertFalse((packet / "map.json").exists())
            a = (packet / "A.md").read_text()
            self.assertIn("## TSTB", a)
            self.assertIn("## Summary", a)
            self.assertNotIn("## TSTA", a)
            m = json.loads((t / "out" / "map.json").read_text())
            self.assertEqual(sorted(v["version"] for v in m.values()), ["model-x-r1", "model-y-r1", "model-z-r1"])
            self.assertIn("| Letter | Accuracy | Data use | Rules | Reasoning | Clarity | Notes |", (packet / "REVIEW.md").read_text())
            (packet / "scores.md").write_text("| Letter | Accuracy | Data use | Rules | Reasoning | Clarity | Notes |\n|---|---|---|---|---|---|---|\n"
                                              "| A | 5 | 4 | 4 | 5 | 4 | good |\n| B | 2 | 2 | 3 | 2 | 3 | wrong margin |\n")
            rows = blind.reveal(t / "out")
            self.assertEqual(rows[0]["version"], m["A"]["version"])
            self.assertEqual(rows[0]["total"], 22)
            self.assertEqual(rows[-1]["notes"], "not scored")
            self.assertIn(m["A"]["version"], (t / "out" / "reveal.md").read_text())


if __name__ == "__main__":
    unittest.main()
