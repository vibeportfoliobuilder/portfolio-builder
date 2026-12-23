# Prepared inputs: ceo-filter, run 2031-01-02, part 2

Written by `pb run prepare --run 2031-01-02 --agent ceo-filter --tickers TSTF,TSTB,TSTA --part 2`. Read this file first: it holds the routine reads of your Inputs section for these names, in watchlist order. Every block names the file and field, or the command, it was read from: cite that source, never this file. DATA UNAVAILABLE marks an input that is missing. Long text, long lists and long sections are cut, and each cut names the command that prints the rest. The read-only helpers stay for anything not here and for checking a figure.

Names: TSTA (stock), TSTB (stock)
Out of scope (funds, nothing for this agent to test): TSTF

## Shared inputs

### runs/2031-01-02/moat_review.md, ## Summary (pb run section runs/2031-01-02/moat_review.md --summary)

> ## Summary
> | Ticker | Name | Result | Confidence |
> |---|---|---|---|
> | TSTA | Testco | CONSISTENT | High |
> | TSTB | Bareco | UNTESTABLE | Low |
>
> Out of scope: TSTF


## TSTA — Testco (stock)

### pb edgar TSTA --md (as it prints stocks/TSTA/edgar.yaml; no network)

##### Red flags: TSTA

- 8-K filed 2030-08-01, 0000000001-30-000003: Item 5.02 departure or appointment of a director or officer. https://filings.example/tsta-8k.htm

##### Filings: TSTA, Testco (CIK 1), as of 2030-12-20

| Form | Filed | Period | Items | Flags | Accession | URL |
|---|---|---|---|---|---|---|
| 10-K | 2030-02-20 | 2029-12-31 | – | – | 0000000001-30-000001 | https://filings.example/tsta-10k.htm |
| DEF 14A | 2030-03-15 | – | – | – | 0000000001-30-000002 | https://filings.example/tsta-def14a.htm |
| 8-K | 2030-08-01 | – | 5.02 | 5.02 | 0000000001-30-000003 | https://filings.example/tsta-8k.htm |

### stocks/TSTA/human_view.yaml (./pb get TSTA human_view.yaml)

```yaml
as_of: "2030-11-30"
capital_allocation: Exemplary
commentary[title=Capital Allocation].text:
- Testco returns its invented cash through dividends.
bull_case:
- Invented pricing power holds.
bear_case:
- Made-up sugar taxes spread.
```
- DATA UNAVAILABLE (not in stocks/TSTA/human_view.yaml): commentary[title=Financial Health].text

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
insider_transactions:
  buys_12m: 1
  sells_12m: 2
  source: test
shares.outstanding: 98
shares.share_count_trend:
- period: "2028"
  shares: 99
- period: "2029"
  shares: 98
years.-5:.fiscal_year:
- 2027
- 2028
- 2029
years.-5:.statements.stock_issued_net:
- -10
- -12
- -15
years.-5:.statements.dividends_paid:
- -120
- -125
- -130
ratios.roic: 14.5
data_gaps:
- 'analyst: estimates froze in 2030-03'
```
- DATA UNAVAILABLE (not in stocks/TSTA/financial_data.yaml): shares.top_holders, ratios.roe

### stocks/TSTA/broker.yaml (./pb get TSTA broker.yaml)

```yaml
upcoming_events[type=EARNINGS]:
- instrument_id: "1"
  recent_surprises:
  - fiscal_period: Q3
    fiscal_year: 2030
    pct: 1.5
    result: beat
  reporting_hour: BMO
  time: "2031-01-20T13:00:00Z"
  type: EARNINGS
company.eps:
- actual: 1.95
  estimate: 1.9
  fiscal_year: 2029
  period: FY
  surprise_pct: 2.6
```
- DATA UNAVAILABLE (not in stocks/TSTA/broker.yaml): earnings_call

### stocks/TSTA/derived.yaml (./pb get TSTA derived.yaml)

```yaml
broker_consensus:
  buy: 10
  eps_beats_last_4y: 3
  eps_years_compared: 4
  hold: 5
  rating_mean: 1.9
  sell: 1
  target_mean: 58
```
- DATA UNAVAILABLE (not in stocks/TSTA/derived.yaml): data_gaps

### stocks/TSTA/earnings_call.txt

- DATA UNAVAILABLE: no stocks/TSTA/earnings_call.txt (run ./pb calltext TSTA once; with no deck, no call was saved).

### pb news list TSTA --dedupe --md, the headlines naming management or the board

##### TSTA: 1 of 3 items in stocks/TSTA/news.yaml
Left out: 1 noise: listicle.
n3 2030-12-10 Wire One: Testco names new CFO

### runs/2031-01-02/screen_notes.md, rows for TSTA

| TSTA | invented thesis |


## TSTB — Bareco (stock)

### pb edgar TSTB --md (as it prints stocks/TSTB/edgar.yaml; no network)

- DATA UNAVAILABLE: no stocks/TSTB/edgar.yaml (not a US filer, or pb edgar TSTB not run)

### stocks/TSTB/human_view.yaml (./pb get TSTB human_view.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/human_view.yaml

### pb facts TSTB --md

##### TSTB

DATA UNAVAILABLE: no stocks/TSTB/financial_data.yaml

### stocks/TSTB/financial_data.yaml (./pb get TSTB financial_data.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/financial_data.yaml

### stocks/TSTB/broker.yaml (./pb get TSTB broker.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/broker.yaml

### stocks/TSTB/derived.yaml (./pb get TSTB derived.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/derived.yaml

### stocks/TSTB/earnings_call.txt

- DATA UNAVAILABLE: no stocks/TSTB/earnings_call.txt (run ./pb calltext TSTB once; with no deck, no call was saved).

### pb news list TSTB --dedupe --md, the headlines naming management or the board

##### TSTB: 0 of 0 items in stocks/TSTB/news.yaml
No saved headlines: the news is DATA UNAVAILABLE until a sync or pb news search saves some.

### runs/2031-01-02/screen_notes.md, rows for TSTB

- DATA UNAVAILABLE: runs/2031-01-02/screen_notes.md names TSTB in no section or table row
