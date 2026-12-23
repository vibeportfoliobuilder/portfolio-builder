#!/usr/bin/env python3
"""Scores bench runs: labels per name, their stability between runs and agreement, cost, time, blocked calls.

Usage: score.py labels RUN_FOLDER
       score.py score --run-date DATE [--reference RUN_FOLDER] [--out DIR] LABEL=SANDBOX [LABEL=SANDBOX ...]

labels prints, per step, each name's label read from a run folder (data/runs/<date>): verdict
(verdicts.md), moat (moat_review.md), ceo (ceo_review.md), news (news_macro_<date>.md, the Status
"Overall" column), fit (fit.md), plus the mixes' weights (allocation_*.yaml) and the check's rule
statuses (check_*.yaml). A label read from a table cell or the section's label line is plain; one
guessed from the first label word in the name's section ends in "*"; none is "-".
score takes the sandboxes of every run; runs sharing a LABEL (a model or configuration) form a group.
Per group and step: stability (share of names on which every run gives the same label), agreement
with --reference (share of names where the group's majority label is the reference's), mix weight
spread (mean half L1 distance between runs, in points), failing rules, and from bench_logs/ the cost,
tokens, model calls and minutes (OpenCode's step_finish parts, steps.tsv) and the blocked ./pb calls
(pb_calls.jsonl). Writes score.json and score.md to --out (default: print the Markdown).
"""
import argparse
import collections
import glob
import itertools
import json
import os
import re
import sys
from pathlib import Path

STEPS = {  # step: (file glob, label patterns, table header, label line in the name's section)
    "moat": ("moat_review.md", [r"DISAGREES", r"UNTESTABLE", r"CONSISTENT"], r"^result", r"\bresult\b"),
    "ceo": ("ceo_review.md", [r"\bCONDITIONAL\b", r"\bYES\b", r"\bNO\b"], r"pass", r"\bpass\w*\b[^\n]*\?"),
    "news": ("news_macro_*.md", [r"\bALERT\b", r"\bWATCH\b", r"ALL[\s_-]CLEAR"], r"overall", r"\boverall\b"),
    "verdict": ("verdicts.md", [r"BUY[\s-]?WORTHY", r"\bWATCHLIST\b", r"\bPASS\b"], r"^verdict", r"\bverdict\b"),
    "fit": ("fit.md", [r"DO NOT BUY", r"START SMALL", r"\bBUY\b", r"\bWATCHLIST\b", r"\bHOLD\b", r"\bAVOID\b",
                       r"\bPASS\b", r"\bTRIM\b", r"\bEXIT\b"], r"action|entry|call|decision", r"\b(action|entry)\b"),
}


def norm(s):
    return re.sub(r"[\s_-]+", " ", s.upper()).strip()


def first_label(text, pats):
    hits = [(m.start(), m.group(0)) for p in pats for m in [re.search(p, text, re.I)] if m]
    return norm(min(hits)[1]) if hits else None


def cells(line):
    return [c.strip(" *`") for c in line.strip().strip("|").split("|")]


def is_sep(line):
    return re.match(r"^\|?\s*:?-{2,}", line.strip()) is not None


def ticker_cell(c, t):
    return re.fullmatch(rf"{re.escape(t)}(\b.*)?", c, re.I) is not None and len(c) < 40


def from_table(text, t, hdr, pats):
    """The label in the column whose header matches hdr, on the row whose first cells hold the ticker."""
    col = None
    for line in text.splitlines():
        if not line.strip().startswith("|"):
            col = None
            continue
        if is_sep(line):
            continue
        cs = cells(line)
        idx = [i for i, c in enumerate(cs) if re.search(hdr, c, re.I)]
        if idx and any(re.search(r"ticker|name|fund|stock", c, re.I) for c in cs):
            col = idx[0]
            continue
        if col is not None and col < len(cs) and any(ticker_cell(c, t) for c in cs[:3]):
            v = first_label(cs[col], pats)
            if v:
                return v
    return None


