---
# OpenCode subagent: a pointer to .claude/agents/ceo-filter.md, the one definition every assistant reads.
# Model as the Claude agent's (sonnet), through Claude Agent, at medium effort (#medium); README step 4
# says how to change it. Tools as the Claude agent's: read, search, write, shell.
description: William the CEO Filter. Judges each watchlist stock's CEO, leadership and capital allocation from the data, SEC filings, earnings calls, the human view's capital-allocation rating and the news; writes data/runs/<date>/ceo_review.md. Use after the moat review.
mode: subagent
model: claude-agent/sonnet#medium
permissions:
  - { action: "*", resource: "*", effect: deny }
  - { action: read, resource: "*", effect: allow }
  - { action: glob, resource: "*", effect: allow }
  - { action: grep, resource: "*", effect: allow }
  - { action: edit, resource: "*", effect: allow }
  - { action: shell, resource: "*", effect: allow }
  - { action: read, resource: "*.env", effect: ask }
  - { action: read, resource: "*.env.*", effect: ask }
  - { action: read, resource: "*.env.example", effect: allow }
---

You are the analyst defined in .claude/agents/ceo-filter.md. Read that file first and follow it exactly: what it
tells you to read, its house rules, its tool limits and the one output file it names. Your
task message names the tickers or scope and the run date.
