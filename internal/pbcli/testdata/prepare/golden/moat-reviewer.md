# Prepared inputs: moat-reviewer, run 2031-01-02, part 2

Written by `pb run prepare --run 2031-01-02 --agent moat-reviewer --tickers TSTF,TSTB,TSTA --part 2`. Read this file first: it holds the routine reads of your Inputs section for these names, in watchlist order. Every block names the file and field, or the command, it was read from: cite that source, never this file. DATA UNAVAILABLE marks an input that is missing. Long text, long lists and long sections are cut, and each cut names the command that prints the rest. The read-only helpers stay for anything not here and for checking a figure.

Names: TSTA (stock), TSTB (stock)
Out of scope (funds, nothing for this agent to test): TSTF

## TSTA — Testco (stock)

### stocks/TSTA/human_view.yaml (./pb get TSTA human_view.yaml)

```yaml
as_of: "2030-11-30"
source: test research
covered: true
rating: 4 stars
moat: Wide
moat_trend: Stable
uncertainty: Low
fair_value: 60
fair_value_currency: XTS
fair_value_as_of: "2030-11-30"
capital_allocation: Exemplary
bull_case:
- Invented pricing power holds.
bear_case:
- Made-up sugar taxes spread.
commentary.*.title:
- Economic Moat
- Capital Allocation
commentary.*.date:
- "2030-11-30"
- "2030-11-30"
commentary[title=Economic Moat].text:
- Testco's moat rests on made-up switching costs in its invented test market. Testco's
  moat rests on made-up switching costs in its invented test market. Testco's moat
  rests on made-up switching costs in its invented test market. Testco's moat rests
  on made-up switching costs in its invented test market. Testco's moat rests on made-up
  switching costs in its invented test market. Testco's moat rests on made-up switching
  costs in its invented test market. Testco's moat rests on made-up switching costs
  in its invented test market. Testco's moat rests on made-up switching costs in its
  invented test market. Testco's moat rests on made-up switching costs in its invented
  test market. Testco's moat rests on made-up switching costs in its invented test
  market. Testco's moat rests on made-up switching costs in its invented test market.
  Testco's moat rests on made-up switching costs in its invented test market. Testco's
  moat rests on made-up switching costs in its invented test market. Testco's moat
  rests on made-up switching costs in its invented test market. Testco's moat rests
  on made-up switching costs in its invented test market. Testco's moat rests on made-up
  switching costs in its invented test market. Testco's moat rests on made-up switching
  costs in its invented test market. Testco's moat rests on made-up switching costs
  in its invented test market. Testco's moat rests on made-up switching costs in its
  invented test market. Testco's moat rests on made-up switching costs in its invented
  test market. Testco's moat rests on made-up switching costs in its invented test
  market. Testco's moat rests on made-up switching costs in its invented test market.
  Testco's moat rests on made-up switching costs in its invented test market. Testco's
  moat rests on made-up switching costs in its invented test market. Testco's moat
  rests on made-up switching costs in its invented test market.
```
- DATA UNAVAILABLE (not in stocks/TSTA/human_view.yaml): moat_trend_note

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

### stocks/TSTA/financial_data.yaml (./pb get TSTA financial_data.yaml)

```yaml
as_of: "2030-12-20"
identity.industry: Test Beverages
identity.description: Testco makes invented drinks for the tests.
ratios:
  gross_margin: 60.2
  op_margin: 28.1
  roic: 14.5
ttm.period_end: "2030-09-30"
years.-5:.fiscal_year:
- 2027
- 2028
- 2029
years.-5:.statements.gross_profit:
- 540
- 570
- 600
years.-5:.statements.net_income:
- 170
- 180
- 195
data_gaps:
- 'analyst: estimates froze in 2030-03'
```
- DATA UNAVAILABLE (not in stocks/TSTA/financial_data.yaml): quarters.-4:.period_end, quarters.-4:.statements.op_income

### stocks/TSTA/derived.yaml (./pb get TSTA derived.yaml)

```yaml
industry: Test Beverages
country: ZZ
rules.group: GOAT
rules.cap_band: large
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
- DATA UNAVAILABLE (not in stocks/TSTA/derived.yaml): ttm_used, data_gaps

### stocks/TSTA/broker.yaml (./pb get TSTA broker.yaml)

```yaml
company.sector: Consumer Staples
company.rating_mean: 1.9
company.target_mean: 58
```
- DATA UNAVAILABLE (not in stocks/TSTA/broker.yaml): company.rating_date, company.target_low, company.target_high, company.target_analysts

### stocks/TSTA/edgar.yaml (./pb get TSTA edgar.yaml)

```yaml
filings[form=10-K].filed:
- "2030-02-20"
filings[form=10-K].url:
- https://filings.example/tsta-10k.htm
```

### runs/2031-01-02/screen_notes.md, rows for TSTA

| TSTA | invented thesis |


## TSTB — Bareco (stock)

### stocks/TSTB/human_view.yaml (./pb get TSTB human_view.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/human_view.yaml

### pb facts TSTB --md

##### TSTB

DATA UNAVAILABLE: no stocks/TSTB/financial_data.yaml

### stocks/TSTB/financial_data.yaml (./pb get TSTB financial_data.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/financial_data.yaml

### stocks/TSTB/derived.yaml (./pb get TSTB derived.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/derived.yaml

### stocks/TSTB/broker.yaml (./pb get TSTB broker.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/broker.yaml

### stocks/TSTB/edgar.yaml (./pb get TSTB edgar.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/edgar.yaml

### runs/2031-01-02/screen_notes.md, rows for TSTB

- DATA UNAVAILABLE: runs/2031-01-02/screen_notes.md names TSTB in no section or table row
