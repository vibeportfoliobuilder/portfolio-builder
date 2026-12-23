---
name: backtest-check
description: "Checks a one-off backtest (did a signal or rule work on history?) for look-ahead, survivorship, costs, overfitting, weak statistics and reproducibility, and returns PASS / FIX / REJECT with the findings ranked and the next test most likely to disprove it. Use when the investor asks whether a signal or rule worked in the past, or before a tested signal is added to an agent's prompt."
---

# backtest-check

A backtest is evidence only when it could have failed. Before a signal or a rule goes into a prompt
(a macro signal for news-macro-analyst, say) or into the strategy, this skill reads the test and its
data and judges whether the result would survive an honest rerun. It judges the test, never the
market: it makes no forecast, no verdict on a name and no strategy number of its own.

House rules hold: every figure you write cites its file or command; a figure you cannot trace is
`DATA UNAVAILABLE`. Costs and taxes come from `./pb packs`, never from memory.

## 0. What to read
Ask for, or find, in `data/research/<date>_<name>/`:
- the claim, in one sentence: "rule X beat Y by Z a year over P";
- the script (or the exact steps) and the command that reruns it;
- the data: each series' source, the date it was downloaded and, for a revised series, which vintage;
- the decision dates (when the rule would have acted) and the period tested;
- every variant tried, kept or dropped.

Missing any of these is a finding in itself (step 6), not a reason to guess.

## 1. Look-ahead
Could the rule have known, on each decision date, what the test lets it use?
- Data published after the decision date: a monthly series dated by its period, not by its release.
- Revised macro series: use the first-release (real-time) vintage where the series has one; a final
  revised value was not known then.
- Fundamentals used before their filing date: a fiscal year is known at its 10-K's (or annual
  report's) filing date, not at its period end.
- Centred or full-sample windows: a moving average centred on the date, a z-score or threshold
  fitted on the whole sample, a normalisation over the full period.

## 2. Survivorship
- Today's index, screen or watchlist applied to the past (the names that survived to be on it).
- Delisted, merged or bankrupt names missing from the history.

## 3. Costs
- The broker pack's fees per market and its FX cost (`./pb packs --brief`: `fees`).
- The country pack's withholding on dividends and any transaction tax (`withholding`,
  `transaction_tax`).
- Turnover: how often the rule trades, so the costs above are charged on every trade it makes.

## 4. Overfitting
- How many variants were tried (thresholds, windows, series, start dates)? Each one is a draw.
- Is there an untouched hold-out period that played no part in choosing the variant?
- Does the result survive each parameter moved by ±20%? A result that lives at one setting only is
  a fit, not a signal.

## 5. Statistics
- Count independent episodes, not months: overlapping 12-month windows inflate n (60 monthly
  observations of a 12-month return are about 5 independent ones).
- Does one episode or one period drive it? Rerun without the best episode, and by sub-period.
- Is the result above zero after the costs of step 3?

## 6. Reproducible
- The script, its data source and download date are saved in `data/research/<date>_<name>/`.
- One command reruns it and gives the same figures.

## Output
Write `data/research/<date>_<name>/backtest_check.md` and show it to the investor:

```
## Backtest check: <name> (<date>)
Claim: <one sentence, as tested>
Result: PASS | FIX | REJECT
Findings (ranked by how much each could change the result):
1. <check>: <what was found, citing the file, line or command> → <what it could do to the result>
2. …
Next test (the one most likely to disprove it): <one test, with what result would sink the claim>
Rerun: <the one command>
```
- **PASS**: no finding that could reverse the sign of the result after costs; reproducible.
- **FIX**: a finding that could change the result but can be repaired (use the first-release
  vintage, add costs, add a hold-out); say exactly what to change, then check again.
- **REJECT**: look-ahead or survivorship that cannot be repaired with the data at hand, no effect
  after costs, or the effect lives in one episode.

## Memory
When the investor agrees with the result, save it as a project fact in `data/memory/` in the
memory format (AGENTS.md, Start of every session, step 5): one file with frontmatter (`name`,
`description`, `metadata.type: project`) holding the claim, the result, the date, the folder in
`data/research/` and the rerun command, plus one line in `data/memory/MEMORY.md`. A REJECT is worth
saving too: it stops the same idea being tested again from scratch.