def sections(text):
    """{TICKER: body lines} for every '## ' heading (the first word of the heading)."""
    out, cur = {}, None
    for line in text.splitlines():
        if line.startswith("## "):
            w = (line[3:].split() or [""])[0].strip("*`:,").upper()
            cur = w if w not in out else None
            if cur:
                out[cur] = [line[3:]]
            continue
        if cur:
            out[cur].append(line)
    return out


def label(text, t, step):
    _, pats, hdr, line_re = STEPS[step]
    v = from_table(text, t, hdr, pats)
    if v:
        return v
    body = sections(text).get(t.upper())
    if not body:
        return "-"
    for line in body:
        m = re.search(line_re, line, re.I)
        if m:
            v = first_label(line[m.end():], pats)
            if v:
                return v
    v = first_label(" ".join(body[:25]), pats)
    return v + "*" if v else "-"


def names_in(text):
    """Tickers with a section or a table row (first cell that looks like a ticker)."""
    out = [t for t in sections(text) if re.fullmatch(r"[A-Z0-9][A-Z0-9.\-]{0,11}", t) and t not in ("SUMMARY", "SOURCES", "STATUS")]
    for line in text.splitlines():
        if line.strip().startswith("|") and not is_sep(line):
            c = (cells(line) or [""])[0]
            if re.fullmatch(r"[A-Z0-9][A-Z0-9.\-]{0,11}", c) and c not in out:
                out.append(c)
    return out


def step_file(run, step):
    fs = sorted(f for f in glob.glob(os.path.join(run, STEPS[step][0])) if not re.search(r"(_final|_part\d+|\.[ab])\.md$", f))
    return fs[-1] if fs else None


def yaml_items(text, key):
    """List items of a simple two-space YAML: [{k: v}] for each '- <key>: …' item and the keys below it."""
    items, cur, ind = [], None, None
    for line in text.splitlines():
        m = re.match(r"^(\s*)- (\w+):\s*(.*)$", line)
        if m and m.group(2) == key:
            cur, ind = {key: m.group(3).strip().strip("'\"")}, len(m.group(1)) + 2
            items.append(cur)
            continue
        m = re.match(r"^(\s*)(\w+):\s*(.*)$", line)
        if cur is not None and m and len(m.group(1)) == ind:
            cur[m.group(2)] = m.group(3).strip().strip("'\"")
        elif cur is not None and line.strip() and len(line) - len(line.lstrip()) < ind:
            cur = None
    return items


def run_labels(run):
    out = {}
    for step in STEPS:
        f = step_file(run, step)
        if not f:
            continue
        text = Path(f).read_text(errors="replace")
        out[step] = {t: label(text, t, step) for t in names_in(text)}
    for f in sorted(glob.glob(os.path.join(run, "allocation_*.yaml"))):
        mix = Path(f).stem[len("allocation_"):]
        w = {}
        for it in yaml_items(Path(f).read_text(), "ticker"):
            try:
                w[it["ticker"]] = float(it.get("weight_pct", "nan"))
            except ValueError:
                pass
        out.setdefault("weights", {})[mix] = w
    for f in sorted(glob.glob(os.path.join(run, "check_*.yaml"))):
        mix = Path(f).stem[len("check_"):]
        out.setdefault("rules", {})[mix] = {it["name"]: it.get("status", "") for it in yaml_items(Path(f).read_text(), "name") if "status" in it}
    return out


