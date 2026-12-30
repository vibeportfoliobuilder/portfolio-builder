# Prepared inputs: scenario-analyst, run 2031-01-02, part 2

Written by `pb run prepare --run 2031-01-02 --agent scenario-analyst --tickers TSTF,TSTB,TSTA --part 2`. Read this file first: it holds the routine reads of your Inputs section for these names, in watchlist order. Every block names the file and field, or the command, it was read from: cite that source, never this file. DATA UNAVAILABLE marks an input that is missing. Long text, long lists and long sections are cut, and each cut names the command that prints the rest. The read-only helpers stay for anything not here and for checking a figure.

Names: TSTA (stock), TSTB (stock), TSTF (etf)

## Not included

- Cut (price.monthly_closes: the last 24 dates): `./pb get TSTA financial_data.yaml price.monthly_closes`

## Shared inputs

### Strategy (pb packs --brief: strategy, strategy_unset; profile/strategy.yaml)

```yaml
max_payout_pct: 75
max_reit_payout_pct: 85
price_growth_pct: 4
projection_growth_haircut: 0.75
projection_growth_cap_pct: 9
```

### macro.yaml (./pb get macro.yaml)

```yaml
as_of: "2031-01-01"
policy_rates:
- as_of: "2030-12-15"
  country: ZZ
  rate_pct: 3.5
fx:
- change_1m_pct: 0.2
  pair: USD/XTS
  rate: 1.5
data_gaps:
- 'cpi: no print for ZZ since 2030-09'
```
- DATA UNAVAILABLE (not in macro.yaml): us_rates, cpi, country_risk


## TSTA — Testco (stock)

### stocks/TSTA/financial_data.yaml (./pb get TSTA financial_data.yaml)

```yaml
as_of: "2030-12-20"
currency: XTS
price_currency: XTS
price.current: 52.5
price.price_as_of: "2030-12-19"
price.52_week_high: 55
price.52_week_low: 44
price.cagr_5y: 4.2
price.monthly_closes:
  2029-01: 43.1
  2029-02: 43.2
  2029-03: 43.3
  2029-04: 43.4
  2029-05: 43.5
  2029-06: 43.6
  2029-07: 43.7
  2029-08: 43.8
  2029-09: 43.9
  2029-10: 44
  2029-11: 44.1
  2029-12: 44.2
  2030-01: 46.1
  2030-02: 46.2
  2030-03: 46.3
  2030-04: 46.4
  2030-05: 46.5
  2030-06: 46.6
  2030-07: 46.7
  2030-08: 46.8
  2030-09: 46.9
  2030-10: 47
  2030-11: 47.1
  2030-12: 47.2
ratios:
  gross_margin: 60.2
  op_margin: 28.1
  roic: 14.5
analyst:
  target_as_of: "2030-03-10"
  target_mean: 58
ttm.period_end: "2030-09-30"
years.-5:.fiscal_year:
- 2027
- 2028
- 2029
years.-5:.statements.net_debt:
- 400
- 390
- 380
years.-5:.statements.dividends_paid:
- -120
- -125
- -130
shares.share_count_trend:
- period: "2028"
  shares: 99
- period: "2029"
  shares: 98
dividend_history.currency: XTS
dividend_history.ttm_per_share: 2.1
dividend_history.yield: 4
dividend_history.cagr_5y: 5.1
dividend_history.cagr_10y: 6
dividend_history.payment_years: 30
dividend_history.no_cut_years: 30
dividend_history.increase_streak_years: 20
'dividend_history.by_fy.-10:':
- count: 4
  fiscal_year: 2028
  fully_paid: true
  total: 1.9
- count: 4
  fiscal_year: 2029
  fully_paid: true
  total: 2
data_gaps:
- 'analyst: estimates froze in 2030-03'
```
- DATA UNAVAILABLE (not in stocks/TSTA/financial_data.yaml): price.market_cap, price.cagr_1y, price.cagr_10y, dividend_history.payments_per_year, dividend_history.cagr_1y, dividend_history.cagr_3y, dividend_history.last_ex_date
- Cut: price.monthly_closes: the last 24 of 36 dates; the rest: `./pb get TSTA financial_data.yaml price.monthly_closes`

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

### stocks/TSTA/derived.yaml (./pb get TSTA derived.yaml)

```yaml
price: 52.5
price_currency: XTS
yield_pct: 4
dividend_growth_pct:
  1y: 5
  3y: 4.5
  5y: 5.1
  10y: 6
payout_pct: 68
debt_to_fcf: 2.1
rules.group: GOAT
rules.cap_band: large
rules.withholding:
  country: ZZ
  rate_pct: 10
  tier: A
rules.net_yield_pct: 3.6
rules.safe_dividend: pass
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
dividend_currency: XTS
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
max_drawdown_pct: -31.5
```
- DATA UNAVAILABLE (not in stocks/TSTA/derived.yaml): fcf_payout_pct, pe, pegy, special_dividends, ttm_used, data_gaps

### stocks/TSTA/human_view.yaml (./pb get TSTA human_view.yaml)

```yaml
as_of: "2030-11-30"
moat: Wide
moat_trend: Stable
fair_value: 60
fair_value_currency: XTS
fair_value_as_of: "2030-11-30"
uncertainty: Low
bull_case:
- Invented pricing power holds.
bear_case:
- Made-up sugar taxes spread.
commentary.*.title:
- Economic Moat
- Capital Allocation
```

### stocks/TSTA/broker.yaml (./pb get TSTA broker.yaml)

```yaml
company.dividend_yield_pct: 4
company.target_mean: 58
company.rating_mean: 1.9
```
- DATA UNAVAILABLE (not in stocks/TSTA/broker.yaml): company.ttm_dividend, company.payout_ratio_pct, company.div_growth_3y_pct, company.div_growth_10y_pct, company.target_low, company.target_high, dividend_payments.payments.-8:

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

### runs/2031-01-02/screen_notes.md, rows for TSTA

| TSTA | invented thesis |


## TSTB — Bareco (stock)

### stocks/TSTB/financial_data.yaml (./pb get TSTB financial_data.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/financial_data.yaml

### pb facts TSTB --md

##### TSTB

DATA UNAVAILABLE: no stocks/TSTB/financial_data.yaml

### stocks/TSTB/derived.yaml (./pb get TSTB derived.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/derived.yaml

### stocks/TSTB/human_view.yaml (./pb get TSTB human_view.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/human_view.yaml

### stocks/TSTB/broker.yaml (./pb get TSTB broker.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/broker.yaml

### runs/2031-01-02/moat_review.md, section TSTB (pb run section runs/2031-01-02/moat_review.md TSTB)

> - Result: UNTESTABLE — no human view

### runs/2031-01-02/ceo_review.md (joined from ceo_review_part1.md), section TSTB (pb run section runs/2031-01-02/ceo_review.md TSTB)

- DATA UNAVAILABLE: runs/2031-01-02/ceo_review.md (joined from ceo_review_part1.md) has no "## TSTB" section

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
