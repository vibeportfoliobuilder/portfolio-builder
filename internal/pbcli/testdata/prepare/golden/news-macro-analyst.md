# Prepared inputs: news-macro-analyst, run 2031-01-02, part 2

Written by `pb run prepare --run 2031-01-02 --agent news-macro-analyst --tickers TSTF,TSTB,TSTA --part 2`. Read this file first: it holds the routine reads of your Inputs section for these names, in watchlist order. Every block names the file and field, or the command, it was read from: cite that source, never this file. DATA UNAVAILABLE marks an input that is missing. Long text, long lists and long sections are cut, and each cut names the command that prints the rest. The read-only helpers stay for anything not here and for checking a figure.

Names: TSTA (stock), TSTB (stock), TSTF (etf)

## Shared inputs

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
- DATA UNAVAILABLE (not in macro.yaml): us_rates, cpi, calendar, country_risk


## TSTA — Testco (stock)

### pb news list TSTA --dedupe --md

##### TSTA: 2 of 3 items in stocks/TSTA/news.yaml
Left out: 1 noise: listicle.
n3 2030-12-10 Wire One: Testco names new CFO
n2 2030-12-01 Wire Two: Testco raises quarterly dividend to XTS 0.55

### stocks/TSTA/broker.yaml (./pb get TSTA broker.yaml)

```yaml
upcoming_events:
- instrument_id: "1"
  recent_surprises:
  - fiscal_period: Q3
    fiscal_year: 2030
    pct: 1.5
    result: beat
  reporting_hour: BMO
  time: "2031-01-20T13:00:00Z"
  type: EARNINGS
```

### Red flags of pb edgar TSTA --md (from stocks/TSTA/edgar.yaml; no network)

##### Red flags: TSTA

- 8-K filed 2030-08-01, 0000000001-30-000003: Item 5.02 departure or appointment of a director or officer. https://filings.example/tsta-8k.htm

### stocks/TSTA/derived.yaml (./pb get TSTA derived.yaml)

```yaml
industry: Test Beverages
country: ZZ
rules.withholding:
  country: ZZ
  rate_pct: 10
  tier: A
rules.safe_dividend: pass
```
- DATA UNAVAILABLE (not in stocks/TSTA/derived.yaml): sector

### stocks/TSTA/human_view.yaml (./pb get TSTA human_view.yaml)

```yaml
as_of: "2030-11-30"
bear_case:
- Made-up sugar taxes spread.
```

### runs/2031-01-02/moat_review.md, section TSTA, its "What would change…" block (pb run section runs/2031-01-02/moat_review.md TSTA)

> ### What would change my mind
> A made-up price war.

### runs/2031-01-02/ceo_review.md (joined from ceo_review_part1.md), section TSTA, its "What would change…" block (pb run section runs/2031-01-02/ceo_review.md TSTA)

> ### What would change my mind
> The new CFO cuts the dividend.

### runs/2030-12-01/verdicts.md, section TSTA, its "What would change…" block (pb run section runs/2030-12-01/verdicts.md TSTA)

> ### What would change the verdict
> A dividend cut.

### runs/2031-01-02/screen_notes.md, rows for TSTA

| TSTA | invented thesis |


## TSTB — Bareco (stock)

### pb news list TSTB --dedupe --md

##### TSTB: 0 of 0 items in stocks/TSTB/news.yaml
No saved headlines: the news is DATA UNAVAILABLE until a sync or pb news search saves some.

### stocks/TSTB/broker.yaml (./pb get TSTB broker.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/broker.yaml

### Red flags of pb edgar TSTB --md (from stocks/TSTB/edgar.yaml; no network)

- DATA UNAVAILABLE: no stocks/TSTB/edgar.yaml (not a US filer, or pb edgar TSTB not run)

### stocks/TSTB/derived.yaml (./pb get TSTB derived.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/derived.yaml

### stocks/TSTB/human_view.yaml (./pb get TSTB human_view.yaml)

- DATA UNAVAILABLE: no stocks/TSTB/human_view.yaml

### runs/2031-01-02/moat_review.md, section TSTB (pb run section runs/2031-01-02/moat_review.md TSTB)

- DATA UNAVAILABLE: the TSTB section of runs/2031-01-02/moat_review.md has no "What would change…" block

### runs/2031-01-02/ceo_review.md (joined from ceo_review_part1.md), section TSTB (pb run section runs/2031-01-02/ceo_review.md TSTB)

- DATA UNAVAILABLE: runs/2031-01-02/ceo_review.md (joined from ceo_review_part1.md) has no "## TSTB" section

### runs/2030-12-01/verdicts.md, section TSTB (pb run section runs/2030-12-01/verdicts.md TSTB)

- DATA UNAVAILABLE: runs/2030-12-01/verdicts.md has no "## TSTB" section

### runs/2031-01-02/screen_notes.md, rows for TSTB

- DATA UNAVAILABLE: runs/2031-01-02/screen_notes.md names TSTB in no section or table row


## TSTF — Test Income Fund (etf)

### pb news list TSTF --dedupe --md

##### TSTF: 0 of 0 items in etfs/TSTF/news.yaml
No saved headlines: the news is DATA UNAVAILABLE until a sync or pb news search saves some.

### etfs/TSTF/broker.yaml (./pb get TSTF broker.yaml)

```yaml
fund.distribution_policy: DISTRIBUTING
fund.dividend_currency: XTS
fund.top_holdings:
- name: Testco
  pct: 4.1
```
- DATA UNAVAILABLE (not in etfs/TSTF/broker.yaml): upcoming_events, fund.domicile, fund.countries

### runs/2030-12-01/verdicts.md, section TSTF, its "What would change…" block (pb run section runs/2030-12-01/verdicts.md TSTF)

> ### What would change the verdict
> A yield under 3%.
