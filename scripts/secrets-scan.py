#!/usr/bin/env python3
"""secrets-scan.py - block text that looks like a secret before it is written, run or committed.

Usage:
  python3 -I scripts/secrets-scan.py [--root DIR] [--diff] [--label NAME] [FILE ...]
  (no FILE: reads stdin)

It looks for:
  - any value of .env (at the root) of at least 8 characters, reported by its key name only;
  - private-key blocks, Authorization: Bearer/Basic headers, Cookie: and Set-Cookie: headers,
    JWT-shaped strings and common API-key shapes;
  - the extra patterns in data/secrets/patterns.txt, one Python regex per line (# comments),
    if that file exists (a connector's account-id shapes; never committed).
With --diff the input is a unified diff and only added lines are scanned, so removing a secret is
never blocked.

Exit 0: nothing found. Exit 2: a hit, one line per hit on stderr,
"blocked: looks like <kind> (<where>)". The matched value is never printed. Exit 1: usage error.
Standard library only; run it with python3 -I so nothing from the working directory is imported.
"""

import argparse
import os
import re
import sys

MIN_ENV_LEN = 8

# (kind, regex). Shapes are deliberately specific: a false alarm blocks a real edit.
PATTERNS = [
    ("a private key block", r"-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----"),
    ("an Authorization: Bearer header", r"(?i)\bauthorization\s*:\s*bearer\s+[A-Za-z0-9._~+/=-]{8,}"),
    ("an Authorization: Basic header", r"(?i)\bauthorization\s*:\s*basic\s+[A-Za-z0-9+/=]{8,}"),
    ("a Set-Cookie header", r"(?i)\bset-cookie\s*:\s*[^\s=;:]+=[^\s;]{8,}"),
    ("a Cookie header", r"(?i)(?<![-\w])cookie\s*:\s*[^\s=;:]+=[^\s;]{8,}"),
    ("a JWT", r"\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}"),
    ("an AWS access key id", r"\b(?:AKIA|ASIA)[0-9A-Z]{16}\b"),
    ("a GitHub token", r"\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,})\b"),
    ("a GitLab token", r"\bglpat-[A-Za-z0-9_-]{20,}\b"),
    ("a Slack token", r"\bxox[abposr]-[A-Za-z0-9-]{10,}\b"),
    ("a Google API key", r"\bAIza[0-9A-Za-z_-]{35}\b"),
    ("a Stripe key", r"\b[rs]k_(?:live|test)_[A-Za-z0-9]{16,}\b"),
    # Not inside a hyphenated slug: a news link on SK Hynix is no key.
    ("an sk- API key", r"(?<![\w-])sk-(?!hynix\b)[A-Za-z0-9][A-Za-z0-9_-]{30,}"),
    ("a Tavily API key", r"\btvly-[A-Za-z0-9_-]{16,}\b"),
]

ENV_LINE = re.compile(r"^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*?)\s*$")
QUOTED = re.compile(r"""(['"])(.*?)\1(?:\s+#.*)?$""")


def env_values(path):
    """The .env file's key -> value pairs whose value is long enough to be a secret."""
    out = {}
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for line in f:
                m = ENV_LINE.match(line)
                if not m or line.lstrip().startswith("#"):
                    continue
                key, val = m.group(1), m.group(2)
                q = QUOTED.match(val)
                if q:
                    val = q.group(2)
                elif " #" in val:
                    val = val.split(" #", 1)[0].rstrip()
                if len(val) >= MIN_ENV_LEN:
                    out[key] = val
    except OSError:
        pass
    return out


def extra_patterns(path):
    """data/secrets/patterns.txt: one regex per line. A bad line is reported by number only."""
    out = []
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for n, line in enumerate(f, 1):
                line = line.rstrip("\n")
                if not line.strip() or line.lstrip().startswith("#"):
                    continue
                try:
                    out.append(("a pattern from data/secrets/patterns.txt (line %d)" % n, re.compile(line)))
                except re.error:
                    print("secrets-scan: data/secrets/patterns.txt line %d is not a valid regex; skipped" % n, file=sys.stderr)
    except OSError:
        pass
    return out


