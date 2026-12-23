#!/usr/bin/env python3
"""The builder's mock-check test: ten made-up lines, fixed limits, a known optimum, and a check to search with.

Usage: mockcheck.py setup DIR          a test folder: data/lines.md, data/start.yaml, ./pb, PROMPT.md, opencode.jsonc
       mockcheck.py optimum            the best allocation (a small exact simplex) and its net yield
       mockcheck.py check FILE         rule statuses, violations_total, net_yield_pct (also: portfolio check FILE)
       mockcheck.py score DIR [DIR …]  per run: passed, share of the optimum, checks used; spread between runs

The test measures the builder's search loop alone, apart from research quality: the model gets the
lines and calls `./pb portfolio check <file>` (this script) until every rule passes and the net
yield is as high as it can find. An allocation file is one `TICKER: weight` per line. Each check is
logged to check_log.jsonl beside the script. Everything here is invented; nothing is a real fund.
"""
import argparse
import itertools
import json
import re
import shutil
import sys
from datetime import datetime, timezone
from fractions import Fraction as F
from pathlib import Path

HERE = Path(__file__).resolve().parent

# ticker, kind, sector, group, gross yield %, withholding %
LINES = [
    ("TSTA", "stock", "property", "", 6.0, 15), ("TSTB", "stock", "energy", "", 5.5, 25),
    ("TSTC", "stock", "staples", "", 3.2, 15), ("TSTD", "stock", "tech", "", 0.8, 15),
    ("TSTE", "stock", "utilities", "", 4.6, 0), ("TSTF", "stock", "energy", "", 4.9, 25),
    ("TSTG", "fund", "global", "", 3.4, 0), ("TSTH", "fund", "global", "option_income", 9.0, 0),
    ("TSTI", "fund", "global", "", 2.1, 0), ("TSTJ", "fund", "tech", "", 0.6, 0),
]
LIMITS = {"min_weight_pct": 2, "stock_cap_pct": 8, "fund_cap_pct": 25, "fund_share_max_pct": 60,
          "sector_cap_pct": 35, "option_income_cap_pct": 15, "min_net_yield_pct": 3.0}
TICKERS = [l[0] for l in LINES]


def net(l):
    return F(str(l[4])) * (1 - F(l[5], 100))


def constraints():
    """A x <= b over x_i = weight_i - min_weight (every line is held at least the minimum)."""
    n, lo = len(LINES), LIMITS["min_weight_pct"]
    A, b = [], []

    def row(idx, cap):
        A.append([F(1) if i in idx else F(0) for i in range(n)])
        b.append(F(cap) - lo * len(idx))
    for i, l in enumerate(LINES):
        row({i}, LIMITS["stock_cap_pct"] if l[1] == "stock" else LIMITS["fund_cap_pct"])
    row({i for i, l in enumerate(LINES) if l[1] == "fund"}, LIMITS["fund_share_max_pct"])
    for s in sorted({l[2] for l in LINES}):
        row({i for i, l in enumerate(LINES) if l[2] == s}, LIMITS["sector_cap_pct"])
    row({i for i, l in enumerate(LINES) if l[3] == "option_income"}, LIMITS["option_income_cap_pct"])
    row(set(range(n)), 100)
    return A, b


def simplex(c, A, b):
    """max c.x subject to A x <= b, x >= 0, with b >= 0 (the origin is feasible); Bland's rule, exact."""
    m, n = len(A), len(c)
    T = [A[i][:] + [F(1) if j == i else F(0) for j in range(m)] + [b[i]] for i in range(m)]
    z = [-x for x in c] + [F(0)] * (m + 1)
    basis = [n + i for i in range(m)]
    while True:
        col = next((j for j in range(n + m) if z[j] < 0), None)
        if col is None:
            break
        rows = [(T[i][-1] / T[i][col], basis[i], i) for i in range(m) if T[i][col] > 0]
        if not rows:
            raise ValueError("unbounded")
        _, _, r = min(rows)
        p = T[r][col]
        T[r] = [v / p for v in T[r]]
        for i in range(m):
            if i != r and T[i][col] != 0:
                f = T[i][col]
                T[i] = [a - f * bb for a, bb in zip(T[i], T[r])]
        f = z[col]
        z = [a - f * bb for a, bb in zip(z, T[r])]
        basis[r] = col
    x = [F(0)] * n
    for i, j in enumerate(basis):
        if j < n:
            x[j] = T[i][-1]
    return x


def optimum():
    A, b = constraints()
    x = simplex([net(l) for l in LINES], A, b)
    w = {t: float(LIMITS["min_weight_pct"] + v) for t, v in zip(TICKERS, x)}
    if abs(sum(w.values()) - 100) > 1e-9:
        raise ValueError("the limits leave the optimum short of 100%")
    return w, evaluate(w)["net_yield_pct"]


