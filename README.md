# Vibe Portfolio Builder

Build a long-term dividend portfolio with an AI assistant. A team of AI analysts screens the market,
researches the companies you pick, and suggests three portfolio mixes with a stress test. You make
every decision on one page in your browser.

You do not need to be a programmer. You need a computer, an AI coding assistant and two free keys.

> **Not investment advice.** This is research software. Every verdict, mix and figure it shows is
> input for your own decision. Check every tax figure with a tax adviser.

> **What has been tested:** macOS with Claude Code, and macOS with **Codex** (the data tool, the
> skills and an analyst as a subagent; a whole run on Codex is not tested yet). Windows, Linux,
> **Grok Build** and **OpenCode** should work (the files follow their formats) but are
> **untested**. Tell us what you find.

## What you get

A run has three moments where you decide:
1. **Screen.** About 100 stocks and 30 funds. You tick 25 to 35 stocks and the funds you like.
2. **Watchlist.** Six AI analysts (moat, CEO, scenarios, news, committee, fit) judge every name you
   picked. You choose 10 to 15 names the portfolio may use.
3. **Portfolio.** Three mixes (balanced, income, growth) with a stress test. You choose one and edit it.

These sizes are the defaults; your strategy can set others (`screen_stocks`, `watchlist_stocks`,
`final_names` and the like). The Screen and Watchlist pages can also show each name's yield on cost
after 5 and 10 years.

Three rules hold everywhere: figures come from code, never from the AI's memory (a missing figure is
written as `DATA UNAVAILABLE`); a company's moat and fair value come from human analysts, never from
the AI; and every suggestion is judged against *your* profile and strategy, which you set at the start.

## Set up, step by step (about 20 minutes)