def usage(sandbox):
    """Cost, tokens, model calls and seconds per step from bench_logs/; blocked and total ./pb calls."""
    logs = Path(sandbox) / "bench_logs"
    steps = collections.defaultdict(lambda: {"cost": 0.0, "tokens_in": 0, "tokens_out": 0, "llm_calls": 0, "seconds": None})
    for f in sorted(logs.glob("*.jsonl")):
        if f.name == "pb_calls.jsonl":
            continue
        s = steps[f.stem]
        for line in f.read_text(errors="replace").splitlines():
            try:
                x = json.loads(line)
            except ValueError:
                continue
            if x.get("type") != "step_finish":
                continue
            p = x.get("part") or {}
            tk, ca = p.get("tokens") or {}, (p.get("tokens") or {}).get("cache") or {}
            s["llm_calls"] += 1
            s["cost"] += p.get("cost") or 0
            s["tokens_in"] += (tk.get("input") or 0) + (ca.get("read") or 0) + (ca.get("write") or 0)
            s["tokens_out"] += (tk.get("output") or 0) + (tk.get("reasoning") or 0)
    tsv = logs / "steps.tsv"
    if tsv.exists():
        for row in tsv.read_text().splitlines():
            c = row.split("\t")
            if len(c) >= 5 and c[4].isdigit():
                steps[c[0]]["seconds"] = int(c[4])
                steps[c[0]]["stopped_by"] = c[6] if len(c) > 6 else "-"
                steps[c[0]]["file_written"] = c[5]
    calls = [json.loads(l) for l in (logs / "pb_calls.jsonl").read_text().splitlines() if l.strip()] if (logs / "pb_calls.jsonl").exists() else []
    tot = {"cost": round(sum(s["cost"] for s in steps.values()), 4), "seconds": sum(s["seconds"] or 0 for s in steps.values()),
           "tokens_in": sum(s["tokens_in"] for s in steps.values()), "tokens_out": sum(s["tokens_out"] for s in steps.values()),
           "llm_calls": sum(s["llm_calls"] for s in steps.values()), "pb_calls": len(calls),
           "blocked": sum(1 for c in calls if c.get("action") == "BLOCKED")}
    return {"steps": dict(steps), "total": tot}


def majority(vals):
    vals = [v.rstrip("*") for v in vals if v and v != "-"]
    if not vals:
        return None
    c = collections.Counter(vals).most_common()
    return c[0][0] if len(c) == 1 or c[0][1] > c[1][1] else None


def stability(runs, step):
    """Share of names (seen in any run) on which every run gives the same label; None with one run."""
    if len(runs) < 2:
        return None
    names = sorted(set().union(*[r.get(step, {}).keys() for r in runs]))
    if not names:
        return None
    same = sum(1 for t in names if len({r.get(step, {}).get(t, "-").rstrip("*") for r in runs}) == 1)
    return round(same / len(names), 3)


def agreement(runs, ref, step):
    names = sorted(t for t, v in ref.get(step, {}).items() if v != "-")
    if not names:
        return None
    ok = sum(1 for t in names if majority([r.get(step, {}).get(t) for r in runs]) == ref[step][t].rstrip("*"))
    return round(ok / len(names), 3)


def weight_spread(runs, mix):
    ws = [r["weights"][mix] for r in runs if mix in r.get("weights", {})]
    if len(ws) < 2:
        return None
    d = [sum(abs(a.get(t, 0) - b.get(t, 0)) for t in set(a) | set(b)) / 2 for a, b in itertools.combinations(ws, 2)]
    return round(sum(d) / len(d), 2)


def score(groups, run_date, reference=None):
    """groups: {label: [sandbox, …]} -> the score document."""
    ref = run_labels(reference) if reference else None
    doc = {"run_date": run_date, "reference": reference, "groups": {}}
    for g, sbs in groups.items():
        runs = [run_labels(os.path.join(sb, "data", "runs", run_date)) for sb in sbs]
        use = [usage(sb) for sb in sbs]
        steps = {}
        for step in STEPS:
            if any(step in r for r in runs):
                steps[step] = {"stability": stability(runs, step), "agreement": agreement(runs, ref, step) if ref else None,
                               "labels": [r.get(step, {}) for r in runs]}
        mixes = sorted(set().union(*[r.get("weights", {}).keys() for r in runs]))
        n = len(sbs)
        doc["groups"][g] = {
            "runs": sbs, "steps": steps,
            "weights": {m: {"spread_pts": weight_spread(runs, m), "runs": [r.get("weights", {}).get(m) for r in runs]} for m in mixes},
            "failing_rules": [{m: sorted(k for k, v in r.get("rules", {}).get(m, {}).items() if v.lower() == "fail")
                               for m in r.get("rules", {})} for r in runs],
            "usage": use,
            "mean": {k: round(sum(u["total"][k] for u in use) / n, 3) for k in ("cost", "seconds", "blocked", "llm_calls", "pb_calls")},
        }
    return doc