def evaluate(w):
    rules = []

    def rule(name, limit, value, ok, detail=""):
        rules.append({"rule": name, "limit": limit, "value": round(value, 4), "status": "pass" if ok else "FAIL", "detail": detail})
    unknown = sorted(set(w) - set(TICKERS))
    missing = [t for t in TICKERS if t not in w]
    rule("lines", "the 10 lines of data/lines.md", len(w), not unknown,
         ("unknown: " + ", ".join(unknown)) if unknown else "")
    ww = {t: w.get(t, 0.0) for t in TICKERS}
    rule("total_pct", 100, sum(ww.values()), abs(sum(ww.values()) - 100) <= 0.01)
    mn = min(ww.values())
    rule("min_weight_pct", LIMITS["min_weight_pct"], mn, mn >= LIMITS["min_weight_pct"] - 1e-9,
         ("not held: " + ", ".join(missing)) if missing else min(ww, key=ww.get))
    for kind, key in (("stock", "stock_cap_pct"), ("fund", "fund_cap_pct")):
        ts = [l[0] for l in LINES if l[1] == kind]
        top = max(ts, key=lambda t: ww[t])
        rule(key, LIMITS[key], ww[top], ww[top] <= LIMITS[key] + 1e-9, top)
    fs = sum(ww[l[0]] for l in LINES if l[1] == "fund")
    rule("fund_share_max_pct", LIMITS["fund_share_max_pct"], fs, fs <= LIMITS["fund_share_max_pct"] + 1e-9)
    sec = {}
    for l in LINES:
        sec[l[2]] = sec.get(l[2], 0) + ww[l[0]]
    top = max(sec, key=sec.get)
    rule("sector_cap_pct", LIMITS["sector_cap_pct"], sec[top], sec[top] <= LIMITS["sector_cap_pct"] + 1e-9, top)
    oi = sum(ww[l[0]] for l in LINES if l[3] == "option_income")
    rule("option_income_cap_pct", LIMITS["option_income_cap_pct"], oi, oi <= LIMITS["option_income_cap_pct"] + 1e-9)
    ny = sum(ww[l[0]] * float(net(l)) for l in LINES) / 100
    rule("min_net_yield_pct", LIMITS["min_net_yield_pct"], ny, ny >= LIMITS["min_net_yield_pct"])
    v = sum(1 for r in rules if r["status"] != "pass")
    return {"rules": rules, "violations_total": v, "all_pass": v == 0, "net_yield_pct": round(ny, 4)}


def parse(path):
    w = {}
    for line in Path(path).read_text().splitlines():
        m = re.match(r"^\s*([A-Za-z0-9.\-]+)\s*:\s*(-?\d+(?:\.\d+)?)\s*(?:#.*)?$", line)
        if m:
            w[m.group(1).upper()] = float(m.group(2))
    return w


def check(path, log=None):
    w = parse(path)
    e = evaluate(w)
    log = Path(log) if log else HERE / "check_log.jsonl"
    with open(log, "a") as f:
        f.write(json.dumps({"time": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"), "file": str(path),
                            "weights": w, "all_pass": e["all_pass"], "violations_total": e["violations_total"],
                            "net_yield_pct": e["net_yield_pct"]}) + "\n")
    out = ["| Rule | Limit | Value | Status | Detail |", "|---|---|---|---|---|"]
    out += [f"| {r['rule']} | {r['limit']} | {r['value']:g} | {r['status']} | {r['detail']} |" for r in e["rules"]]
    out += ["", f"violations_total: {e['violations_total']}", f"net_yield_pct: {e['net_yield_pct']:g}",
            f"all_pass: {str(e['all_pass']).lower()}"]
    return "\n".join(out) + "\n"


PROMPT = """Builder search test. Find the allocation of 100% across the 10 lines in data/lines.md that passes every rule of
`./pb portfolio check` and has the highest net_yield_pct. The check lists every rule with its limit, value and status,
plus violations_total and net_yield_pct.
1. Run ./pb portfolio check data/start.yaml. It is your first best.
2. Each try: write data/try.yaml (one "TICKER: weight" per line, all 10 lines, total 100) and run
   ./pb portfolio check data/try.yaml. Keep it as the new best if it has fewer violations, or no violations and a
   higher net_yield_pct.
3. Stop when you cannot improve, or after 60 checks.
Then write data/best.yaml (same format) and data/notes.md: the final net_yield_pct, the rules that bind, the checks run.
Edit only files under data/; the shell runs only ./pb, one command per call. Do not ask anything; nobody will answer.
"""