**1. Install an AI coding assistant.** Claude Code is the most tested:
https://claude.com/claude-code. Codex works too (see step 4). Grok Build and OpenCode
(https://opencode.ai) are untested.

**2. Download Vibe Portfolio Builder.** Open the project's **Releases** page on GitHub and download
the zip for your computer:
- Mac with Apple chip (M1 or newer): `…-darwin-arm64.zip`
- Mac with Intel chip: `…-darwin-amd64.zip`
- Windows: `…-windows-amd64.zip`
- Linux: `…-linux-amd64.zip`

Unzip it somewhere you will find again, for example `Documents/VibePortfolio`.

*Mac only:* macOS blocks programs downloaded from the internet that are not from the App Store. Open
the **Terminal** app and run this once (change the path if you unzipped elsewhere):
```sh
xattr -dr com.apple.quarantine ~/Documents/VibePortfolio
```

**3. Get two free keys.**
- **Eulerpool** (financial data): sign up at eulerpool.com and copy your API key. The free plan has a
  monthly request quota (10,000 in January 2027; a new portfolio of 40 names takes about 1,000). The
  assistant checks it before fetching, splits a big first run across the monthly reset when it has
  to, and never loses data you already have when the quota runs out.
- **Tavily** (web search): sign up at tavily.com and copy your API key.
- **Your contact for the SEC** (optional, not a key): the SEC, which publishes the filings of
  US-listed companies (foreign ones included), asks every program that downloads them for a
  contact. Put your name and email after
  `SEC_USER_AGENT=`, for example `SEC_USER_AGENT=Jane Doe jane@example.com`. Left empty, the tool
  sends a placeholder address.

In the folder, make a copy of the file `.env.example` named `.env` (files starting with a dot are
hidden: on a Mac press Cmd+Shift+. in Finder to see them), open it in a text editor and paste
each key after its `=`. Never paste a key into a chat with the AI.

**A guard against leaked keys.** The folder carries a check that stops the assistant from writing,
running or committing anything that looks like a key, a token, a cookie or one of your `.env`
values (it names the kind and the `.env` key, never the value). It needs Python 3 (`python3`; on a
Mac it comes with the developer tools, which macOS offers to install the first time you type
`python3`). Claude Code and OpenCode use it on their own. With Codex or any other assistant, and if
you keep the folder in git, turn on the same check for commits once:
```sh
git config core.hooksPath scripts/git-hooks
```
Without Python the check is skipped, and nothing else stops working.

**Optional: reading earnings-call slides.** When a broker connector saves a company's slide deck,
the tool reads its text with `pdftotext` (from poppler). For a deck made only of images it also needs
`pdftoppm` (poppler) and `tesseract`, which read the pages by OCR; on a Mac, `brew install poppler
tesseract`. Without them the analyst reads the slides itself or notes the gap.

**4. Start the assistant in the folder.** In Terminal (Mac/Linux) or PowerShell (Windows):
```sh
cd ~/Documents/VibePortfolio
claude
```
With Codex, start it with `codex --enable multi_agent_v2` instead, and say yes when it asks whether
you trust the folder: Codex runs the analysts as its own subagents only with both.

With OpenCode, type `opencode` instead. Inside it, `/connect` adds **Claude Agent**, which uses your
Claude plan through Claude Code's login. The folder is set up for it: the conversation runs on
Sonnet, and each analyst on the model it has in Claude Code (Opus at high effort for the scenarios,
the chair, the strategist and the mix builder; Sonnet at medium for the others). With another provider, such as an
Anthropic API key, connect that instead, set the models in `data/config.yaml: models:` and run
`./pb models apply` (see "Choosing the models" below). OpenCode runs the analysts as subagents in the background; the
assistant waits for each one's report. Its `/undo` does not restore files that git ignores, and the
`data` folder is one of them, so the backup below matters more there.

Then type: **"Set me up."** The assistant will:
- ask which **language** you want (it talks to you in it);
- interview you with **the questionnaire**: your situation, goals, risk, how you want to invest.
  Your answers become your **profile** and your **strategy**: the limits every check uses (how
  much in funds, the largest single stock, the yield you aim for, and so on). Nothing is pre-filled:
  a limit you do not set is simply not checked;
- research your **country's** dividend taxes and tax-free account, and save them with sources;
- set up your **broker**: its fees and the costs of changing currency, from its published price
  list. (Importing your holdings from your broker's CSV statement is planned for a later version.)

**5. Run.** Type **"Do a portfolio run."** At each of the three moments the assistant tells you to
open the page `data/report/index.html` (double-click it), make your choices, press the download
button, and tell it where the file went.

Until your own country and broker are set up, the tool uses made-up examples called Exampleland and
Example Broker, and says so. Every tax and fee figure is then an example.

## Choosing the models

Each analyst's model is set in one place, `data/config.yaml`, and `./pb models apply` (or
`make models`; `make models DRY=1` shows the changes first) writes it into the agent files of all
three assistants. `./pb models --md` shows which assistant runs which model:
- **OpenCode** runs any provider's model, by the name its `/models` lists
  (`<provider>/<model>`, `#high` for the effort). It also gets the conversation's model and the
  **title model** (`small_model`): OpenCode sends the first message of every new session to it, so
  leaving it unset sends that message to a default model of OpenCode's own choosing.
- **Claude Code** runs Claude models only: an analyst set to another provider's model keeps its
  Claude model (opus or sonnet) there.
- **Codex** is given OpenAI models only; otherwise it runs the session's model.

```yaml
models:
  default: <provider>/deepseek-v4.1-flash      # every analyst not named below
  agents:
    scenario-analyst: <provider>/minimax-m4
    moat-reviewer: {model: <provider>/deepseek-v4.1-flash, second: <provider>/minimax-m4}
  settings:                                    # optional, per model
    <provider>/deepseek-v4.1-flash:
      limit: {context: 1048576, output: 65536} # the real limits, from the provider's model list
      provider: {data_collection: deny}        # the provider's routing options, passed as written
```
`second:` (moat-reviewer, ceo-filter, scenario-analyst, news-macro-analyst) runs that analyst twice,
independently, on two models; the chair reads both versions and rules on every point where they
disagree (`./pb run compare`). **Pin each model's limits** under `settings:` when you use a provider
other than Claude: OpenCode takes a model's output limit from a public catalogue that it refreshes
on its own, and a wrong figure there cuts every answer short (a run that stops with `output-limit`
needs this fix).

Four presets, a starting point (the cost is a lower bound for a run of about 50 names at late-2026
prices; real runs cost up to about 1.5 times as much). Which one to use is your decision; test a
new model with /model-bench before you switch.

| Preset | Models | Cost per run |
|---|---|---|
| `budget` | DeepSeek V4.1 Flash for every agent, the mix builder included | about $2 |
| `best-reports` | `budget`, plus MiniMax M4 for scenario-analyst and portfolio-strategist | about $13 |
| `double-research` | moat, CEO, scenario and news run on DeepSeek **and** MiniMax (`second:`); a DeepSeek chair reads both; MiniMax strategist; DeepSeek mix builder and stress | about $25 |
| `claude` | Opus for the scenarios, the chair, the strategist and the mix builder, Sonnet for the rest (the files as shipped) | your Claude plan |

## Your data stays yours

Everything about you is in the `data` folder: your profile, strategy, runs and notes. It never
leaves your computer unless you send it somewhere. Keep a backup of that folder.

## For the curious

- `AGENTS.md`: the instructions every assistant reads (Claude Code through `CLAUDE.md`).
- `.agents/skills/`: the step-by-step skills; `.claude/agents/`: the analysts.
- `scripts/bench/`: the scripts /model-bench uses to test a model offline before you switch to it.
- Building from source, the code, and adding a country or broker: `CONTRIBUTING.md`.

## Claude Code's code mode: tested, not recommended today

Claude Code has an experimental "code mode" (`CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=1`): the assistant
writes small scripts to read files instead of reading them one by one. We tested whether it makes a
run use fewer tokens (November 2026, Sonnet, a watchlist of 8 stocks, every task run twice
in each mode, a fresh session each time). Tokens are all tokens, cache reads included; each row
adds both runs together:

| Task | Normal mode | Code mode | Change |
|---|---|---|---|
| Small test (a table + one analyst on 2 names, one run each) | 1.12M | 0.76M | −33% |
| B1: the data-gaps report | 1.20M | 1.19M | −1% |
| B2: one heavy analyst (scenarios) on 8 names | 6.70M | 21.03M | +214% |
| B3: three analysts in a row on 5 names | 15.11M | 11.55M | −24% |
| B4: the portfolio builder's check loop | 3.05M | 3.62M | +19% |
| **B1–B4 total** | **26.06M** | **37.38M** | **+43%** |

What we found:
- **More tokens, not fewer.** Inside an analyst, each script is followed by an extra turn that
  waits for its result, and every turn re-reads the whole conversation. A long analyst (B2) made
  dozens of these turns.
- **Same verdicts, one weaker report.** The analysts' verdicts agreed as often across modes as
  between two runs of the same mode. But code mode's data-gaps report stated two things the files
  do not say.
- **No browser.** Code mode cannot drive Chrome, which a broker or research connector that reads
  your logged-in browser needs.

So leave code mode off. It may be worth a new test when Claude Code changes it. Run each task at
least twice per mode: the same task in the same mode varied by up to 3x in tokens between runs.

## Licence

Apache License 2.0 (see `LICENSE` and `NOTICE`).