def fmt(v, pct=False):
    if v is None:
        return "-"
    return f"{100 * v:.0f}%" if pct else f"{v:g}"


def markdown(doc):
    out = [f"## Scores (run {doc['run_date']})", ""]
    steps = [s for s in STEPS if any(s in g["steps"] for g in doc["groups"].values())]
    out += ["| Model | Runs | " + " | ".join(f"{s} stable / agrees" for s in steps) + " | Cost $ (mean) | Minutes (mean) | Blocked calls |",
            "|---" * (len(steps) + 5) + "|"]
    for name, g in doc["groups"].items():
        st = [f"{fmt(g['steps'].get(s, {}).get('stability'), True)} / {fmt(g['steps'].get(s, {}).get('agreement'), True)}" for s in steps]
        m = g["mean"]
        out.append(f"| {name} | {len(g['runs'])} | " + " | ".join(st) + f" | {m['cost']:.2f} | {m['seconds'] / 60:.0f} | {m['blocked']:g} |")
    out.append("")
    for name, g in doc["groups"].items():
        for mix, w in g["weights"].items():
            out.append(f"- {name}, mix {mix}: weight spread between runs {fmt(w['spread_pts'])} points")
        for i, fr in enumerate(g["failing_rules"]):
            for mix, rules in fr.items():
                if rules:
                    out.append(f"- {name}, run {i + 1}, check {mix}: failing {', '.join(rules)}")
    out.append("")
    out.append("Stability: share of names on which every run of the model gives the same label; agrees: the model's "
               "majority label against the reference run. A label marked * was guessed from the section text.")
    return "\n".join(out) + "\n"


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0], formatter_class=argparse.RawDescriptionHelpFormatter,
                                 epilog=__doc__.split("\n\n", 2)[2])
    sub = ap.add_subparsers(dest="cmd", required=True)
    lb = sub.add_parser("labels", help="print the labels of one run folder")
    lb.add_argument("run")
    sc = sub.add_parser("score", help="score the runs of every model")
    sc.add_argument("--run-date", required=True)
    sc.add_argument("--reference", help="the reference run folder (data/runs/<date>) to agree with")
    sc.add_argument("--out", help="write score.json and score.md here")
    sc.add_argument("runs", nargs="+", metavar="LABEL=SANDBOX")
    a = ap.parse_args(argv)
    if a.cmd == "labels":
        print(json.dumps(run_labels(a.run), indent=1))
        return 0
    groups = collections.OrderedDict()
    for r in a.runs:
        k, _, v = r.partition("=")
        if not v:
            ap.error(f"{r}: give LABEL=SANDBOX")
        groups.setdefault(k, []).append(v)
    doc = score(groups, a.run_date, a.reference)
    md = markdown(doc)
    if a.out:
        Path(a.out).mkdir(parents=True, exist_ok=True)
        Path(a.out, "score.json").write_text(json.dumps(doc, indent=1) + "\n")
        Path(a.out, "score.md").write_text(md)
        print(json.dumps({"written": [str(Path(a.out, "score.json")), str(Path(a.out, "score.md"))]}))
    else:
        sys.stdout.write(md)
    return 0


if __name__ == "__main__":
    sys.exit(main())