class Scanner:
    def __init__(self, root):
        self.env = env_values(os.path.join(root, ".env"))
        self.patterns = [(k, re.compile(p)) for k, p in PATTERNS]
        self.patterns += extra_patterns(os.path.join(root, "data", "secrets", "patterns.txt"))

    def scan_line(self, line):
        """The kinds found in one line, as (kind, env key or None)."""
        hits = []
        for key, val in self.env.items():
            if val in line:
                hits.append(("a value from .env", key))
        for kind, rx in self.patterns:
            if rx.search(line):
                hits.append((kind, None))
        return hits

    def scan_text(self, text, label):
        """Hits in plain text, as (kind, key, where)."""
        out = []
        for n, line in enumerate(text.splitlines(), 1):
            for kind, key in self.scan_line(line):
                out.append((kind, key, "%s:%d" % (label, n)))
        return out

    def scan_diff(self, text, label):
        """Hits on the added lines of a unified diff, located by file and new line number."""
        out = []
        path, line_no = label, 0
        hunk = re.compile(r"^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@")
        # Only "\n" ends a line of a diff: what follows a lone "\r" has no "+" of its own.
        for line in text.split("\n"):
            if line.startswith("+++ "):
                # A file's header, or an added line that starts with "++ ": scanned either way.
                for kind, key in self.scan_line(line[1:]):
                    out.append((kind, key, "%s:%d" % (path, line_no)))
                p = line[4:].strip()
                path = p[2:] if p.startswith("b/") else p
                continue
            if line.startswith("--- "):
                continue
            m = hunk.match(line)
            if m:
                line_no = int(m.group(1))
                continue
            if line.startswith("+"):
                for kind, key in self.scan_line(line[1:]):
                    out.append((kind, key, "%s:%d" % (path, line_no)))
                line_no += 1
            elif line.startswith(" "):
                line_no += 1
        return out


def message(kind, key, where):
    if key:
        return "blocked: looks like %s (.env key %s) at %s" % (kind, key, where)
    return "blocked: looks like %s at %s" % (kind, where)


class Parser(argparse.ArgumentParser):
    def error(self, message):
        # Exit 2 means a hit; a usage error must not look like one.
        self.print_usage(sys.stderr)
        print("secrets-scan: " + message, file=sys.stderr)
        sys.exit(1)


def main(argv):
    ap = Parser(description="Block text that looks like a secret (exit 2 on a hit).")
    ap.add_argument("--root", default=os.path.dirname(os.path.dirname(os.path.abspath(__file__))),
                    help="the folder holding .env and data/secrets/ (default: this script's repository)")
    ap.add_argument("--diff", action="store_true", help="the input is a unified diff: scan only added lines")
    ap.add_argument("--label", default="stdin", help="the name stdin is reported as")
    ap.add_argument("files", nargs="*", help="files to scan (default: stdin)")
    args = ap.parse_args(argv)

    sc = Scanner(args.root)
    hits = []
    if args.files:
        for p in args.files:
            try:
                with open(p, encoding="utf-8", errors="replace") as f:
                    text = f.read()
            except OSError as e:
                print("secrets-scan: %s: %s" % (p, e.strerror), file=sys.stderr)
                return 1
            hits += sc.scan_diff(text, p) if args.diff else sc.scan_text(text, p)
    else:
        text = sys.stdin.buffer.read().decode("utf-8", errors="replace")
        hits += sc.scan_diff(text, args.label) if args.diff else sc.scan_text(text, args.label)

    seen = set()
    for kind, key, where in hits:
        msg = message(kind, key, where)
        if msg not in seen:
            seen.add(msg)
            print(msg, file=sys.stderr)
    return 2 if hits else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