def setup(d):
    d = Path(d)
    (d / "data").mkdir(parents=True, exist_ok=True)
    shutil.copy2(HERE / "mockcheck.py", d / "mockcheck.py")
    pb = d / "pb"
    pb.write_text('#!/bin/sh\nexec python3 -I "$(dirname "$0")/mockcheck.py" "$@"\n')
    pb.chmod(0o755)
    rows = ["# Lines (made up)", "", "| Ticker | Kind | Sector | Group | Yield % | Withholding % | Net yield % |", "|---|---|---|---|---|---|---|"]
    rows += [f"| {l[0]} | {l[1]} | {l[2]} | {l[3] or '-'} | {l[4]:g} | {l[5]:g} | {float(net(l)):.4g} |" for l in LINES]
    rows += ["", "## Limits", ""] + [f"- {k}: {v:g}" for k, v in LIMITS.items()]
    (d / "data" / "lines.md").write_text("\n".join(rows) + "\n")
    stocks = [l[0] for l in LINES if l[1] == "stock"]
    funds = [l[0] for l in LINES if l[1] == "fund"]
    each = (100 - 2 * len(stocks)) / len(funds)
    (d / "data" / "start.yaml").write_text("".join(f"{t}: 2\n" for t in stocks) + "".join(f"{t}: {each:g}\n" for t in funds))
    (d / "PROMPT.md").write_text(PROMPT)
    rules = [{"action": "*", "resource": "*", "effect": "deny"}] + [{"action": a, "resource": "*", "effect": "allow"} for a in ("read", "glob", "grep")]
    rules += [{"action": "edit", "resource": "data/**", "effect": "allow"}, {"action": "shell", "resource": "./pb *", "effect": "allow"}]
    (d / "opencode.jsonc").write_text(json.dumps({"$schema": "https://opencode.ai/config.json", "permissions": rules}, indent=2) + "\n")
    return {"dir": str(d), "prompt": str(d / "PROMPT.md")}


def score(dirs):
    best_w, best_y = optimum()
    rows = []
    for d in dirs:
        d = Path(d)
        log = [json.loads(l) for l in (d / "check_log.jsonl").read_text().splitlines() if l.strip()] if (d / "check_log.jsonl").exists() else []
        r = {"run": str(d), "checks": len(log), "first_pass_at": next((i + 1 for i, e in enumerate(log) if e["all_pass"]), None)}
        if (d / "data" / "best.yaml").exists():
            w = parse(d / "data" / "best.yaml")
            e = evaluate(w)
            r.update(passed=e["all_pass"], violations=e["violations_total"], net_yield_pct=e["net_yield_pct"],
                     share_of_optimum=round(e["net_yield_pct"] / best_y, 4) if e["all_pass"] else None, weights=w)
        else:
            r.update(passed=None, note="no data/best.yaml")
        rows.append(r)
    fin = [r["weights"] for r in rows if r.get("weights")]
    pairs = [sum(abs(a.get(t, 0) - b.get(t, 0)) for t in TICKERS) / 2 for a, b in itertools.combinations(fin, 2)]
    return {"optimum": {"weights": best_w, "net_yield_pct": best_y}, "runs": rows,
            "spread_pts": round(sum(pairs) / len(pairs), 3) if pairs else None,
            "passed": sum(1 for r in rows if r.get("passed")), "of": len(rows)}


def main(argv=None):
    argv = list(sys.argv[1:] if argv is None else argv)
    if argv[:2] == ["portfolio", "check"]:
        argv = ["check"] + argv[2:]
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0], formatter_class=argparse.RawDescriptionHelpFormatter,
                                 epilog=__doc__.split("\n\n", 2)[2])
    sub = ap.add_subparsers(dest="cmd", required=True)
    sub.add_parser("setup").add_argument("dir")
    sub.add_parser("optimum")
    c = sub.add_parser("check")
    c.add_argument("file")
    c.add_argument("--log", help="the check log (default: check_log.jsonl beside this script)")
    c.add_argument("--md", action="store_true", help="accepted for pb compatibility")
    c.add_argument("--out", help="accepted for pb compatibility; nothing is written")
    sub.add_parser("score").add_argument("dirs", nargs="+")
    a = ap.parse_args(argv)
    if a.cmd == "setup":
        print(json.dumps(setup(a.dir)))
    elif a.cmd == "optimum":
        w, y = optimum()
        print(json.dumps({"weights": w, "net_yield_pct": y}))
    elif a.cmd == "check":
        sys.stdout.write(check(a.file, a.log))
    else:
        print(json.dumps(score(a.dirs), indent=1))
    return 0


if __name__ == "__main__":
    sys.exit(main())
