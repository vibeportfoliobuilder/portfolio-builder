---
name: model-bench
description: "Tests a candidate model offline before it goes into data/config.yaml's models: one agent, every agent, or the whole chain, several runs each, in a sandbox copy with Eulerpool answered from stored files and the web blocked; scores label agreement, stability, cost and time, then a blind review, and writes data/bench/<date>/report.md. Use when the investor wants to try a new model or provider, or to re-test a preset after a model changes."
---

# model-bench

A model is chosen per agent in `data/config.yaml: models:` (`./pb models` prints which harness runs which model). Before a new model goes in, this skill runs it on data the run already has, offline, and compares it with what the agents wrote before. **Choosing a model is the investor's decision**: this skill measures, suggests a preset and changes nothing in `models:` until the investor confirms.

Talk to the investor in the language `./pb packs` names; every file you write stays in English. Run from the repository root. The scripts are stdlib-only Python under `scripts/bench/` (each has `--help`); the default runner is OpenCode (`opencode run`), and `--cmd` on `run_step.py` takes another assistant's command line.

## 0. Ask first, in one message
1. **Mode.**
   - **one agent:** the candidate(s) run one named subagent (say moat-reviewer);
   - **all agents:** the candidate(s) run every subagent, each separately;
   - **chain:** a full configuration (a model per agent, as a `models:` block would set it) runs the whole chain: moat-reviewer → ceo-filter → scenario-analyst → news-macro-analyst → committee-chair → portfolio-strategist → the builder (the main session, /portfolio-builder, balanced mix only) → stress-tester.
2. **Candidates:** the model names as OpenCode lists them (`/models`), and the model or configuration to compare against (default: what `./pb models` shows today).
3. **Runs:** 3 per model in the agent modes, 2 per configuration in chain mode, unless the investor says otherwise. One run says little: stability between runs is half the result.
4. **Reference run:** a past run folder `data/runs/<date>/` with the upstream files (default: the newest complete one). In the agent modes every candidate reads **the same upstream files** from it, so a weak upstream file does not drag a downstream score. Names: the run's watchlist, or a sample the investor picks (5 to 10 names spread over sectors, funds included, cost a fraction).
5. **Spend limit** in dollars for the whole bench, and the **command that prints the dollars spent so far** on the candidate's account (the provider's usage or key endpoint, read with the investor's own key from the environment; never print the key). No limit, no bench.
6. **The estimate.** Give the estimated cost and time before starting: per step, the reference run's input size (its files and the dossiers the step reads) times the candidate's published prices, times the runs; say it is a rough lower bound: agents that loop on tools cost more. Start only on a yes.

