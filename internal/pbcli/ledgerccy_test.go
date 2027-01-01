package pbcli

// ledgerccy_test.go - a stored dividend ledger in euro under a dollar label, on made-up names: pb derive
// finds its currency in a second source and sets the yield at macro.yaml's rates, and every command that
// reads the file agrees. A right label, an ADR's included, keeps its figures.

import (
	"bytes"
	"cmp"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ledgerFile is a dollar reporter at 50 dollars paying 0.50 a quarter, 4.00% of the price if both were
// dollars; label is the currency the file states for the ledger.
func ledgerFile(label string) string {
	return fmt.Sprintf(`as_of: "2030-03-01"
source: eulerpool
ticker: TST.PA
currency: USD
price_currency: USD
identity: {name: Test Oil, country: TL}
price: {current: 50, price_as_of: "2030-02-28"}
ratios: {pe: 10, dividend_yield: 4, pegy: 0.91}
analyst: {estimates: [{fiscal_year: 2030, eps: 5.35}]}
years:
- {period: FY, fiscal_year: 2029, period_end: "2029-12-31", statements: {eps_diluted: 5}}
dividend_history:
  currency: %s
  ttm_per_share: 2
  yield: 4
  cagr_5y: 3
  by_fy:
  - {fiscal_year: 2028, total: 1.9, count: 4, fully_paid: true}
  - {fiscal_year: 2029, total: 2, count: 4, fully_paid: true}
  payments:
  - {ex_date: "2029-05-10", dps: 0.5}
  - {ex_date: "2029-08-10", dps: 0.5}
  - {ex_date: "2029-11-10", dps: 0.5}
  - {ex_date: "2030-02-10", dps: 0.5}
`, label)
}

// paid is a broker file with the last three payments, the ex-dates a day off, in the currency.
func paid(ccy string, each float64) string {
	s := "as_of: \"2030-03-05\"\nsource: Test Broker\ninstrument: {id: i-tstc, symbol: TSTC, name: Test Oil, mic: XTST, currency: EUR, issue_type: COMMON, key: tstc}\n" +
		"dividend_payments:\n  source: Test Broker\n  as_of: \"2030-03-05\"\n  payments:\n"
	for _, day := range []string{"2029-08-11", "2029-11-11", "2030-02-11"} {
		s += fmt.Sprintf("  - {ex_date: %q, per_share: %v, currency: %s}\n", day, each, ccy)
	}
	return s
}

const (
	euroRates = "as_of: \"2030-03-01\"\nsource: test\nfx:\n- {pair: EUR/XTS, rate: 5, as_of: \"2030-02-27\"}\n- {pair: USD/XTS, rate: 4, as_of: \"2030-02-28\"}\n- {pair: GBP/XTS, rate: 4.04, as_of: \"2030-02-28\"}\n"
	secFacts  = "as_of: \"2030-03-01\"\nsource: test\nannual:\n- {period_end: \"2029-12-31\", fiscal_year: 2029, currency: USD, dps: %v, dps_currency: %s}\n"
)

func ledgerData(t *testing.T, label string, more map[string]string) string {
	t.Helper()
	data := t.TempDir()
	files := map[string]string{"stocks/TSTC/financial_data.yaml": ledgerFile(label), "macro.yaml": euroRates}
	for k, v := range more {
		files[k] = v
	}
	writeData(t, data, files)
	return data
}

func TestDeriveYieldInOneCurrency(t *testing.T) {
	const broker, sec = "stocks/TSTC/broker.yaml", "stocks/TSTC/edgar_facts.yaml"
	for _, tc := range []struct {
		name, label string
		more        map[string]string
		yield, pegy string // 2 EUR × 5/4 = 2.50 USD, 5% of 50; PEGY = 10 / (7 + yield)
		ccy, gap    string // the declared currency, and the data gap
	}{
		{"the broker states the same amounts in euro", "USD", map[string]string{broker: paid("EUR", 0.503)}, "5", "0.83", "EUR", "3 of its payments match broker.yaml dividend_payments in EUR (median ratio 0.994)"},
		{"the SEC states the same year in euro", "USD", map[string]string{sec: fmt.Sprintf(secFacts, 2.01, "EUR")}, "5", "0.83", "EUR", "its total of fiscal year 2029 matches edgar_facts.yaml annual dps in EUR"},
		{"a file that states the ledger's euro", "EUR", nil, "5", "0.83", "EUR", ""},
		// A right label keeps its figures: nothing else known, a broker that pays another currency's
		// equivalent, one that pays the same dollars, and two currencies too close to tell apart.
		{"no second source", "USD", nil, "4", "0.91", "USD", ""},
		{"the broker pays the dollars out in euro", "USD", map[string]string{broker: paid("EUR", 0.4)}, "4", "0.91", "EUR", ""},
		{"an ADR in dollars", "USD", map[string]string{broker: paid("USD", 0.5), sec: fmt.Sprintf(secFacts, 2, "EUR")}, "4", "0.91", "USD", ""},
		{"pounds and dollars at par", "USD", map[string]string{broker: paid("GBP", 0.5)}, "4", "0.91", "GBP", ""},
	} {
		data := ledgerData(t, tc.label, tc.more)
		file := filepath.Join(data, "stocks", "TSTC", "financial_data.yaml")
		raw := readStr(t, file)
		d := deriveFlags(t, data, "TSTC")["TSTC"]
		if y, p := fmtNum(d.YieldPct, ""), fmtNum(d.PEGY, ""); strings.TrimSpace(y) != tc.yield || strings.TrimSpace(p) != tc.pegy || cmp.Or(d.DividendCurrencyDeclared, d.DividendCurrency) != tc.ccy {
			t.Errorf("%s: yield %s, PEGY %s, %s; want %s %s %s", tc.name, y, p, cmp.Or(d.DividendCurrencyDeclared, d.DividendCurrency), tc.yield, tc.pegy, tc.ccy)
		}
		if got := gapWith(d, "the dividend ledger is in EUR, not the USD"); (got == "") != (tc.gap == "") || !strings.Contains(got, tc.gap) {
			t.Errorf("%s: gap %q, want %q", tc.name, got, tc.gap)
		}
		if converted := tc.yield == "5"; converted != (d.YieldFXNote == "trailing dividend 2 EUR = 2.5 USD at EUR/XTS 5 and USD/XTS 4 (data/macro.yaml)") ||
			converted != (d.YieldFXSource == "data/macro.yaml fx: EUR/XTS 5 as of 2030-02-27, USD/XTS 4 as of 2030-02-28") {
			t.Errorf("%s: %q %q", tc.name, d.YieldFXNote, d.YieldFXSource)
		}
		if readStr(t, file) != raw {
			t.Errorf("%s: pb derive changed financial_data.yaml", tc.name)
		}
	}
}

func TestDeriveWithoutARateHasNoYield(t *testing.T) {
	for _, label := range []string{"USD", "EUR"} {
		data := ledgerData(t, label, map[string]string{"stocks/TSTC/broker.yaml": paid("EUR", 0.5), "macro.yaml": "as_of: \"2030-03-01\"\nsource: test\nfx:\n- {pair: USD/XTS, rate: 4}\n"})
		d := deriveFlags(t, data, "TSTC")["TSTC"]
		const why = "the dividend is in EUR, the price in USD: no EUR/XTS or USD/XTS rate in data/macro.yaml"
		if d.YieldPct != nil || d.PEGY != nil || d.Rules.NetYieldPct != nil || d.YoCPath != nil || d.YieldFXNote != "" ||
			!strings.HasPrefix(d.NA["yield_pct"], why) || gapWith(d, "no yield: "+why) == "" {
			t.Errorf("%s: %v %v %v %q", label, d.YieldPct, d.PEGY, d.NA, d.DataGaps)
		}
		// It pays one: a missing growth window is not "no dividend".
		if d.DividendGrowth["5y"] == nil || d.NA["dividend_growth_pct.10y"] == "no dividend" {
			t.Errorf("%s: %v %v", label, d.DividendGrowth, d.NA)
		}
	}
}

// Every reader of the stored file sees the ledger's own currency.
func TestReadersOfAMislabelledLedger(t *testing.T) {
	data := ledgerData(t, "USD", map[string]string{"stocks/TSTC/broker.yaml": paid("EUR", 0.5),
		"watchlist.yaml": "as_of: x\nsource: t\nitems:\n  - {ticker: TSTC, kind: stock}\n"})
	e := &env{data: data, out: &bytes.Buffer{}, now: func() time.Time { return time.Date(2030, 3, 10, 0, 0, 0, 0, time.UTC) }}
	// Without derived.yaml the file's own yield, struck on dollars, is not the one stated.
	o := impliedRun(t, data, "TSTC").Names[0]
	if o.Inputs["ttm_dps"].Currency != "EUR" || o.Inputs["gross_yield_pct"] == nil || o.Inputs["gross_yield_pct"].Value != 5 {
		t.Errorf("implied: %+v", o.Inputs)
	}
	deriveFlags(t, data, "TSTC")
	s, err := e.scenarioStart("TSTC")
	if err != nil || s.DPS.Value != 2.5 || s.DPS.Currency != "USD" || !strings.Contains(strings.Join(s.Gaps, "\n"), "dividend_history is in EUR, the price in USD") {
		t.Errorf("scenario: %v %+v %q", err, s.DPS, s.Gaps)
	}
	if b := e.snapshotName("TSTC", kindStock); b.DividendCurrency != "EUR" {
		t.Errorf("run review now: %+v", b)
	}
	if b := e.thenFromHistory("TSTC", "stocks", "2030-03-01"); b.DividendCurrency != "EUR" {
		t.Errorf("run review then: %+v", b)
	}
	if out := run(t, data, "get", "TSTC", "--merged", "dividend_history.currency"); !strings.Contains(out, "EUR") || strings.Contains(out, "USD") {
		t.Errorf("merged: %s", out)
	}
}

func TestPrepareLeavesOutAYieldAcrossTwoCurrencies(t *testing.T) {
	data := prepareData(t)
	prepared := func() string {
		run(t, data, "run", "prepare", "--run", "2031-01-02", "--agent", "scenario-analyst", "--tickers", "TSTA")
		return readStr(t, filepath.Join(data, "runs", "2031-01-02", "prepared", "scenario-analyst.md"))
	}
	seed(t, data, "stocks/TSTA/financial_data.yaml", ledgerFile("USD"))
	seed(t, data, "stocks/TSTA/broker.yaml", paid("EUR", 0.5))
	const note = "the dividend ledger's amounts are in EUR, not the file's currency"
	if s := prepared(); !strings.Contains(s, note) || strings.Contains(s, "dividend_history.yield: 4") || strings.Contains(s, "dividend_yield: 4") || strings.Contains(s, "pegy: 0.91") ||
		!strings.Contains(s, "dividend_history.ttm_per_share: 2") || !strings.Contains(s, "pe: 10") {
		t.Errorf("%s", s)
	}
	seed(t, data, "stocks/TSTA/broker.yaml", paid("USD", 0.5))
	if s := prepared(); strings.Contains(s, note) || !strings.Contains(s, "dividend_history.yield: 4") || !strings.Contains(s, "dividend_yield: 4") {
		t.Errorf("%s", s)
	}
}
