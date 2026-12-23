#!/usr/bin/env python3
"""Builds an offline bench sandbox: a copy of the repository outside the working tree for /model-bench.

Usage: sandbox.py --dest DIR [--repo DIR] [--pb PATH] [--reference-run DATE] [--run-date DATE]
                  [--drop FILE ...] [--exclude PATH ...] [--block CMD ...] [--force]

The copy holds the agent and skill files, the assistant configs and data/ without the account and
holdings folders (data/portfolio, data/secrets, data/memory, data/sessions), data/report and
data/bench (outputs, not inputs), .env files, .git, and every path a fork lists in .bench-exclude
at the repository root (one path or glob per line, # comments; a "block: <pb command>" line makes
the wrapper refuse that command). A bench run sends the copied data to the candidate model's
provider: nothing about the account may be in it. The built pb becomes pb.real and ./pb is the
offline wrapper (pbwrap.py).
data/runs/ is copied only for --reference-run, into data/runs/<run-date>, so every candidate reads
the same upstream files; --drop removes the files the candidate step must write itself.
In the copy, OpenCode agents run as `mode: all` (so `opencode run --agent` starts them), the shell
runs only ./pb, edits stay under data/, and every "ask" rule is "deny" (nobody answers).
"""
import argparse
import fnmatch
import json
import os
import re
import shutil
import stat
import sys
from datetime import datetime, timezone
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parent.parent

# What a bench step reads besides data/.
COPY = [".agents", ".claude", ".codex", ".opencode", ".grok", "AGENTS.md", "CLAUDE.md",
        "CONTRIBUTING.md", "README.md", "opencode.jsonc"]
# Never copied, whatever a flag says: the account, its secrets, memory and session logs.
NEVER = ["data/portfolio", "data/secrets", "data/memory", "data/sessions", ".git", ".env", ".env.*",
         ".claude/settings.local.json", "data/bench", "data/report"]
# Commands the wrapper refuses offline (a fork adds its connectors with --block or .bench-exclude's "block:" lines).
BLOCK = ["search", "fetch-url", "ly", "news search", "news read", "screen enrich"]


def read_exclude_file(repo):
    """-> (paths, blocked commands) from <repo>/.bench-exclude; a "block: <cmd>" line names a pb command."""
    paths, blocks = [], []
    p = Path(repo) / ".bench-exclude"
    if not p.exists():
        return paths, blocks
    for line in p.read_text().splitlines():
        line = line.split("#", 1)[0].strip()
        if not line:
            continue
        if line.startswith("block:"):
            blocks.append(line[len("block:"):].strip())
        else:
            paths.append(line.strip("/"))
    return paths, blocks


def excluded(rel, patterns):
    """rel (a / path under the repo) matches a pattern: the path itself, a folder above it, or a glob on it or its name."""
    for p in patterns:
        if rel == p or rel.startswith(p + "/"):
            return True
        if any(c in p for c in "*?[") and (fnmatch.fnmatch(rel, p) or fnmatch.fnmatch(rel.rsplit("/", 1)[-1], p)):
            return True
    return False


def inside(child, parent):
    child, parent = Path(child).resolve(), Path(parent).resolve()
    return child == parent or parent in child.parents


def copy_tree(src_root, rel, dst_root, patterns, skipped):
    """Copies src_root/rel to dst_root/rel, keeping symlinks as links, leaving out what patterns match."""
    src = Path(src_root) / rel
    if excluded(rel, patterns):
        skipped.append(rel)
        return
    dst = Path(dst_root) / rel
    if src.is_symlink():
        dst.parent.mkdir(parents=True, exist_ok=True)
        os.symlink(os.readlink(src), dst)
    elif src.is_dir():
        dst.mkdir(parents=True, exist_ok=True)
        for child in sorted(os.listdir(src)):
            copy_tree(src_root, f"{rel}/{child}", dst_root, patterns, skipped)
    elif src.is_file():
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst)


def strip_jsonc(text):
    """JSONC -> JSON: drops // and /* */ comments and trailing commas outside strings."""
    out, i, n, in_str = [], 0, len(text), False
    while i < n:
        c = text[i]
        if in_str:
            out.append(c)
            if c == "\\" and i + 1 < n:
                out.append(text[i + 1])
                i += 1
            elif c == '"':
                in_str = False
        elif c == '"':
            in_str = True
            out.append(c)
        elif text.startswith("//", i):
            while i < n and text[i] != "\n":
                i += 1
            continue
        elif text.startswith("/*", i):
            j = text.find("*/", i + 2)
            i = n if j < 0 else j + 2
            continue
        else:
            out.append(c)
        i += 1
    return re.sub(r",(\s*[}\]])", r"\1", "".join(out))


# Rules appended to the copy's opencode.jsonc (the last matching rule wins): only ./pb, edits in data/, no web.
OFFLINE_RULES = [
    {"action": "shell", "resource": "*", "effect": "deny"},
    {"action": "shell", "resource": "./pb *", "effect": "allow"},
    {"action": "edit", "resource": "*", "effect": "deny"},
    {"action": "edit", "resource": "data/**", "effect": "allow"},
] + [{"action": a, "resource": "*", "effect": "deny"} for a in ("webfetch", "websearch", "browser", "subagent", "question")]


