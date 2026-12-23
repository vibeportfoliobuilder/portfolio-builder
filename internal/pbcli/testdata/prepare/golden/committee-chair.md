# Prepared inputs: committee-chair, run 2031-01-02, part 2

Written by `pb run prepare --run 2031-01-02 --agent committee-chair --tickers TSTF,TSTB,TSTA --part 2`. Read this file first: it holds the routine reads of your Inputs section for these names, in watchlist order. Every block names the file and field, or the command, it was read from: cite that source, never this file. DATA UNAVAILABLE marks an input that is missing. Long text, long lists and long sections are cut, and each cut names the command that prints the rest. The read-only helpers stay for anything not here and for checking a figure.

Names: TSTA (stock), TSTB (stock), TSTF (etf)

## Shared inputs

### Strategy (pb packs --brief: strategy, strategy_unset; profile/strategy.yaml)

```yaml
start_amount: 100000
monthly: 20000
target_monthly: 15000
higher_monthly: 30000
group_yield_pct: 5
goat_growth_pct: 5
grower_growth_pct: 8
stable_grower_years: 12
stable_payer_years: 15
low_yield_pct: 1.5
large_cap_only_groups:
- Grower
- Stable Grower
- Stable Payer
high_yield_flag_pct: 5
high_yield_min_price_cagr_pct: -2
min_yield_plus_growth_pct: 7
max_payout_pct: 75
max_reit_payout_pct: 85
max_debt_to_fcf: 4
min_cover: 1.2
etf_min_pct: 25
etf_max_pct: 55
weight_cap_pct: 12
income_cap_pct: 18
etf_income_cap_pct: 35
moonshot_income_cap_pct: 8
currency_income_cap_pct:
  GBP: 25
fee_max_pct: 0.6
yoc_year10_pct: 8
price_growth_pct: 4
price_growth_tolerance_pct: 0.5
projection_growth_cap_pct: 9
projection_growth_haircut: 0.75
stock_reinvest_currencies:
- XTS
switch_years:
- 8
- 12
- 16
switch_sell_pct: 55
switch_stock_share_pct: 45
bond_cap_pct: 20
double_down_etf_drop_pct: 12
double_down_stock_drop_pct: 25
double_down_multiple: 2
income_currencies:
- USD
- EUR
- GBP
excluded_tickers:
  XEXA: test exclusion
  XEXB: test exclusion
excluded_fund_words:
- bond
- fixed income
- money market
liked_tickers:
- AAPL
```
- Not set in your strategy (rules skipped): income_groups, max_pair_correlation, veto, hurdle_return_pct, terminal_growth_pct

### runs/2031-01-02/moat_review.md, ## Summary (pb run section runs/2031-01-02/moat_review.md --summary)

> ## Summary
> | Ticker | Name | Result | Confidence |
> |---|---|---|---|
> | TSTA | Testco | CONSISTENT | High |
> | TSTB | Bareco | UNTESTABLE | Low |
>
> Out of scope: TSTF

### runs/2031-01-02/ceo_review.md (joined from ceo_review_part1.md), ## Summary (pb run section runs/2031-01-02/ceo_review.md --summary)

> #### Summary (ceo_review_part1.md)
>
> | Ticker | Filter |
> |---|---|
> | TSTA | YES |

### runs/2031-01-02/scenarios.md, ## Summary (pb run section runs/2031-01-02/scenarios.md --summary)

> ## Summary
> | Ticker | Base 10y CAGR |
> |---|---|
> | TSTA | 7% |

### runs/2031-01-02/news_macro_2031-01-02.md, the "Status…" heading (pb run section runs/2031-01-02/news_macro_2031-01-02.md --heading Status)

> ## Status
> | Ticker | Status |
> |---|---|
> | TSTA | WATCH |


## TSTA — Testco (stock)

### stocks/TSTA/derived.yaml (./pb get TSTA derived.yaml)

