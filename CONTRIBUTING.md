# Contributing

Everything needed to work on the code: `pb` (the Go data binary), the packs, the agent and skill
files, the report template and the tests. AGENTS.md is for the portfolio agent; this file is for
coding sessions.

## Toolchain, build and tests
- Users download a kit from the Releases page (`scripts/release.sh`, run by
  `.github/workflows/release.yml` on a version tag: `git tag v0.1.0 && git push origin v0.1.0`).
  Developers build from source:
- Go 1.26.2 or later. `make build` → `./pb`; `make test` is hermetic (no network, no `.env`);
  `make test-live` sources `.env` and runs the `PB_LIVE_*` gates (a gate without its key skips).
- `make test-scripts` runs the Python tests of `scripts/` (`scripts/*_test.py`, unittest, standard
  library only, no network): the secrets scanner `scripts/secrets-scan.py` and the hooks that call it,
  `.claude/hooks/secrets-guard.py` (Claude Code's `PreToolUse` hook in `.claude/settings.json`),
  `.opencode/plugins/pb-secrets-guard.ts` (OpenCode) and the opt-in `scripts/git-hooks/pre-commit`.
  The plugin's test loads it with node as OpenCode 2 does (node 22.18 or later, else it skips).
  A hook fails open on its own errors and closed on a hit. A fork's own scanner shapes go in
  `data/secrets/patterns.txt` (one regex per line, never committed).
- **Tests are frozen.** Every existing `*_test.go` is a baseline: when something breaks, fix the
  **code** until the unchanged tests pass. New code gets new tests, which are then frozen too.
  Changing a test needs a stated reason in the pull request.
- **Fixtures are made-up data.** A fixture in this repository (`testdata/`, the test packs) holds
  invented figures in a real shape: never commit a response recorded from a real account, or real
  personal data. Unit tests run on the test packs (`internal/pack/packtest`: Testland, currency XTS,
  ISO 4217's code for testing, and Test Broker); start a package's tests with
  `packtest.Activate()` in `TestMain`.

## Packs: where the investor lives and where they buy
`internal/pack` holds a **country pack** (home currency, inflation target, withholding per source
country, REIT and fund-domicile rates, a home-market transaction tax, the switch's bond yields, the
macro areas), a **broker pack** (fees per market, FX cost, withholding overrides, whether it
credits the line's currency, the default markets) and the investor's **strategy**
(`data/profile/strategy.yaml`, `pack.Strategy`: every limit the rules judge by, the amounts and the
switch; nothing has a default, an unset key skips its rule, and an unknown key is an error; the
one exception is the run sizes in `internal/pack/runsizes.go`, process sizes whose unset value is
today's, which `pb packs` prints under `run_sizes`).
`data/config.yaml` names the active pair;
`data/packs/<kind>/<name>.yaml` is read first, else a built-in. With no config the made-up
examples (`internal/pack/examples/`) are active. Code never names a country or a broker: it reads
`pack.Active()`, and code never holds an investor's number: it reads `pack.Active().Strategy`. A
broker whose prices are more than a commission formula registers a `pack.FeeModel`
(`pack.RegisterFeeModel`).

## Extension points (for a connector kept outside this repository)
A connector adds **files** to this tree; it never edits a public file, so it rebases cleanly. It
lives in a package of its own (`internal/<name>/…`) whose `init` registers it, and it is linked into
`pb` by one more file next to `main.go`, for example `private.go`:
```go
package main

import _ "github.com/vibeportfoliobuilder/portfolio-builder/internal/mybroker"
```
The hooks (names are case-insensitive; a broker hook is keyed by the broker pack's `key`, so it
runs only while that pack is active, and several connectors can live side by side):
- `pack.Register(kind, name, yaml)` and `pack.RegisterFeeModel(name, model)`: built-in packs.
- `pbcli.RegisterCommand(func(*pbcli.Env) *cobra.Command)`: a top-level command; `Env` offers
  `Path`, `ReadYAML`, `WriteYAML`, `PrintJSON`, `Today`, `Markdown`, `Out`, `ReadWatchlist`.
- `pbcli.RegisterScreener(brokerKey, open)`: the screener `pb ly screen` reads for that broker
  (default: the public example).
- `pbcli.RegisterScreenEnricher(brokerKey, f)`: `pb screen enrich --broker`. It may set a fund
  row's `broker_facts` with `pbcli.FundBrokerFacts(broker.ETF)` from the fund data it saved.
- `pbcli.RegisterBrokerIDResolver(brokerKey, f)`: the broker's instrument id (a string: a number or
  a UUID) for `pb news`.
- `livetool.RegisterBrokerFeed(brokerKey, open)`: the broker's news feed for non-US names.
- `pbcli.RegisterDossierSource(brokerKey, f)`: where the merge reads a name's dossier blocks
  (`f(dataDir, kind, ticker) (*broker.Blocks, error)`, kind `stock` or `etf`), for a connector that
  keeps them outside `broker.yaml`; it reads files only (nothing runs on the network inside `pb`).
  nil blocks, or no source registered, is the blocks in the name's `broker.yaml`. A source that
  combines two providers (a broker and a research connector) returns one set and may put the
  other's in `Blocks.Second` (named by `SecondFile`): the merge never chooses it, and flags
  `sources_disagree` where its trailing ratios or dividends differ from the chosen ones.
- `pbcli.RegisterReportExtension(f)` with `report.RegisterPage(page)`: data under the report's
  `extra`, and an extra report page (CSS, navigation button, view, script).
- `pbcli.RegisterReviewExtension(f)`: rows of its own in `pb run review` (an account's received
  dividends against the plan, say), added with `doc.AddRow(ticker, row)` before the summary is
  counted; each row names its source.
- `rules.RegisterNameCheck(f)` and `rules.RegisterPortfolioCheck(f)`: a rule of its own on every
  name's verdict or every portfolio check (an account's yearly deposit limit, say); it reads its
  limits from the strategy's `custom:` block.
- The per-instrument file a connector writes is `broker.yaml` (`internal/broker`), the account
  files go under `data/portfolio/`, the human view is `human_view.yaml` (its `broker_id` feeds the
  news feed).

### Schema notes (optional keys a connector may fill)
Every key below is optional: a connector that leaves it out, and every older `data/` folder, keeps
working. A count or figure where 0 is real is written whenever its block is present.
- `broker.yaml: company.rating_counts` and `rating_counts_year_ago` (`{date, buy, hold, sell}`: the
  latest month's analyst split and the same month a year earlier), and `company.eps`
  (`[{fiscal_year, period: FY|Q1…Q4, actual, estimate, surprise_pct}]`, oldest first; a period not
  yet reported has no `actual`). `pb derive` reads them into `derived.yaml: broker_consensus`
  (`buy`, `hold`, `sell`, `ratings_as_of`, `buy_share_change_pp`, `year_ago_as_of`,
  `eps_next_estimate`, `eps_next_fiscal_year`, `eps_beats_last_4y`, `eps_years_compared`): the
  broker's consensus, a secondary human view, never a fair value.
- `broker.yaml: upcoming_events[]` rows of `type: EARNINGS`: `time`, `reporting_hour` (as stated:
  `BMO`, `AMC`, …), `fiscal_year`, `fiscal_period`, `eps_estimate`, and once reported `eps_actual`
  and `surprise_pct`, plus `recent_surprises` (`[{fiscal_year, fiscal_period, result, pct}]`, the
  broker's last four). Agents read the next date with
  `./pb get --watchlist broker.yaml 'upcoming_events[type=EARNINGS].time' …`.
- `edgar.yaml` (written by `pb edgar`): `filings[].accession` and `filings[].flags` (the red-flag 8-K
  items of `edgar.RedFlagItems`, `late_filing` for an NT form, `amendment` for an "/A"), and a
  top-level `late` block (`period_end`, `due`, `form`, `nt_filed`, `nt_accession`, `due_basis`) when
  the next 10-Q or 10-K is past its deadline. `pb fetch-url` on a filing's `index_url` records the
  filing's own documents in `sources.yaml`, so an exhibit can be opened next.
- `broker.yaml` dossier blocks (`internal/broker/blocks.go`), each with `source` (the connector),
  `provider` (its vendor, when stated), `as_of` and `from`/`to`: `price_history` (`interval: month`,
  `adjusted: split|total|unknown`, `line: {exchange, mic, currency}`, `closes: [{date, close}]`),
  `dividend_payments` (`payments: [{ex_date, pay_date, per_share, currency, frequency, estimated}]`,
  the full history, never trimmed), `statements` (`units: millions|thousands|ones`, unset unknown,
  `annual[]`/`interim[]` rows of `period_end`, `fiscal_year`, `fiscal_quarter`, `currency`, `revenue`,
  `ebit`, `op_income`, `net_income`, `ocf`, `capex`, `fcf`, `total_debt`, `net_debt`, `cash`,
  `dividends_paid`, `shares`, `dps`), `ratios` (`ttm`, `average_5y`, `trend`, `industry_avg`),
  `estimates` (`rows: [{metric, period, estimate, high, low, n, actual, surprise_pct}]`) and, for a
  fund, `fund.holdings_all` (`holdings: [{name, symbol, isin, weight_pct}]`, in percent: convert
  with `broker.WeightsToPercent`). `broker.Blocks.Check` lists what a rule cannot use: an
  `adjusted` other than the three is read as `unknown`; a non-monthly series and weights that sum
  like fractions of one are not used. `financial_data.yaml` stays Eulerpool's alone.
- The merge (`internal/dossier`): per block, a connector's blocks, then the SEC's
  `edgar_facts.yaml`, then Eulerpool's `financial_data.yaml`, then a gap. The first source that
  covers the window the rule needs wins (the strategy's Stable streaks plus one year, five years of
  growth, ten for the yield-on-cost path; the latest twelve months for the payout and Debt/FCF
  ratios); with none, the longest, and the field says `needs_look: only K years from <source>`, a
  data gap, never a pass or a fail. Two sources are never averaged: beyond the tolerance (dividends
  5% over the last five shared years; ratios 10% and 2 points or 0.2) both values are kept under
  `sources_disagree`. `data/config.yaml: sources: {price_history|dividend_payments|statements:
  [connector, sec, eulerpool]}` reorders a block; a source left out is not used for it. `pb derive`
  writes `derived.yaml: sources: {field: {source, kind, by, provider, as_of, years, from, to,
  needs_look, sources_disagree}}` (fields `dividend_history`, `fcf_payout_pct`, `ocf_payout_pct`,
  `debt_to_fcf`) and `--md` a Sources column, only when a name has a source besides
  `financial_data.yaml` (Eulerpool-only output is unchanged); `pb facts` names `merged_from`
  (the first source, whose rows it prints), fills a figure or a year that source lacks from the next
  one in the same currency (`filled: {field: path}` per row; cash and debt from the SEC last, whose tag
  lacks short-term investments) and prints every amount in millions; a stored 0 for a statement figure
  is a missing one. Its `gates` each take one source and one currency for the latest fiscal year and
  carry `result`: `PASS`, `FAIL`, `DISPUTED` (another source would change it), `NOT APPLICABLE` (a bank
  or insurer, on the cash flow and debt tests) or `DATA UNAVAILABLE`.
  `pb get <T> --merged … --source` reads the merged view; `pb ep returns` computes a name from its
  connector closes and ledger when they cover ten years (a `--screen` row too). Commands reuse `env.MonthlyCloses` and
  `env.DividendLedger`. `pb ep fetch --gaps-only` runs the merge offline and asks only for the
  sections behind the fields the strategy's rules lack; `--only` takes the documented routes of
  `eulerpool.Routes` (a route asks for its section). The estimate's days use the daily limit
  `resolveEP` resolves (`--daily-limit`, `PB_EP_DAILY_LIMIT`, `eulerpool.daily_limit`).
- `edgar_facts.yaml` (written by `pb edgar --facts`, `edgar.FactsDoc`): `annual[]` and `quarterly[]`
  rows with the keys of `broker.yaml: statements` rows (no `ebit`: neither taxonomy tags it), in
  millions of the row's `currency` (`dps` per share, `dps_currency` when it is declared in another,
  `shares` in millions), and `tags: {field: [{tag, taxonomy, unit, from, to, periods}]}`. Each field
  has one tag list in `edgar.StatementFields` (us-gaap, then ifrs-full for a 20-F or 40-F filer); per
  period the first tag present wins and a later filing's restatement replaces the value;
  `fiscal_year` is the year of `period_end` less ten days, never the filing's own `fy`, and is read
  that way from older files too; the merge leaves out an annual row that ends inside a fiscal year. `fcf` and
  `net_debt` are computed from their parts. A filer without XBRL facts (`edgar.ErrNoXBRLFacts`) gets
  file with no rows and a `gaps:` line.
- `edgar_insiders.yaml` (written by `pb edgar --insiders`): `trades[]` (`insider`, `role`, `date`,
  `side` buy|sell, `code` P|S, `shares`, `price`, `shares_after`, `plan_10b5_1`, `accession`, `url`)
  from the Form 4s of the last 12 months, and `summary` (counts, shares and values, written whenever
  the file is). A filer is resolved by ticker and by name (`edgar.Client.Resolve`), so a foreign
  private issuer is found whatever its ISIN says. Form 4 documents are kept in the raw cache: a filed
  form is never asked for twice.
- `financial_data.yaml: price.monthly_closes_currency` (written by `pb ep fetch`): the currency the
  vendor states for the closes, which are in the listing's unit while `price.current` is in the
  company's reporting currency (a London line of a dollar reporter: closes in GBP, price in USD).
  `eulerpool.Dossier.ClosesApart` says when the two differ (from this key, else the vendor ticker's
  suffix); never read a close against the price there. `price.cagr_*` is then the closes' own growth,
  `pb derive` corrects an older file's in `derived.yaml`, and takes `returns.yaml`'s figure where it
  has one. `pb ep returns` states no yield or total return when the vendor states the dividends in
  another currency than the closes (`n_a`: "two currencies").
- `financial_data.yaml: dividend_history.currency`: the currency the vendor states for the payments,
  which is not always the price's (a European line of a dollar reporter pays in euro). `yield` is
  written only when the two are one currency. A file fetched before v0.2.7 has the company's reporting
  currency there whatever the amounts are in: `settleLedger` (`derive_ledgerccy.go`) corrects it in
  memory when `broker.yaml: dividend_payments` or `edgar_facts.yaml` states the same amounts in another
  currency, so read the ledger through `settleLedger` or `vendorDossier`, never the raw key. Never divide
  or compare its amounts with the price or the statements directly: `eulerpool.Dossier.TTMPerShareIn`
  converts them, at the `data/macro.yaml` rate `settleLedger` sets. `derived.yaml: yield_fx_note` and
  `yield_fx_source` cite the conversion; without a rate there is no `yield_pct` (`n_a.yield_pct`).
- `financial_data.yaml: dividend_history` ends at the price's day. `payments`, `ttm_per_share`, `by_fy`, the
  streaks and the growth hold only what went ex by then; later payments are `upcoming[]` with `status`
  `declared` or `estimated`, absent when the source does not say: show that as "not stated", never as
  declared. A file from before v0.2.8 mixes them: `Dossier.ToPriceDay` (`priceday.go`; `settleLedger` calls
  it) sorts it in memory, and `dividendsByPriceDay` does so for a reader of the raw fields. The trailing year
  is `returns.TrailingYear`: while the next payment is not overdue it runs back from the last ex-date (a
  ledger can lag by weeks), else from the price's day. `source` names the route: `desk/dividends`, or absent
  for `equity/dividends`, used when the first has nothing or converts payments to another currency
  (`desk.go`). `vendor_type: special` is the vendor's own mark, compared with the connector's (a data_gaps
  line where they differ); no amount rests on it. `declared` (`currency`, `source`, `converted`, `payments`) holds the trailing payments in the
  currency the company declares in, only when `edgar_facts.yaml` states that currency and the ledger is in
  another; `Dossier.YieldBasis` strikes the yield on it. `derived.yaml` gets `ttm_dividend_used`,
  `upcoming_dividends` and `yield_currency_note`.
- `financial_data.yaml: revenue_segments` and `filings` (`pb ep fetch --sections segments,filings`, never part
  of a full fetch), `macro.yaml: central_bank_meetings` and `fx[].source: market/fx` (the market's rate where
  an ECB fixing is missing or over a week old) are a second source: the note or the gap line beside each
  says so.
- `financial_data.yaml: sections_as_of` (written by `pb ep fetch --sections` / `--reported`):
  `{quarterly|annual|dividends|analyst|price|ratios|ownership|insider|segments|filings: <date>}`, the date each
  block was last renewed by a light refresh. The top-level `as_of` stays the date of the last full
  fetch; a block not listed is as old as `as_of`. A full fetch drops the key.
- `financial_data.yaml: fetched` and `sections_fetched` (same keys as `sections_as_of`), the ETF
  `financial_data.yaml: fetched` and every returns block's `fetched` (`returns.yaml`, a screen row's
  `returns`): the date of the oldest Eulerpool answer the block was built from. A long cache lifetime
  can make it older than `as_of` (which stays the fetch's date; `price_as_of` stays the last close's).
- `data/config.yaml: eulerpool` (`pack.EulerpoolConfig`, all optional): `reserve` (unset: 50; 0
  spends to the last request; -1 off), `daily_limit` (unset: no local daily cap) and `cache:
  {quote_hours, fundament_days, max_age_days}` (unset: 12, 7, 30). `PB_EP_RESERVE` and
  `PB_EP_DAILY_LIMIT` beat it and a `pb ep` flag beats both; `pb packs` prints what is in force.
  The quota file (`os.UserCacheDir()/pb/eulerpool/quota.json`, `eulerpool.QuotaState`) keeps the
  vendor's count, `today: {date, count}` (this machine's attempts on the UTC day) and
  `last_refusal` (the machine fields of the latest quota 429, never its prose or the key).
- `data/etfs/<T>/human_view.yaml: fund` (`medalist`, `medalist_as_of`, `people`, `process`,
  `parent`, `star_rating`, `category`, `category_index`, `sustainability`): a fund's human view, in
  its own block since funds have no moat or fair value. `covered` keeps its meaning (an analyst set
  the rating) and a fund file is covered only when it says `covered: true`; a model's rating also
  sits under `quantitative` with `covered: false`, and the `fund` block is filled either way. The
  agents call that a "model rating", never "no human view"; `agents_doc_test.go` checks the
  prompts say so, and that each `.codex/agents/*.toml` stays in step with its `.md`.
- `broker.yaml: dividend_payments` (`internal/broker/blocks.go`: `source`, `provider`, `as_of`,
  `from`, `to`, and `payments: [{ex_date, pay_date, per_share, currency, frequency, estimated}]`, the
  full history) and `price_history` (`interval: month`, `adjusted: split|total|unknown`,
  `closes: [{date, close}]`). `pb portfolio check` reads `price_history` before
  `financial_data.yaml price.monthly_closes` for its `correlation` block, and `dividend_payments`
  (trailing 12 months) as the second calendar of its `income_by_month` block, after
  `dividend_history.payments` and before `upcoming_events[]` rows with a `payment_date` (rows are
  selected by that field, not by `type`). It matters most for funds: Eulerpool's fund routes carry no
  distributions.
- Strategy key `max_pair_correlation` (ρ, -1 to 1): the highest monthly-return correlation two
  lines of a mix may have (`pb portfolio check` rule `max_pair_correlation`; unset: the 5 highest
  pairs are listed under `correlation.top_pairs`, judged by nothing).
- `derived.yaml: coverage` (`{grade: A|B|C, reasons[]}`, written by `pb derive` for every stock):
  A when the human view is covered with `fair_value_as_of` within 12 months, `financial_data.yaml`
  has at least 5 annual years and no `data_gaps` touch the statements or dividends; B when one of
  those fails; C when two or more fail or there is no `human_view.yaml`. Fixed data-quality
  definitions, not strategy keys; `reasons` names each failed criterion's file.
- Strategy key `veto: [flags…]` (closed set `pack.VetoFlags`: `edgar_red_flag_12m`, `late_filing`,
  `dividend_cut_12m`, `safe_dividend_fail`, `moat_none`, `negative_fcf_3y`; an unknown flag is an
  error) and `derived.yaml: vetoes_hit` (`[{flag, detail, possible_artifact}]`, `[]` when set and
  nothing trips, absent when the key is unset) with `vetoes_unchecked` (`[{flag, why}]`, a flag the
  data could not settle). `possible_artifact` marks a `dividend_cut_12m` that may be a special or
  an FX move.
- Strategy keys `hurdle_return_pct` (the total return a year asked of a stock: `pb implied`'s
  discount rate, shown at −2, 0 and +2 points) and `terminal_growth_pct` (growth after year 10 in
  `pb implied`'s two-stage view). Unset: no implied rows (no two-stage rows), listed under
  `strategy_unset`.
- The `pb-levels` block: `fit.md` (portfolio-strategist) and `verdicts.md` (committee-chair) each end
  with one fenced block marked ` ```yaml pb-levels `, a list of `{ticker, verdict, score, trigger,
  add_below, trim_above, exit_if}` (a condition is `{field: "<file>.yaml <pb get path>", equals |
  below | above}`; levels in the price currency). `pb run review` reads it; `pb run section` and the
  report page leave it out; `pb run join` moves each part's block to the end as one. A misspelled
  key makes the block a gap.
- `data/runs/<date>/review_baseline.yaml` (written by `pb report build`): each watchlist name's
  price, TTM dividend, yield, safe dividend, fair value and moat with their dates, as the run saw
  them: the "then" of `pb run review`.
- `edgar.yaml: ffo[].affo_millions` (a year's adjusted FFO in millions of USD, as a filing states it):
  `pb implied` reads a REIT's cash-flow view from it; without it that view is a gap. `pb edgar --ffo`
  fills it for the newest three years from the 10-K's reconciliation line (`edgar.ReadAFFO`, scaled
  against the tagged FFO) when the 10-K states one.
- `data/runs/<date>/screen.yaml`: `stage` (1: the broker's screener figures only; 2: gets Eulerpool
  data; absent in a one-stage screen, where every row does), set by `pb screen draft` when the
  strategy sets `screen_deep_stocks` or `screen_deep_funds` and by `pb screen deep`; a stock's
  `industry_source` (`broker`, `eulerpool`, `eulerpool, carried from <run>`); a fund's
  `broker_facts` (`yield_pct`, `dividend`, `dividend_currency`, `return_5y_pct`, `return_basis`:
  `total | price | unknown` from `broker.yaml: fund.return_basis`, `launched`, `line`, `as_of`,
  `source`). A broker return is never called a total return unless its basis is `total`.
- `returns.yaml` and screen `returns` blocks: `total_return_basis: price_plus_ttm_yield` marks a
  distributing fund's total return filled as price CAGR plus the trailing yield, only for the
  windows its `broker.yaml: dividend_payments` covers; a window before `fund.launched` has the gap
  `launched <date>`.
- `data/runs/<date>/peer_inputs.yaml` (read by `pb peers`): `names: [{ticker, peers: [{ticker,
  isin, source}]}]`, at most 4 peers a name, `source` required. A peer is read from a watchlist
  dossier or a stage-2 screen row only, never fetched.
- `human_view.yaml: commentary[].fair_value` and `fair_value_currency`: the fair value a dated note
  states. `pb derive` takes the newest note dated after `fair_value_as_of` (this field, else one
  figure read from the note's text) as `derived.yaml: human_view.fair_value`, with `fair_value_source`
  naming the note and the older figure under `fair_value_history`.

- `data/runs/<date>/screen.yaml`: every stock and fund row's `yoc` block (written by `pb screen
  enrich`): `yoc_5y_pct`, `yoc_10y_pct` (one payment today, net yield × (1 + g)^(n−1)), `net_yield_pct`,
  `growth_pct`, `growth_basis`, `source`, or `n_a` with the reason. The Screen page's DCA mode computes
  its own figures from the row with the template's `projectYoC`.
- `data/config.yaml: run:` (`pack.LoadRun`, printed by `pb packs`): `batch_size` (names per agent call),
  `parallel_batches` (1, N or `max`), `ask_before` (`subagent`, `agent` or `none`); unset keeps the
  behaviour from before the block. `pb run prepare` writes `data/runs/<date>/prepared/<agent>[_partN].md`,
  within the agent's own limits (`prepRecipes`), and lists what it cut or left out, with the command
  that prints it, under "Not included" at the top;
  `pb run join` also merges `scenario_inputs_part<N>.yaml` into `scenario_inputs.yaml`.

## Code rules
- Imports point downward: `internal/pbcli` → `internal/rules` → `internal/stock/*`, `internal/pack`, `internal/lp`;
  `internal/report` is rendering only; `internal/source/*` → `internal/{httpx,cache,store,docfmt,core}`.
  Sources never import each other or the CLI. `internal/dossier` (the merge) sits between them:
  `internal/pbcli` → `internal/dossier` → `internal/broker`, `internal/source/*`, `internal/stock/*`.
- Every output file is written with `docfmt.MarshalYAML` (two-space YAML) through
  `store.WriteFileAtomic`; JSON stored on disk uses a two-space indent; JSON on stdout is compact (a top-level list one element per line, an object one key per line), to keep agent reads small.
- `data/` holds normalized YAML only, latest version overwritten in place. Raw responses go to the
  cache under `os.UserCacheDir()/pb`, never into the repository.
- Missing data is absent (`nil`, `needs_look`), never a zero. Comments: one or two lines saying why.
- Never print or commit `.env` values, tokens, cookies, account ids or balances.
- **Never spoof a browser User-Agent or bypass a bot check.**
- The report template's `<pb-model>` block mirrors `rules.ProjectYoC` and `rules.ProjectSwitch`;
  `internal/pbcli/model_test.go` runs it in node against pb, so change both together.

## Package map
```
main.go                      loads .env, runs internal/pbcli
internal/pbcli               the cobra tree; one file per command group
internal/pack                country and broker packs; examples/ (made up), packtest/ (tests)
internal/broker              the per-instrument schema a connector writes (broker.yaml)
internal/dossier             the merge: connector blocks, SEC facts, Eulerpool, per block and window
internal/rules               the strategy in code: groups, safe dividend, cap bands, withholding,
                             the portfolio check, the yield-on-cost path, the switch to income
internal/lp                  a small dense LP solver (two-phase simplex, Bland's rule) for pb portfolio solve
internal/report              pb report build: the page template and its extension slots
internal/source/eulerpool    Eulerpool API: dossiers, ETFs, macro, news; disk cache
internal/source/lightyear    Lightyear's public screener (no login): the example screener connector
internal/source/edgar        SEC filings index, FFO/AFFO, statements and dps from XBRL, Form 4
internal/source/tavily       web search
internal/stock/screen        where a dividend is sourced, withholding tiers
internal/stock/divscore      the dividend safety score
internal/stock/returns       price and total returns, dividend growth, specials
internal/agent/livetool      search, fetch-url and news tools with citation ledgers
internal/{httpx,cache,store,docfmt,core,dotenv}   transport, raw cache, atomic writes, YAML
internal/models              pb models apply: data/config.yaml models: into the agent files
scripts/bench                /model-bench: sandbox, pb wrapper, step runner, scorer, blind review,
                             builder mock check (stdlib Python; run by benchscripts_test.go)
```

## pb portfolio check and solve
- **Fund or stock** comes from the data (`pbcli` `lineKind`): `watchlist.yaml`'s kind, else the one
  folder that holds the name (`data/etfs/<T>` or `data/stocks/<T>`), else the mix's `kind`
  (`stock`, `etf_dist`, `etf_acc`; `etf` and `fund` read as `etf_dist`). A line the data overrules,
  or that nothing decides, carries a note (`kind_basis`).
- **`income_groups:`** (strategy): `{<name>: {tickers, countries, currencies, min_withholding_pct,
  min_pct, max_pct}}`. A line is a member when it matches any selector; its country is a stock's
  `country` or a fund's ISIN domicile. One rule per bound (`income_group_<name>_min|_max`) on the
  group's share of the net income; unset, the rule `income_groups` is skipped.
- **`excluded_in_funds`** looks through `broker.yaml: fund.top_holdings` only (often the ten
  largest): a name further down a fund is not seen, so the figure is a lower bound, reported and
  never capped.
- `--out /dev/null` (any device or pipe) is written straight through, with no temp file.
- **`pb portfolio solve`** (`rules.Solve`, on `internal/lp`, a dense two-phase simplex with Bland's
  rule; no dependency) holds every check rule that is linear in the weights: an income share is
  `n_i·w_i <= cap·Σ n_j·w_j`. A rule added to the check that is linear belongs in `solver.limits`
  too, with a test that the solved weights pass it; one that is not goes in `notModelled`. The
  answer is lexicographic: least total absolute deviation from the targets, then the goal, then the
  smallest largest deviation; checked limits sit `--margin` inside their bounds so the two-decimal
  weights pass the check's rounding. Infeasible: a deletion filter leaves a minimal conflicting set,
  and a bisection per member finds the value it would need with every other limit as it is.

## Agents and skills
- Skills live once in `.agents/skills/` (Codex and OpenCode read it); `.claude/skills` and
  `.grok/skills` are links to it. Keep a skill's `name` and `description` frontmatter; name no assistant-specific tool
  in a shared skill without saying what to do where it is absent.
- Analyst subagents are `.claude/agents/*.md`. Codex reads them through `.codex/agents/*.toml`: one
  pointer file per agent (`name` with underscores, `description` copied from the agent's frontmatter,
  `developer_instructions` naming the `.md` file), with no model or effort so the session's apply
  (unless `pb models apply` set an OpenAI model).
  OpenCode reads them through `.opencode/agents/*.md`: the same `description`, `mode: subagent`, the
  Claude agent's model through Claude Agent with an effort (`claude-agent/opus#high`,
  `claude-agent/sonnet#medium`), `permissions` that leave only the Claude agent's tools (read,
  glob, grep, edit, shell), and a body naming the `.md` file. A new or renamed agent needs all three files;
  `agents_doc_test.go` keeps them in step. An assistant without subagents runs each file as a prompt
  of its own, in the order AGENTS.md gives.
- `opencode.jsonc` mirrors `.claude/settings.json`: change both together. A hook in
  `.claude/settings.json` has its OpenCode twin in `.opencode/plugins/` (loaded without a config entry).
- `pb models apply` (`internal/models`) writes `data/config.yaml: models:` into the agent files: only
  the `model:` lines (`model =` in a Codex pointer, OpenAI models only; Claude aliases only in
  `.claude/agents/`), the `<agent>-second.md` OpenCode pointers it marks as its own, and in
  `opencode.jsonc` only `model`, `small_model` and `providers`. The shipped files are the `claude`
  preset (`TestShippedFilesAreTheClaudePreset`); a model change is not a prompt change.
- /model-bench copies the repository into a sandbox without `data/portfolio`, `data/secrets`,
  `data/memory` and `data/sessions`; a fork lists its own private folders (and `block: <pb command>`
  lines for its connector commands) in `.bench-exclude` at the root, a file of its own.
- Prompts never hold an investor's personal facts, a country's rates or a broker's prices: those come
  from the profile and the packs.