def offline_opencode(dest):
    """Rewrites the copy's OpenCode config and agent pointers for an unattended offline run."""
    cfg = Path(dest) / "opencode.jsonc"
    if cfg.exists():
        doc = json.loads(strip_jsonc(cfg.read_text()))
        rules = [dict(r, effect="deny") if r.get("effect") == "ask" else r for r in doc.get("permissions", [])]
        doc["permissions"] = rules + OFFLINE_RULES
        cfg.write_text("// Offline bench copy, written by scripts/bench/sandbox.py.\n" + json.dumps(doc, indent=2) + "\n")
    for f in sorted((Path(dest) / ".opencode" / "agents").glob("*.md")):
        t = f.read_text()
        t = re.sub(r"(?m)^mode: subagent$", "mode: all", t)
        t = re.sub(r'(?m)^(\s*- \{ action: shell, resource: )"\*"(, effect: allow \})', r'\1"./pb *"\2', t)
        t = re.sub(r'(?m)^(\s*- \{ action: edit, resource: )"\*"(, effect: allow \})', r'\1"data/**"\2', t)
        t = re.sub(r"(?m)^(\s*- \{.*effect: )ask( \})", r"\1deny\2", t)
        f.write_text(t)


def install_wrapper(dest, pb):
    shutil.copy2(pb, Path(dest) / "pb.real")
    w = Path(dest) / "pb"
    shutil.copy2(HERE / "pbwrap.py", w)
    for p in (w, Path(dest) / "pb.real"):
        p.chmod(p.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)


def build(repo, dest, pb=None, reference_run=None, run_date=None, drop=(), exclude=(), block=(), force=False):
    repo, dest = Path(repo).resolve(), Path(dest).resolve()
    if inside(dest, repo) or inside(repo, dest):
        raise SystemExit(f"sandbox: {dest} is inside the repository (or holds it); give a folder outside it")
    if dest.exists() and any(dest.iterdir()):
        if not force:
            raise SystemExit(f"sandbox: {dest} is not empty (--force replaces it)")
        shutil.rmtree(dest)
    pb = Path(pb) if pb else repo / "pb"
    if not pb.is_file():
        raise SystemExit(f"sandbox: no pb binary at {pb} (make build first, or --pb)")
    fork_paths, fork_blocks = read_exclude_file(repo)
    patterns = NEVER + fork_paths + [e.strip("/") for e in exclude]
    dest.mkdir(parents=True, exist_ok=True)
    skipped = []
    for rel in COPY:
        if (repo / rel).exists() or (repo / rel).is_symlink():
            copy_tree(repo, rel, dest, patterns, skipped)
    data = repo / "data"
    if data.is_dir():
        (dest / "data").mkdir(exist_ok=True)
        for child in sorted(os.listdir(data)):
            if child == "runs":
                continue
            copy_tree(repo, f"data/{child}", dest, patterns, skipped)
    run_date = run_date or reference_run
    copied_run = []
    if reference_run:
        src = data / "runs" / reference_run
        if not src.is_dir():
            raise SystemExit(f"sandbox: no reference run {src}")
        tmp_skip = []
        copy_tree(repo, f"data/runs/{reference_run}", dest, patterns, tmp_skip)
        skipped += tmp_skip
        if run_date != reference_run:
            os.replace(dest / "data/runs" / reference_run, dest / "data/runs" / run_date)
        for f in drop:
            for p in (dest / "data/runs" / run_date).glob(f):
                if p.is_dir():
                    shutil.rmtree(p)
                else:
                    p.unlink()
        copied_run = sorted(str(p.relative_to(dest)) for p in (dest / "data/runs" / run_date).rglob("*") if p.is_file())
    offline_opencode(dest)
    install_wrapper(dest, pb)
    (dest / "bench_logs").mkdir(exist_ok=True)
    cfg = {"created": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"), "run_date": run_date,
           "reference_run": reference_run, "block": BLOCK + fork_blocks + list(block), "excluded": patterns}
    (dest / "bench.json").write_text(json.dumps(cfg, indent=2) + "\n")
    return {"sandbox": str(dest), "run_date": run_date, "skipped": skipped, "run_files": copied_run,
            "blocked_commands": cfg["block"]}


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0], formatter_class=argparse.RawDescriptionHelpFormatter,
                                 epilog=__doc__.split("\n\n", 2)[2])
    ap.add_argument("--dest", required=True, help="the sandbox folder, outside the repository")
    ap.add_argument("--repo", default=str(REPO), help="the repository to copy (default: this one)")
    ap.add_argument("--pb", help="the built pb binary (default: <repo>/pb)")
    ap.add_argument("--reference-run", help="copy data/runs/<DATE> as the upstream every candidate reads")
    ap.add_argument("--run-date", help="the run folder name in the copy (default: the reference run's)")
    ap.add_argument("--drop", action="append", default=[], help="a run file (glob) to remove from the copied run (repeatable)")
    ap.add_argument("--exclude", action="append", default=[], help="one more path or glob never to copy (repeatable)")
    ap.add_argument("--block", action="append", default=[], help="one more pb command the wrapper refuses, e.g. 'mybroker sync'")
    ap.add_argument("--force", action="store_true", help="replace a non-empty destination")
    a = ap.parse_args(argv)
    r = build(a.repo, a.dest, a.pb, a.reference_run, a.run_date, a.drop, a.exclude, a.block, a.force)
    json.dump(r, sys.stdout, indent=1)
    print()


if __name__ == "__main__":
    main()
