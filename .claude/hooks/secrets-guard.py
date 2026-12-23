#!/usr/bin/env python3
"""secrets-guard.py - Claude Code PreToolUse hook (Write|Edit|MultiEdit|Bash, .claude/settings.json).

It sends the text a tool call would write or run to scripts/secrets-scan.py: the content of a
Write, the new text of an Edit or MultiEdit, a Bash command's text, and for a `git commit` the
diff it would commit. A hit denies the call with the scanner's reason (never the value).

It fails open on its own errors (a missing scanner, a crash, a timeout): a broken guard must not
stop a session. It fails closed on a hit. Writing to .env or under data/secrets/ is allowed: that
is where secrets belong.
"""

import json
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
SCANNER = os.path.join(ROOT, "scripts", "secrets-scan.py")
TIMEOUT = 20

GIT_COMMIT = re.compile(r"\bgit\b(?:\s+-[^\s]+(?:\s+[^\s-][^\s]*)?)*\s+commit\b")
GIT_ADD = re.compile(r"\bgit\b(?:\s+-[^\s]+(?:\s+[^\s-][^\s]*)?)*\s+add\b")
COMMIT_ALL = re.compile(r"\bcommit\b[^;&|]*\s(?:-[A-Za-z]*a[A-Za-z]*|--all)\b")


def secret_home(path, root):
    """A path where a secret is meant to live: .env, .env.*, or under data/secrets/."""
    if not path:
        return False
    p = os.path.normpath(os.path.join(root, path))
    rel = os.path.relpath(p, root).replace(os.sep, "/")
    base = os.path.basename(p)
    if base == ".env" or (base.startswith(".env.") and base != ".env.example"):
        return True
    return rel == "data/secrets" or rel.startswith("data/secrets/")


def git(args, cwd):
    r = subprocess.run(["git"] + args, cwd=cwd, capture_output=True, timeout=TIMEOUT)
    if r.returncode != 0:
        raise RuntimeError("git %s failed" % args[0])
    return r.stdout.decode("utf-8", errors="replace")


def commit_diff(cmd, cwd):
    """The diff a git commit in cmd would record: the staged diff, plus the working tree's when the
    command also stages (git add, commit -a), plus new files a git add would pick up."""
    parts = [git(["diff", "--cached", "--no-color", "--no-ext-diff", "-U0"], cwd)]
    adds = bool(GIT_ADD.search(cmd))
    if adds or COMMIT_ALL.search(cmd):
        parts.append(git(["diff", "--no-color", "--no-ext-diff", "-U0"], cwd))
    if adds:
        top = git(["rev-parse", "--show-toplevel"], cwd).strip()
        for rel in git(["ls-files", "--others", "--exclude-standard"], top).splitlines():
            p = os.path.join(top, rel)
            try:
                if os.path.islink(p) or os.path.getsize(p) > 2_000_000:
                    continue
                with open(p, encoding="utf-8", errors="replace") as f:
                    body = f.read()
            except OSError:
                continue
            parts.append("+++ b/%s\n@@ -0,0 +1 @@\n" % rel + "".join("+" + ln + "\n" for ln in body.splitlines()))
    return "\n".join(parts)


def scan(text, label, diff=False):
    """The scanner's block lines, or [] when clean. Raises on the scanner's own failure."""
    if not os.path.isfile(SCANNER):
        raise RuntimeError("no scripts/secrets-scan.py")
    args = [sys.executable, "-I", SCANNER, "--root", ROOT, "--label", label]
    if diff:
        args.append("--diff")
    r = subprocess.run(args, input=text.encode("utf-8"), capture_output=True, timeout=TIMEOUT)
    if r.returncode == 0:
        return []
    lines = [ln for ln in r.stderr.decode("utf-8", errors="replace").splitlines() if ln.startswith("blocked:")]
    if r.returncode == 2 and lines:
        return lines
    # Python's own exit 2 (a script it cannot open) carries no "blocked:" line: the scanner failed.
    raise RuntimeError("scanner exited %d" % r.returncode)


def check(event):
    """The deny reason for one PreToolUse event, or None."""
    tool = event.get("tool_name", "")
    inp = event.get("tool_input") or {}
    cwd = event.get("cwd") or ROOT
    found = []
    if tool in ("Write", "Edit", "MultiEdit"):
        path = inp.get("file_path", "")
        if secret_home(path, cwd):
            return None
        label = os.path.basename(path) or tool
        texts = [inp.get("content"), inp.get("new_string")]
        texts += [e.get("new_string") for e in inp.get("edits") or [] if isinstance(e, dict)]
        for t in texts:
            if isinstance(t, str) and t:
                found += scan(t, label)
    elif tool == "Bash":
        cmd = inp.get("command", "")
        if not isinstance(cmd, str) or not cmd:
            return None
        found += scan(cmd, "the command")
        if GIT_COMMIT.search(cmd):
            found += scan(commit_diff(cmd, cwd), "the commit", diff=True)
    if not found:
        return None
    return "; ".join(dict.fromkeys(found)) + ". Remove it, or keep it in .env or data/secrets/ and refer to it by name."


def main():
    try:
        event = json.loads(sys.stdin.buffer.read().decode("utf-8", errors="replace") or "{}")
        reason = check(event)
    except Exception as e:  # fail open: a broken guard never blocks the session
        print("secrets-guard: skipped (%s: %s)" % (type(e).__name__, e), file=sys.stderr)
        return 0
    if reason:
        print(json.dumps({"hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": "deny",
            "permissionDecisionReason": reason,
        }}))
    return 0


if __name__ == "__main__":
    sys.exit(main())
