package pbcli

// derive_flags_test.go - pb derive's currency, freshness, drawdown and data-quality flags on
// made-up names (TSTC, TSTD): a CAD price against a USD fair value, a newer dated note, a price
// older than the broker's file, monthly closes without returns.yaml, and vendor artefacts.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

const flagsFinancial = `as_of: "2030-03-01"
source: eulerpool
ticker: TSTC
isin: XX0000000001
currency: CAD
price_currency: CAD
identity: {name: Testco, country: CA, sector: Energy, industry: Oil & Gas}
price:
  current: 60
  price_as_of: "2030-02-10"
  monthly_closes: {"2029-01": 50, "2029-02": 80, "2029-03": 40, "2029-04": 70, "2029-05": 60}
ratios: {roic: 16.88, roe: 21.5, payout_ratio: 80}
ttm:
  period: TTM
  period_end: "2029-12-31"
  statements: {net_income: 100, eps_diluted: 4}
dividend_history:
  currency: USD
  ttm_per_share: 2.4
  payments_per_year: 4
  cagr_1y: 30
  cagr_3y: 5
  by_fy:
  - {fiscal_year: 2025, total: 2.0, count: 4, fully_paid: true}
  - {fiscal_year: 2026, total: 3.5, count: 5, fully_paid: true}
  - {fiscal_year: 2027, total: 2.1, count: 4, fully_paid: true}
  - {fiscal_year: 2028, total: 2.2, count: 4, fully_paid: true}
  - {fiscal_year: 2029, total: 2.4, count: 4, fully_paid: true}
shares:
  outstanding: 25
  share_count_trend:
  - {period: "2027", shares: 1100}
  - {period: "2028", shares: 1105}
  - {period: "2029", shares: 2210}
years:
- {period: "2028", fiscal_year: 2028, period_end: "2028-12-31", statements: {revenue: 1000, assets: 5000, total_debt: 800}}
- {period: "2029", fiscal_year: 2029, period_end: "2029-12-31", statements: {revenue: 1050, assets: 5200, total_debt: 2400}}
quarters:
- {period: Q4, period_end: "2029-12-31", statements: {op_income: 2039, net_income: 25}}
`

const flagsOther = `as_of: "2030-03-01"
source: eulerpool
ticker: TSTD
currency: USD
price_currency: USD
identity: {name: Testdrinks, country: US}
price: {current: 30, price_as_of: "2030-02-28"}
ratios: {roic: 16.88, roe: 30}
quarters:
- {period: Q4, period_end: "2030-01-02", statements: {op_income: 2039, net_income: 600}}
`

const flagsHumanView = `as_of: "2029-06-01"
source: Test Research
moat: Narrow
fair_value: 45
fair_value_currency: USD
fair_value_as_of: "2029-06-01"
commentary:
- {title: Analyst Note, date: "2029-05-01", text: "An older note with a fair value of $40."}
- {title: Results Update, date: "2030-01-20", text: "Strong quarter. We raise our fair value estimate from $45 to $50 per share. Margins held."}
`

const flagsBroker = `as_of: "2030-03-05"
source: Test Broker
instrument: {id: i-tstc, symbol: TSTC, name: Testco, exchange: XTEST, mic: XTST, currency: CAD, issue_type: COMMON, key: tstc}
company: {instrument_id: i-tstc, symbol: TSTC, name: Testco, issue_type: COMMON, ttm_dividend: 3.3, dividend_yield_pct: 5}
upcoming_events:
- {instrument_id: i-tstc, type: DIVIDEND, time: "2030-03-20", ex_date: "2030-03-20", amount: 0.6, currency: CAD}
- {instrument_id: i-other, type: DIVIDEND, time: "2030-03-21", ex_date: "2030-03-21", amount: 0.4, currency: USD}
`

const flagsMacro = `as_of: "2030-03-01"
source: eulerpool
countries: [CA, US]
fx:
- {pair: USD/XTS, rate: 4, as_of: "2030-02-28"}
- {pair: CAD/XTS, rate: 3, as_of: "2030-02-28"}
`

