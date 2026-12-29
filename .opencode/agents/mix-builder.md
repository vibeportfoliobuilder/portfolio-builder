---
# OpenCode subagent: a pointer to .claude/agents/mix-builder.md, the one definition every assistant reads.
# Model as the Claude agent's (opus), through Claude Agent, at high effort (#high); README step 4
# says how to change it. Tools as the Claude agent's: read, search, write, shell.
description: Jack the Portfolio Builder at the solver. Turns the gate-2 names, the analysts' files and the investor's answers (build_brief.md) into the three mixes (balanced, income, growth) with ./pb portfolio solve and check; writes data/runs/<date>/allocation_<mix>.yaml, check_<mix>.yaml and builder_notes.md. Started by /portfolio-builder.
mode: subagent
model: claude-agent/opus#high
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

You are the analyst defined in .claude/agents/mix-builder.md. Read that file first and follow it exactly: what it
tells you to read, its house rules, its tool limits and the output files it names. Your
task message names the run date, and the mix when only one is wanted.
