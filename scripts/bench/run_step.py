#!/usr/bin/env python3
"""Runs one bench step (one agent, one model) in a sandbox with a watchdog and a spend stop.

Usage: run_step.py --sandbox DIR --step ID --model MODEL (--prompt TEXT | --prompt-file F)
                   [--agent NAME] [--expect data/runs/<date>/<file>] [--timeout SECONDS]
                   [--spend-cmd CMD --spend-limit USD [--spend-base USD] [--poll SECONDS]]
                   [--cmd TEMPLATE] [--logs DIR]

The command (default: OpenCode, `opencode run --standalone --auto --format json --title {title}
--agent {agent} -m {model} {prompt}`) runs in the sandbox in its own process group; with no
--agent the `--agent {agent}` pair is dropped (the builder runs as the main session). Its stdout
goes to <logs>/<step>.jsonl, stderr to <step>.err. The watchdog kills the group after --timeout
seconds. The spend stop runs --spend-cmd (the investor's own command printing the dollars spent so
far, e.g. a call to the provider's usage endpoint) every --poll seconds and kills the group once
spend passes --spend-base (default: the value at start) plus --spend-limit. One row per step goes
to <logs>/steps.tsv: step, agent, model, rc, seconds, file written yes/no, stopped_by.
Exit code: 0 the step ended, 3 spend stop (stop the bench), 4 timeout.
"""
import argparse
import json
import os
import re
import shlex
import signal
import subprocess
import sys
import time
from pathlib import Path

DEFAULT_CMD = "opencode run --standalone --auto --format json --title {title} --agent {agent} -m {model} {prompt}"


def build_cmd(template, **kw):
    """Splits the template and fills each token; an empty {agent} drops itself and the flag before it."""
    toks = shlex.split(template)
    out = []
    for t in toks:
        if t == "{agent}" and not kw.get("agent"):
            if out and out[-1].startswith("-"):
                out.pop()
            continue
        out.append(t.format(**kw))
    return out


def read_spend(cmd):
    """The first number the spend command prints, or None."""
    try:
        r = subprocess.run(cmd, shell=True, capture_output=True, text=True, timeout=60)
    except (OSError, subprocess.TimeoutExpired):
        return None
    m = re.search(r"-?\d+(?:\.\d+)?", r.stdout)
    return float(m.group(0)) if r.returncode == 0 and m else None


def kill_group(p):
    for sig in (signal.SIGTERM, signal.SIGKILL):
        try:
            os.killpg(p.pid, sig)
        except ProcessLookupError:
            return
        try:
            p.wait(timeout=10)
            return
        except subprocess.TimeoutExpired:
            continue


def run(sandbox, step, model, prompt, agent="", expect=None, timeout=3600, spend_cmd=None, spend_limit=None,
        spend_base=None, poll=60, template=DEFAULT_CMD, logs=None, title=None):
    sandbox = Path(sandbox).resolve()
    logs = Path(logs) if logs else sandbox / "bench_logs"
    logs.mkdir(parents=True, exist_ok=True)
    if spend_limit is not None:
        if not spend_cmd:
            raise SystemExit("run_step: --spend-limit needs --spend-cmd")
        if spend_base is None:
            spend_base = read_spend(spend_cmd)
            if spend_base is None:
                raise SystemExit("run_step: the spend command printed no number; not starting without a spend stop")
    cmd = build_cmd(template, title=title or f"bench {step} {agent or 'main'}", agent=agent, model=model, prompt=prompt)
    env = dict(os.environ, PB_BENCH_STEP=str(step))
    start = time.time()
    stopped, spent = "-", None
    with open(logs / f"{step}.jsonl", "w") as out, open(logs / f"{step}.err", "w") as err:
        p = subprocess.Popen(cmd, cwd=sandbox, stdout=out, stderr=err, env=env, start_new_session=True)
        next_poll = start + poll
        while p.poll() is None:
            time.sleep(min(1.0, max(0.05, poll / 10)))
            now = time.time()
            if now - start > timeout:
                stopped = "timeout"
                kill_group(p)
                break
            if spend_limit is not None and now >= next_poll:
                next_poll = now + poll
                spent = read_spend(spend_cmd)
                if spent is None:
                    err.write("run_step: spend not read this time\n")
                elif spent - spend_base > spend_limit:
                    stopped = "spend"
                    kill_group(p)
                    break
        rc = p.wait()
    secs = round(time.time() - start)
    written = "-"
    if expect:
        f = sandbox / expect
        written = "yes" if f.is_file() and f.stat().st_mtime >= start - 1 and f.stat().st_size > 0 else "no"
    with open(logs / "steps.tsv", "a") as f:
        f.write("\t".join(map(str, [step, agent or "main", model, rc, secs, written, stopped])) + "\n")
    return {"step": step, "agent": agent or "main", "model": model, "rc": rc, "seconds": secs, "file_written": written,
            "stopped_by": stopped, "spend_base": spend_base, "spend_last": spent, "log": str(logs / f"{step}.jsonl")}


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0], formatter_class=argparse.RawDescriptionHelpFormatter,
                                 epilog=__doc__.split("\n\n", 2)[2])
    ap.add_argument("--sandbox", required=True)
    ap.add_argument("--step", required=True, help="a step id for the logs, e.g. 1-moat or moat-r2")
    ap.add_argument("--model", required=True)
    ap.add_argument("--agent", default="", help="the subagent (none: the main session, the builder)")
    g = ap.add_mutually_exclusive_group(required=True)
    g.add_argument("--prompt")
    g.add_argument("--prompt-file")
    ap.add_argument("--expect", help="the file the step must write, relative to the sandbox")
    ap.add_argument("--timeout", type=int, default=3600, help="seconds before the watchdog stops the step (default 3600)")
    ap.add_argument("--spend-cmd", help="a command printing the dollars spent so far")
    ap.add_argument("--spend-limit", type=float, help="dollars above --spend-base at which the step is stopped")
    ap.add_argument("--spend-base", type=float, help="spend at the bench's start (default: read now)")
    ap.add_argument("--poll", type=int, default=60, help="seconds between spend reads (default 60)")
    ap.add_argument("--cmd", default=DEFAULT_CMD, help="the command template ({title} {agent} {model} {prompt})")
    ap.add_argument("--logs", help="log folder (default: <sandbox>/bench_logs)")
    a = ap.parse_args(argv)
    prompt = a.prompt if a.prompt is not None else Path(a.prompt_file).read_text()
    r = run(a.sandbox, a.step, a.model, prompt, a.agent, a.expect, a.timeout, a.spend_cmd, a.spend_limit, a.spend_base,
            a.poll, a.cmd, a.logs)
    print(json.dumps(r))
    return {"spend": 3, "timeout": 4}.get(r["stopped_by"], 0)


if __name__ == "__main__":
    sys.exit(main())