func flagsData(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	files := map[string]string{
		"stocks/TSTC/financial_data.yaml": flagsFinancial,
		"stocks/TSTC/human_view.yaml":     flagsHumanView,
		"stocks/TSTC/broker.yaml":         flagsBroker,
		"stocks/TSTD/financial_data.yaml": flagsOther,
		"macro.yaml":                      flagsMacro,
		"watchlist.yaml":                  "as_of: x\nsource: t\nitems:\n  - {ticker: TSTC, kind: stock}\n  - {ticker: TSTD, kind: stock}\n",
	}
	for p, body := range files {
		full := filepath.Join(data, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

func deriveFlags(t *testing.T, data string, args ...string) map[string]Derived {
	t.Helper()
	e := &env{data: data, out: &bytes.Buffer{}, now: func() time.Time { return time.Date(2030, 3, 10, 0, 0, 0, 0, time.UTC) }}
	c := deriveCmd(e)
	c.SetArgs(args)
	c.SetOut(&bytes.Buffer{})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	out := map[string]Derived{}
	for _, tk := range []string{"TSTC", "TSTD"} {
		p := filepath.Join(data, "stocks", tk, "derived.yaml")
		if _, err := os.Stat(p); err == nil {
			var d Derived
			readYAMLFile(t, p, &d)
			out[tk] = d
		}
	}
	return out
}

func gapWith(d Derived, parts ...string) string {
	for _, g := range d.DataGaps {
		all := true
		for _, p := range parts {
			all = all && strings.Contains(g, p)
		}
		if all {
			return g
		}
	}
	return ""
}

// B and C: the newest dated note's fair value, in the price's currency, with the FX source and age.
func TestDeriveFairValueInOneCurrencyAndFresh(t *testing.T) {
	d := deriveFlags(t, flagsData(t), "TSTC")["TSTC"]
	hv := d.HumanView
	if hv == nil {
		t.Fatal("no human_view")
	}
	if hv.FairValue != 50 || hv.FairValueCurrency != "USD" || hv.FairValueAsOf != "2030-01-20" || !strings.Contains(hv.FairValueSource, "commentary[title=Results Update] (2030-01-20), read from its text") {
		t.Errorf("fair value %+v", hv)
	}
	if len(hv.FairValueHistory) != 1 || hv.FairValueHistory[0].FairValue != 45 || hv.FairValueHistory[0].AsOf != "2029-06-01" {
		t.Errorf("history %+v", hv.FairValueHistory)
	}
	// 50 USD × 4 / 3 = 66.67 CAD; 60 / 66.67 = 0.9.
	if hv.FairValueInPriceCurrency == nil || *hv.FairValueInPriceCurrency != 66.67 || hv.PriceToFairValue == nil || *hv.PriceToFairValue != 0.9 {
		t.Errorf("conversion %v %v", hv.FairValueInPriceCurrency, hv.PriceToFairValue)
	}
	if !strings.Contains(hv.FXSource, "USD/XTS 4 as of 2030-02-28") || !strings.Contains(hv.FXSource, "CAD/XTS 3 as of 2030-02-28") || d.PriceCurrency != "CAD" {
		t.Errorf("fx source %q", hv.FXSource)
	}
	if hv.FairValueAgeDays == nil || *hv.FairValueAgeDays != 49 {
		t.Errorf("age %v", hv.FairValueAgeDays)
	}
	// The price (2030-02-10) is 23 days behind broker.yaml (2030-03-05), whose yield implies 66.
	s := d.StalePrice
	if d.PriceAsOf != "2030-02-10" || s == nil || s.DaysBehind != 23 || s.BrokerPrice == nil || *s.BrokerPrice != 66 || s.ChangePct == nil || *s.ChangePct != 10 {
		t.Fatalf("stale %+v", s)
	}
	if gapWith(d, "stale price", "2030-02-10", "2030-03-05", "66 CAD") == "" {
		t.Errorf("no stale-price line in %v", d.DataGaps)
	}
}

func TestFairValueInText(t *testing.T) {
	for _, c := range []struct {
		text, base, ccy string
		v               float64
		found, ok       bool
	}{
		{"We raise our fair value estimate to $90 from $85.", "USD", "USD", 90, true, true},
		{"Our fair value of CAD 72.50 stands.", "CAD", "CAD", 72.5, true, true},
		{"A $1,250 fair value estimate.", "USD", "USD", 1250, true, true},
		{"The fair value sits between $80 and $95.", "USD", "", 0, true, false},
		{"No figure here, fair value unchanged.", "USD", "", 0, false, false},
		{"Revenue rose to $90 million.", "USD", "", 0, false, false},
	} {
		v, ccy, found, ok := fairValueInText(c.text, c.base)
		if v != c.v || ccy != c.ccy || found != c.found || ok != c.ok {
			t.Errorf("%q: %v %q %v %v", c.text, v, ccy, found, ok)
		}
	}
}

// D: without returns.yaml the drawdown comes from price.monthly_closes, with its months.
func TestDeriveDrawdownFromMonthlyCloses(t *testing.T) {
	d := deriveFlags(t, flagsData(t), "TSTC")["TSTC"]
	if d.MaxDrawdownPct == nil || *d.MaxDrawdownPct != -50 || d.MaxDrawdownFrom != "2029-02" || d.MaxDrawdownTo != "2029-03" ||
		!strings.HasPrefix(d.MaxDrawdownSource, "financial_data.yaml: price.monthly_closes, 5 month-end closes 2029-01 to 2029-05") {
		t.Errorf("drawdown %v %s %s %q", d.MaxDrawdownPct, d.MaxDrawdownFrom, d.MaxDrawdownTo, d.MaxDrawdownSource)
	}
	// 80 to 40 is a halving in one month: maybe an unadjusted split.
	if gapWith(d, "data quality", "1/2 in 2029-03") == "" {
		t.Errorf("no split-like fall line: %v", d.DataGaps)
	}
	// returns.yaml wins when present.
	data := flagsData(t)
	os.WriteFile(filepath.Join(data, "stocks", "TSTC", "returns.yaml"), []byte("as_of: \"2030-03-01\"\nmax_drawdown_pct: -61.2\nmax_drawdown_from: \"2020-01\"\nmax_drawdown_to: \"2020-03\"\nprice_cagr_pct: {}\ntotal_return_pct: {}\ndividend_growth_pct: {}\n"), 0o644)
	d = deriveFlags(t, data, "TSTC")["TSTC"]
	if d.MaxDrawdownPct == nil || *d.MaxDrawdownPct != -61.2 || d.MaxDrawdownFrom != "2020-01" || !strings.HasPrefix(d.MaxDrawdownSource, "returns.yaml") {
		t.Errorf("returns.yaml drawdown %v %q", d.MaxDrawdownPct, d.MaxDrawdownSource)
	}
}

// F: the per-name and cross-name data-quality lines.
func TestDeriveDataQualityFlags(t *testing.T) {
	ds := deriveFlags(t, flagsData(t), "--watchlist")
	c, o := ds["TSTC"], ds["TSTD"]
	for _, want := range [][]string{
		{"share_count_trend", "1105 m (2028) to 2210 m (2029), ×2", "not a dilution"},
		{"dividend_growth_pct.3y (5%) starts at a one-off year", "FY2026's 3.5 against FY2025's 2 and FY2027's 2.1"},
		{"total_debt 2400 is 3.0× FY2028's 800"},
		{"dividend_currency CAD from broker.yaml: upcoming_events 2030-03-20", "says USD"},
		{"ratios.roic 16.88 is also TSTD's"},
		{"quarters 2029-12-31 op_income 2039 is also TSTD's"},
	} {
		if gapWith(c, want...) == "" {
			t.Errorf("TSTC lacks %q in\n%s", want, strings.Join(c.DataGaps, "\n"))
		}
	}
	if c.DividendCurrency != "CAD" {
		t.Errorf("dividend_currency %q, want the broker's declared CAD", c.DividendCurrency)
	}
	if gapWith(o, "ratios.roic 16.88 is also TSTC's") == "" || gapWith(o, "ratios.roe") != "" {
		t.Errorf("TSTD %v", o.DataGaps)
	}
	// One name alone still compares against the watchlist's stored dossiers.
	one := deriveFlags(t, flagsData(t), "TSTD")["TSTD"]
	if gapWith(one, "ratios.roic 16.88 is also TSTC's") == "" {
		t.Errorf("single-name derive: %v", one.DataGaps)
	}
}

func TestPayoutDisagrees(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	var d eulerpool.Dossier
	d.Currency = "XTS"
	d.Dividends = &eulerpool.DividendHistory{Currency: "XTS", TTMPerShare: f(1.94)}
	d.TTM = &eulerpool.Period{Statements: eulerpool.Statements{EPSDiluted: f(3.08)}}
	if g := payoutDisagrees(d, Derived{PayoutPct: f(77)}); !strings.Contains(g, "payout_pct 77% (dividends paid over net income") || !strings.Contains(g, "against 63.0% per share") {
		t.Errorf("%q", g)
	}
	if g := payoutDisagrees(d, Derived{PayoutPct: f(66)}); g != "" {
		t.Errorf("within 10 pp: %q", g)
	}
	d.Dividends.Currency = "USD"
	if g := payoutDisagrees(d, Derived{PayoutPct: f(77)}); g != "" {
		t.Errorf("two currencies: %q", g)
	}
}

// The broker's yield-implied price is not used when its dividend is declared in another currency
// than the line's (the ratio would mix two currencies); both dates are still shown.
func TestStalePriceWithoutAMixedCurrencyPrice(t *testing.T) {
	data := flagsData(t)
	b := strings.Replace(flagsBroker, "mic: XTST, currency: CAD", "mic: XTST, currency: USD", 1)
	os.WriteFile(filepath.Join(data, "stocks", "TSTC", "broker.yaml"), []byte(b), 0o644)
	s := deriveFlags(t, data, "TSTC")["TSTC"].StalePrice
	if s == nil || s.BrokerPrice != nil || s.ChangePct != nil || s.PriceAsOf != "2030-02-10" || s.BrokerAsOf != "2030-03-05" {
		t.Errorf("%+v", s)
	}
}
