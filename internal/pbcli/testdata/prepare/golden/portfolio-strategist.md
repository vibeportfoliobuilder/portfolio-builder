# Prepared inputs: portfolio-strategist, run 2031-01-02, part 2

Written by `pb run prepare --run 2031-01-02 --agent portfolio-strategist --tickers TSTF,TSTB,TSTA --part 2`. Read this file first: it holds the routine reads of your Inputs section for these names, in watchlist order. Every block names the file and field, or the command, it was read from: cite that source, never this file. DATA UNAVAILABLE marks an input that is missing. Long text, long lists and long sections are cut, and each cut names the command that prints the rest. The read-only helpers stay for anything not here and for checking a figure.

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

### This run's verdicts.md, the "Verdict table…" heading

- DATA UNAVAILABLE: this run's verdicts.md is not written (no file, no batch files)

### macro.yaml (./pb get macro.yaml)

```yaml
as_of: "2031-01-01"
fx:
- change_1m_pct: 0.2
  pair: USD/XTS
  rate: 1.5
data_gaps:
- 'cpi: no print for ZZ since 2030-09'
```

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
dividend_currency: XTS
rules.safe_dividend: pass
industry: Test Beverages
max_drawdown_pct: -31.5
yoc_path:
  growth_basis: the lowest dividend CAGR (10y 6%, 5y 5.1%, 3y 4.5%) = 4.5%
  growth_pct: 4.5
  net_yield_pct: 3.6
  years_pct:
  - 3.6
  - 3.76
  - 3.93
  - 4.11
  - 4.29
  - 4.49
  - 4.69
  - 4.9
  - 5.12
  - 5.35
```
- DATA UNAVAILABLE (not in stocks/TSTA/derived.yaml): sector, data_gaps

### stocks/TSTA/financial_data.yaml (./pb get TSTA financial_data.yaml)

```yaml
currency: XTS
price_currency: XTS
price.current: 52.5
price.price_as_of: "2030-12-19"
price.52_week_high: 55
```

### stocks/TSTA/broker.yaml (./pb get TSTA broker.yaml)

```yaml
company.beta: 0.6
```

### stocks/TSTA/human_view.yaml (./pb get TSTA human_view.yaml)

```yaml
as_of: "2030-11-30"
moat: Wide
moat_trend: Stable
fair_value: 60
fair_value_currency: XTS
```

### this run's verdicts.md, TSTA

- DATA UNAVAILABLE: this run's verdicts.md is not written (no file, no batch files)

### runs/2031-01-02/scenarios.md, section TSTA (pb run section runs/2031-01-02/scenarios.md TSTA)

> Base case: invented.

### runs/2031-01-02/news_macro_2031-01-02.md, section TSTA (pb run section runs/2031-01-02/news_macro_2031-01-02.md TSTA)

> WATCH: the CFO change.


## TSTB — Bareco (stock)

### stocks/TSTB/derived.yaml (./pb get TSTB derived.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/derived.yaml

### stocks/TSTB/financial_data.yaml (./pb get TSTB financial_data.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/financial_data.yaml

### stocks/TSTB/broker.yaml (./pb get TSTB broker.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/broker.yaml

### stocks/TSTB/human_view.yaml (./pb get TSTB human_view.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/human_view.yaml

### this run's verdicts.md, TSTB

- DATA UNAVAILABLE: this run's verdicts.md is not written (no file, no batch files)

### runs/2031-01-02/scenarios.md, section TSTB (pb run section runs/2031-01-02/scenarios.md TSTB)

- DATA UNAVAILABLE: runs/2031-01-02/scenarios.md has no "## TSTB" section

### runs/2031-01-02/news_macro_2031-01-02.md, section TSTB (pb run section runs/2031-01-02/news_macro_2031-01-02.md TSTB)

- DATA UNAVAILABLE: runs/2031-01-02/news_macro_2031-01-02.md has no "## TSTB" section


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

### this run's verdicts.md, TSTF

- DATA UNAVAILABLE: this run's verdicts.md is not written (no file, no batch files)

### runs/2031-01-02/scenarios.md, section TSTF (pb run section runs/2031-01-02/scenarios.md TSTF)

> Short form: invented.