```yaml
rules.group: GOAT
rules.cap_band: large
rules.withholding:
  country: ZZ
  rate_pct: 10
  tier: A
rules.net_yield_pct: 3.6
rules.safe_dividend: pass
yield_pct: 4
dividend_growth_pct:
  1y: 5
  3y: 4.5
  5y: 5.1
  10y: 6
payout_pct: 68
debt_to_fcf: 2.1
price_cagr_pct:
  1y: 3
  5y: 4.2
  10y: 5
human_view:
  currency: XTS
  fair_value: 60
  moat: Wide
  moat_trend: Stable
  price_to_fair_value: 0.88
broker_consensus:
  buy: 10
  eps_beats_last_4y: 3
  eps_years_compared: 4
  hold: 5
  rating_mean: 1.9
  sell: 1
  target_mean: 58
```
- DATA UNAVAILABLE (not in stocks/TSTA/derived.yaml): rules.groups, rules.group_notes, pegy, ttm_used, data_gaps

### pb facts TSTA --md

##### TSTA (stocks/TSTA/financial_data.yaml, XTS)

Units: millions

| FY | Revenue | Op income | Op margin % | FCF | FCF margin % | Diluted shares | DPS | Cash+ST inv | Total debt | Source |
|---|---|---|---|---|---|---|---|---|---|---|
| 2027 | 900 | 240 | 26.67 | 180 | 20 | 100 | – | – | – | years[fiscal_year=2027].statements |
| 2028 | 950 | 260 | 27.37 | 190 | 20 | 99 | 1.9 | – | – | years[fiscal_year=2028].statements |
| 2029 | 1000 | 280 | 28 | 200 | 20 | 98 | 2 | 50 | 430 | years[fiscal_year=2029].statements |
| TTM  | 1100 | 300 | 27.27 | 210 | 19.09 | – | 2.1 | – | – | ttm.statements |

Source: the row's Source in financial_data.yaml (unless it names derived.yaml), key = the column (revenue, op_income, fcf, diluted_shares, cash_and_st_inv, total_debt); DPS = dividend_history.by_fy[fiscal_year=FY].total (TTM: dividend_history.ttm_per_share); margins computed as op_income or fcf / revenue × 100.

Gates:
- gate1_revenue_cagr_3y_pct: –; DATA UNAVAILABLE: needs a positive revenue for FY2026 and FY2029; source computed: (revenue latest / revenue three years earlier)^(1/3) − 1 from financial_data.yaml years[fiscal_year=2026].statements.revenue and financial_data.yaml years[fiscal_year=2029].statements.revenue
- gate1_profitable: [fcf > 0 and op_margin_pct > 0: true]; parts fcf: 200; fy: 2029; op_margin_pct: 28; source financial_data.yaml years[fiscal_year=2029].statements.fcf and op_income / revenue
- gate1_cash_vs_debt: [cash_and_st_inv > total_debt: false]; parts cash_and_st_inv: 50; fy: 2029; total_debt: 430; source financial_data.yaml years[fiscal_year=2029].statements.cash_and_st_inv and .total_debt
- gate1_tests: 1 passed of 2 known (2 of 3 passes gate 1); source computed: the three gate1_ tests
- gate2_rule_of_40: 25.26 [revenue growth % + FCF margin % >= 40: false]; parts fcf_margin_pct: 20; revenue_growth_pct: 5.26; source computed: (revenue FY2029 / revenue FY2028 − 1) × 100 + fcf / revenue × 100, from financial_data.yaml years[fiscal_year=2028].statements.revenue, financial_data.yaml years[fiscal_year=2029].statements.revenue and years[fiscal_year=2029].statements.fcf

### stocks/TSTA/human_view.yaml (./pb get TSTA human_view.yaml)

```yaml
as_of: "2030-11-30"
moat: Wide
moat_trend: Stable
fair_value: 60
fair_value_currency: XTS
uncertainty: Low
capital_allocation: Exemplary
```

### runs/2031-01-02/moat_review.md, section TSTA (pb run section runs/2031-01-02/moat_review.md TSTA)

> - Result: CONSISTENT — confidence High
> ### Reverse-engineering test
> Invented reasons.
> ### What would change my mind
> A made-up price war.