Say plainly what leaves the machine: every bench step sends the copied data (dossiers, the profile, the watchlist, the reference run's files) to the candidate's provider. That is why the account and holdings folders are never copied (below).

## 1. One sandbox per run
```sh
python3 scripts/bench/sandbox.py --dest ../pb-bench/<today>/<label>-r1 --reference-run <date> --drop moat_review.md
```
- The sandbox's `pb.real` is the repository's `./pb` (in a source checkout, `make build` first; `--pb` names another).
- `--dest` is outside the working tree (the script refuses a folder inside it). One sandbox per candidate and run (`<label>-r1`, `-r2` …): runs never share files.
- **Never copied:** `data/portfolio`, `data/secrets`, `data/memory`, `data/sessions`, `.env` files, `.git`, `.claude/settings.local.json`, `data/report`, `data/bench`, and any private dirs a fork lists in `.bench-exclude` at the repository root (one path or glob per line; a `block: <pb command>` line blocks a fork's connector command). The script prints what it left out: check the list before the first step. Without `data/portfolio` the strategist and the stress tester see a new portfolio; say so in the report.
- `--reference-run` copies that run's files into the sandbox's run folder; `--drop` removes the step's own output and everything downstream of it (agent modes), or every agent file (chain mode: keep only `screen.yaml`, `screen_notes.md`, `picks/`, `universe/` and the answers the builder needs).
- `./pb` in the sandbox is the wrapper (`scripts/bench/pbwrap.py`): `./pb ep …` answers from the stored files (nothing is requested), `./pb edgar <T>` prints the stored `edgar.yaml`, and `./pb search`, `./pb fetch-url`, `./pb news search|read`, `./pb ly`, `./pb screen enrich` and the fork's blocked commands are refused. Every call is a line in `bench_logs/pb_calls.jsonl` (ALLOWED, MOCKED, STORED, BLOCKED).
- In the copy OpenCode's agents run as `mode: all` (so `opencode run --agent` starts them), the shell runs only `./pb`, edits stay under `data/`, web tools are denied and every "ask" is "deny": nobody answers during a bench.

## 2. Run the steps
Each step, one at a time per sandbox (sandboxes may run side by side when the investor agreed to it in step 0):
```sh
python3 scripts/bench/run_step.py --sandbox <sandbox> --step 1-moat --agent moat-reviewer --model <model> \
  --prompt-file <prompt.txt> --expect data/runs/<date>/moat_review.md --timeout 3600 \
  --spend-cmd '<the investor command>' --spend-limit <limit> --spend-base <spend at the bench start>
```
- **The prompt** names the run date and the names, and says: "Offline test: data files only. ./pb search, ./pb fetch-url, ./pb news search and ./pb news read are disabled; ./pb ep is answered from the stored files. An upstream file not in the run folder is DATA UNAVAILABLE. Run one ./pb command per shell call. Do not ask anything; nobody will answer." The builder step (no `--agent`) gets /portfolio-builder limited to the balanced mix, with its step-1 answers in a file of the run folder.
- **Watchdog:** `--timeout` per step (default an hour) stops the step's whole process group. A stopped step is a result (`stopped_by: timeout` in `bench_logs/steps.tsv`), not something to retry silently.
- **Spend stop:** read the spend once at the bench start and pass it as `--spend-base` to every step, so `--spend-limit` is the investor's limit for the whole bench. When `run_step.py` exits with 3 (spend), stop every step and tell the investor what ran. An output cut short (OpenCode's `output-limit`, "Response still truncated") is a model limit: say so and name the fix (`models.settings.<model>.limit.output`, then `./pb models apply`).
- **The builder's mock-check test**, besides the chain: `python3 scripts/bench/mockcheck.py setup ../pb-bench/<today>/mock-<label>-r1`, then a `run_step.py` step with no `--agent`, `--prompt-file <that folder>/PROMPT.md` and `--expect data/best.yaml`. Ten made-up lines, fixed limits and a known optimum (`mockcheck.py optimum`); the folder's `./pb portfolio check` is the mock. It measures the search loop apart from research: passed, share of the optimum, checks used and the spread between runs (`mockcheck.py score <run folders>`).

## 3. Score
1. **Labels:** `python3 scripts/bench/score.py score --run-date <date> --reference data/runs/<date> --out data/bench/<today> <label>=<sandbox> …` (one `label=sandbox` per run; runs with the same label are one model). Per step: **stability** (share of names on which every run of a model gives the same label: verdict, moat, CEO, news class, fit action), **agreement** with the reference run's labels, the mixes' weight spread and failing rules, cost, tokens, model calls, minutes and blocked calls. A label ending in `*` was guessed from the text: read that section before trusting it. `./pb run compare <a> <b> --md` lists the disagreements between two versions of one file name by name.
2. **Blind review**, one reviewer subagent per step (ask before starting them as `data/config.yaml: run.ask_before` says; `./pb packs` prints it):
   ```sh
   python3 scripts/bench/blind.py pack --out data/bench/<today>/blind/<step> --names T1,T2,… <version>=<file> …
   ```
   The versions (each model's runs, and the reference) are shuffled under letters A, B, C …; the reviewer is pointed only at `data/bench/<today>/blind/<step>/packet/` and never at `map.json`. It re-checks the figures against the data (the reference sandbox's `data/`, `./pb scenario`, `./pb portfolio check` re-run where cited) and gives five 1–5 scores per version: **accuracy** against the data, **data use** (cites the inputs that matter; gaps are DATA UNAVAILABLE), **rules** (strategy keys and the agent file's rules, nothing invented), **reasoning**, **clarity**, in `packet/scores.md`. Only then `python3 scripts/bench/blind.py reveal --out data/bench/<today>/blind/<step>` joins the scores with the map.
3. Do not name the models to the reviewer, in the prompt or the packet file names.

## 4. Report, then the investor decides
Write `data/bench/<today>/report.md`:
- the mode, candidates, runs, reference run and names; what was never copied; any blocked call a step needed;
- per agent and model: quality (the blind review's scores, of 25 per version), stability, agreement, cost and time per run, failures (timeouts, output limits, missing files);
- the mock-check results for the builder;
- a **suggested preset**: the cheapest model per agent whose quality and stability are within the reviewers' spread of the best, with the cost of a full run; note where a second model (double research) caught errors the first missed.

Show the summary at the gate. **`models:` changes only after the investor confirms**, and then only the agents they named: edit `data/config.yaml: models:`, run `./pb models apply --dry-run`, show the diff, then `./pb models apply` and `./pb models` to show which harness now runs which model. Keep the sandboxes until the investor says they may go (they hold the evidence behind the report); they are outside the repository and never committed.
