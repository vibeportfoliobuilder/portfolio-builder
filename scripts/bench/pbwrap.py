#!/usr/bin/env python3
"""The bench sandbox's ./pb: runs pb.real offline and logs every call (installed by sandbox.py).

Usage: ./pb <pb arguments>      (inside a sandbox built by scripts/bench/sandbox.py)

`pb ep …` is answered from the stored files (no request is made; `ep quota` answers offline),
`pb edgar <T>` prints the stored data/stocks/<T>/edgar.yaml, and the commands bench.json lists
under "block" (web search, fetch-url, the screener, news search/read and any connector a fork
names) are refused. Everything else runs pb.real. Each call is one JSON line in
bench_logs/pb_calls.jsonl (PB_BENCH_LOG overrides) with the step from PB_BENCH_STEP and its action:
ALLOWED, MOCKED, STORED or BLOCKED.
"""
import json
import os
import subprocess
import sys
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(os.path.abspath(__file__)).parent

OFFLINE = "offline bench: "


def words(args):
    """The command words of a pb call, without flags (and without --data's value)."""
    out, skip = [], False
    for a in args:
        if skip:
            skip = False
        elif a == "--data":
            skip = True
        elif not a.startswith("-"):
            out.append(a)
    return out


def decide(args, cfg, root=ROOT):
    """-> (action, text to print or None to run pb.real, exit code)."""
    w = words(args)
    if not w or w[0] == "help" or "-h" in args or "--help" in args:
        return "ALLOWED", None, 0
    for b in cfg.get("block", []):
        bw = b.split()
        if w[:len(bw)] == bw:
            return "BLOCKED", json.dumps({"error": OFFLINE + f"./pb {b} is disabled. Use the data files only; "
                                          "what they lack is DATA UNAVAILABLE."}), 2
    if w[0] == "ep":
        if w[1:2] == ["quota"]:
            return "MOCKED", json.dumps({"offline": True, "requests": 0, "note": OFFLINE + "Eulerpool is not called"}), 0
        return "MOCKED", json.dumps({
            "status": "rate_limited", "offline": True, "requests": 0,
            "note": OFFLINE + "Eulerpool is not called. The files already under data/ are kept: cite them with "
                    "their as_of, never as DATA UNAVAILABLE.",
            "kept": "every existing data/stocks/<T>/ and data/etfs/<T>/ file"}), 0
    if w[0] == "edgar":
        t = w[1:]
        if "--watchlist" in args or len(t) != 1:
            return "BLOCKED", json.dumps({"error": OFFLINE + "./pb edgar reads the stored data/stocks/<T>/edgar.yaml, "
                                          "one ticker per call."}), 2
        p = root / "data" / "stocks" / t[0].upper() / "edgar.yaml"
        if p.is_file():
            return "STORED", f"# {OFFLINE}the stored SEC filing list for {t[0].upper()} (data/stocks/{t[0].upper()}/edgar.yaml); " \
                             "filings cannot be opened (./pb fetch-url is disabled).\n" + p.read_text(), 0
        return "BLOCKED", json.dumps({"error": OFFLINE + f"no stored edgar.yaml for {t[0]}: DATA UNAVAILABLE."}), 2
    return "ALLOWED", None, 0


def log(args, action, rc, root=ROOT):
    p = Path(os.environ.get("PB_BENCH_LOG") or root / "bench_logs" / "pb_calls.jsonl")
    p.parent.mkdir(parents=True, exist_ok=True)
    rec = {"time": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"), "step": os.environ.get("PB_BENCH_STEP", ""),
           "args": args, "action": action, "rc": rc}
    with open(p, "a") as f:
        f.write(json.dumps(rec) + "\n")


def main(argv=None, root=ROOT):
    args = list(sys.argv[1:] if argv is None else argv)
    try:
        cfg = json.loads((root / "bench.json").read_text())
    except (OSError, ValueError):
        cfg = {}
    action, text, rc = decide(args, cfg, root)
    if text is not None:
        print(text)
        log(args, action, rc, root)
        return rc
    real = root / "pb.real"
    if not real.is_file():
        print(__doc__ + f"\nno pb.real beside this wrapper ({root}): build a sandbox with sandbox.py", file=sys.stderr)
        return 2
    rc = subprocess.call([str(real)] + args, cwd=os.getcwd())
    log(args, action, rc, root)
    return rc


if __name__ == "__main__":
    sys.exit(main())