### runs/2031-01-02/ceo_review.md (joined from ceo_review_part1.md), section TSTA (pb run section runs/2031-01-02/ceo_review.md TSTA)

> - Filter: YES
> ### What would change my mind
> The new CFO cuts the dividend.

### runs/2031-01-02/scenarios.md, section TSTA (pb run section runs/2031-01-02/scenarios.md TSTA)

> Base case: invented.

### runs/2031-01-02/news_macro_2031-01-02.md, section TSTA (pb run section runs/2031-01-02/news_macro_2031-01-02.md TSTA)

> WATCH: the CFO change.

### runs/2031-01-02/screen_notes.md, rows for TSTA

| TSTA | invented thesis |


## TSTB — Bareco (stock)

### stocks/TSTB/derived.yaml (./pb get TSTB derived.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/derived.yaml

### pb facts TSTB --md

##### TSTB

DATA UNAVAILABLE: no stocks/TSTB/financial_data.yaml

### stocks/TSTB/human_view.yaml (./pb get TSTB human_view.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/human_view.yaml

### runs/2031-01-02/moat_review.md, section TSTB (pb run section runs/2031-01-02/moat_review.md TSTB)

> - Result: UNTESTABLE — no human view

### runs/2031-01-02/ceo_review.md (joined from ceo_review_part1.md), section TSTB (pb run section runs/2031-01-02/ceo_review.md TSTB)

- DATA UNAVAILABLE: runs/2031-01-02/ceo_review.md (joined from ceo_review_part1.md) has no "## TSTB" section

### runs/2031-01-02/scenarios.md, section TSTB (pb run section runs/2031-01-02/scenarios.md TSTB)

- DATA UNAVAILABLE: runs/2031-01-02/scenarios.md has no "## TSTB" section

### runs/2031-01-02/news_macro_2031-01-02.md, section TSTB (pb run section runs/2031-01-02/news_macro_2031-01-02.md TSTB)

- DATA UNAVAILABLE: runs/2031-01-02/news_macro_2031-01-02.md has no "## TSTB" section

### runs/2031-01-02/screen_notes.md, rows for TSTB

- DATA UNAVAILABLE: runs/2031-01-02/screen_notes.md names TSTB in no section or table row


## TSTF — Test Income Fund (etf)

### etfs/TSTF/broker.yaml (./pb get TSTF broker.yaml)

```yaml
fund.yield_pct: 3.5
fund.dividend_currency: XTS
fund.ter_pct: 0.29
fund.distribution_policy: DISTRIBUTING
fund.top_holdings:
- name: Testco
  pct: 4.1
'dividend_payments.payments.-8:':
- currency: XTS
  ex_date: "2030-09-15"
  per_share: 0.3
```
- DATA UNAVAILABLE (not in etfs/TSTF/broker.yaml): fund.dividend, fund.domicile, fund.benchmark, fund.aum_millions, fund.return_5y_pct, fund.return_basis, fund.countries, fund.industries, fund.kid_url

### etfs/TSTF/financial_data.yaml (./pb get TSTF financial_data.yaml)

- DATA UNAVAILABLE: no etfs/TSTF/financial_data.yaml

### etfs/TSTF/human_view.yaml (./pb get TSTF human_view.yaml)

```yaml
as_of: "2030-10-01"
source: test research
covered: false
fund:
  medalist: Silver
  medalist_as_of: "2030-10-01"
  parent: Average
  people: High
  process: Above Average
```
- DATA UNAVAILABLE (not in etfs/TSTF/human_view.yaml): quantitative

### runs/2031-01-02/scenarios.md, section TSTF (pb run section runs/2031-01-02/scenarios.md TSTF)

> Short form: invented.

### runs/2031-01-02/news_macro_2031-01-02.md, section TSTF (pb run section runs/2031-01-02/news_macro_2031-01-02.md TSTF)

- DATA UNAVAILABLE: runs/2031-01-02/news_macro_2031-01-02.md has no "## TSTF" section

### runs/2031-01-02/screen_notes.md, rows for TSTF

| TSTF | income sleeve |
