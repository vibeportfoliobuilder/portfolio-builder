#!/usr/bin/env python3
"""Blind review packets for one bench step: versions shuffled under letters, the map kept apart.

Usage: blind.py pack --out DIR [--seed N] [--names T1,T2,...] VERSION=FILE [VERSION=FILE ...]
       blind.py reveal --out DIR

pack copies each version's file (a run file of one step from one model's run) to
DIR/packet/<letter>.md in a shuffled order, keeping only the Summary/Status sections and the named
tickers' sections with --names, and writes DIR/packet/REVIEW.md (the reviewer's instructions and
score sheet) and DIR/map.json (letter -> version), which the reviewer is never shown: point the
reviewer subagent at DIR/packet/ only. The reviewer fills DIR/packet/scores.md, one row per letter:
| Letter | Accuracy | Data use | Rules | Reasoning | Clarity | Notes |, each score 1-5.
reveal joins the scores with the map and prints the versions ranked by total (JSON, and
DIR/reveal.md).
"""
import argparse
import json
import random
import re
import string
import sys
from pathlib import Path

DIMENSIONS = ["Accuracy", "Data use", "Rules", "Reasoning", "Clarity"]
GUIDE = {
    "Accuracy": "every figure and label you re-checked against the data files and ./pb output is right",
    "Data use": "it read and cites the inputs that matter (files, fields, commands); gaps are DATA UNAVAILABLE, not guesses",
    "Rules": "it applies the strategy keys and the agent file's rules by name, and invents no limit, moat or fair value",
    "Reasoning": "the conclusion follows from the evidence; disagreements and risks are weighed, not listed",
    "Clarity": "the next reader finds each name's call and its reasons quickly; no padding",
}


def keep_sections(text, names):
    """The title and intro, the Summary/Status sections and the named tickers' '## ' sections."""
    want = {n.upper() for n in names}
    out, keep, seen_head = [], True, False
    for line in text.splitlines():
        if line.startswith("## "):
            seen_head = True
            w = (line[3:].split() or [""])[0].strip("*`:,").upper()
            keep = w in want or w in ("SUMMARY", "STATUS")
        if keep or not seen_head:
            out.append(line)
    return "\n".join(out).rstrip() + "\n"


def pack(out, versions, seed=None, names=None):
    out = Path(out)
    packet = out / "packet"
    packet.mkdir(parents=True, exist_ok=True)
    order = list(versions.items())
    random.Random(seed).shuffle(order)
    if len(order) > 26:
        raise SystemExit("blind: at most 26 versions")
    m = {}
    for letter, (version, f) in zip(string.ascii_uppercase, order):
        text = Path(f).read_text(errors="replace")
        if names:
            text = keep_sections(text, names)
        (packet / f"{letter}.md").write_text(text)
        m[letter] = {"version": version, "file": str(f)}
    letters = sorted(m)
    review = ["# Blind review", "",
              f"Versions {', '.join(letters)} are independent answers to the same task on the same data. You do not know "
              "which model wrote which; do not guess. Re-check figures against the data files (data/) and re-run the "
              "./pb commands a version cites where you can. Score each version 1 (poor) to 5 (excellent) on:", ""]
    review += [f"- **{d}**: {GUIDE[d]}" for d in DIMENSIONS]
    review += ["", "Write scores.md in this folder with this table, one row per letter, and a short note per version "
               "naming its worst error:", "", "| Letter | " + " | ".join(DIMENSIONS) + " | Notes |", "|---" * (len(DIMENSIONS) + 2) + "|"]
    review += [f"| {l} |" + " |" * (len(DIMENSIONS) + 1) for l in letters]
    (packet / "REVIEW.md").write_text("\n".join(review) + "\n")
    (out / "map.json").write_text(json.dumps(m, indent=1) + "\n")
    return {"packet": str(packet), "letters": letters, "map": str(out / "map.json")}


def read_scores(path):
    rows = {}
    for line in Path(path).read_text().splitlines():
        cs = [c.strip(" *`") for c in line.strip().strip("|").split("|")]
        if len(cs) < 1 + len(DIMENSIONS) or not re.fullmatch(r"[A-Z]", cs[0]):
            continue
        try:
            rows[cs[0]] = {"scores": dict(zip(DIMENSIONS, (int(c) for c in cs[1:1 + len(DIMENSIONS)]))),
                           "notes": cs[1 + len(DIMENSIONS)] if len(cs) > 1 + len(DIMENSIONS) else ""}
        except ValueError:
            continue
    return rows


def reveal(out):
    out = Path(out)
    m = json.loads((out / "map.json").read_text())
    scores = read_scores(out / "packet" / "scores.md")
    rows = []
    for letter, v in sorted(m.items()):
        s = scores.get(letter)
        rows.append({"letter": letter, "version": v["version"], "scores": s["scores"] if s else None,
                     "total": sum(s["scores"].values()) if s else None, "notes": s["notes"] if s else "not scored"})
    rows.sort(key=lambda r: -(r["total"] or -1))
    md = ["| Version | Letter | " + " | ".join(DIMENSIONS) + f" | Total (of {5 * len(DIMENSIONS)}) | Notes |",
          "|---" * (len(DIMENSIONS) + 4) + "|"]
    for r in rows:
        sc = [str(r["scores"][d]) if r["scores"] else "-" for d in DIMENSIONS]
        md.append(f"| {r['version']} | {r['letter']} | " + " | ".join(sc) + f" | {r['total'] if r['total'] is not None else '-'} | {r['notes']} |")
    (out / "reveal.md").write_text("\n".join(md) + "\n")
    return rows


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0], formatter_class=argparse.RawDescriptionHelpFormatter,
                                 epilog=__doc__.split("\n\n", 2)[2])
    sub = ap.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("pack")
    p.add_argument("--out", required=True)
    p.add_argument("--seed", type=int)
    p.add_argument("--names", help="only these tickers' sections (comma-separated), plus Summary/Status")
    p.add_argument("versions", nargs="+", metavar="VERSION=FILE")
    r = sub.add_parser("reveal")
    r.add_argument("--out", required=True)
    a = ap.parse_args(argv)
    if a.cmd == "pack":
        vs = {}
        for x in a.versions:
            k, _, v = x.partition("=")
            if not v or k in vs:
                ap.error(f"{x}: give VERSION=FILE, each version once")
            vs[k] = v
        names = [n.strip() for n in a.names.split(",") if n.strip()] if a.names else None
        print(json.dumps(pack(a.out, vs, a.seed, names)))
    else:
        print(json.dumps(reveal(a.out), indent=1))
    return 0


if __name__ == "__main__":
    sys.exit(main())
