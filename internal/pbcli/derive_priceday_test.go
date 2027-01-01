package pbcli

// derive_priceday_test.go - a stored file that counts a dividend not paid by the price's day, on made-up
// names: derive, the veto, the facts, the report, the review and an agent's prepared inputs all leave it
// out of what was paid, and none shows a payment as declared that no source calls so.

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
)

// lateFile is a payer at 50 on 2030-02-01 whose file counts the payment of 2030-02-10 (next, with status).
func lateFile(next float64) string {
	return fmt.Sprintf(`as_of: "2030-02-02"
source: eulerpool
ticker: TSTC
isin: XX0000000001
currency: USD
price_currency: USD
identity: {name: Test Works, country: TL}
price: {current: 50, price_as_of: "2030-02-01"}
ratios: {pe: 10, dividend_yield: 4.4}
years:
- {period: FY, fiscal_year: 2029, period_end: "2029-12-31", statements: {eps_diluted: 5}}
dividend_history:
  currency: USD
  payments_per_year: 4
  ttm_per_share: %g
  yield: 4.4
  payment_years: 3
  no_cut_years: 2
  increase_streak_years: 2
  cagr_1y: 10
  last_ex_date: "2030-02-10"
  by_fy:
  - {fiscal_year: 2027, total: 1.6, count: 4, fully_paid: true}
  - {fiscal_year: 2028, total: 2, count: 4, fully_paid: true}
  - {fiscal_year: 2029, total: %g, count: 4, fully_paid: true}
  payments:
  - {ex_date: "2028-05-10", dps: 0.5}
  - {ex_date: "2028-08-10", dps: 0.5}
  - {ex_date: "2028-11-10", dps: 0.5}
  - {ex_date: "2029-02-12", dps: 0.5}
  - {ex_date: "2029-05-10", dps: 0.5}
  - {ex_date: "2029-08-10", dps: 0.5}
  - {ex_date: "2029-11-10", dps: 0.5}
  - {ex_date: "2030-02-10", dps: %g}
`, 1.5+next, 1.5+next, next)
}

func TestDeriveCountsOnlyWhatWasPaid(t *testing.T) {
	data := ledgerData(t, "USD", map[string]string{"stocks/TSTC/financial_data.yaml": lateFile(0.7)})
	d := deriveFlags(t, data, "TSTC")["TSTC"]
	if fmtNum(d.YieldPct, "") != fmtNum(ptr(4.0), "") || d.TTMDividendUsed == nil || *d.TTMDividendUsed.PerShare != 2 || d.TTMDividendUsed.Payments != 4 || d.TTMDividendUsed.LastEx != "2029-11-10" {
		t.Errorf("yield %v, used %+v", fmtNum(d.YieldPct, ""), d.TTMDividendUsed)
	}
	if len(d.UpcomingDividends) != 1 || d.UpcomingDividends[0] != (UpcomingDividend{ExDate: "2030-02-10", PerShare: 0.7, Currency: "USD", Status: "not stated"}) {
		t.Errorf("upcoming %+v", d.UpcomingDividends)
	}
	// 2029 is its own four payments, 2.0: no growth over 2028, where the file says 10%.
	if g := d.DividendGrowth["1y"]; g == nil || *g != 0 {
		t.Errorf("growth %v", d.DividendGrowth)
	}
	// A file that ends at the price's day gets none of the three fields.
	d = deriveFlags(t, ledgerData(t, "USD", nil), "TSTC")["TSTC"]
	if d.TTMDividendUsed != nil || d.UpcomingDividends != nil || d.YieldCurrencyNote != "" {
		t.Errorf("%+v %+v %q", d.TTMDividendUsed, d.UpcomingDividends, d.YieldCurrencyNote)
	}
}

func TestUpcomingDividendsKeepTheirStatus(t *testing.T) {
	file := strings.Replace(lateFile(0.7), "  payments:\n", `  upcoming:
  - {ex_date: "2030-05-10", dps: 0.7, status: declared}
  - {ex_date: "2030-08-10", dps: 0.7, status: estimated}
  - {ex_date: "2030-11-10", dps: 0.7, status: estimated}
  payments:
`, 1)
	data := ledgerData(t, "USD", map[string]string{"stocks/TSTC/financial_data.yaml": file})
	var got []string
	for _, p := range deriveFlags(t, data, "TSTC")["TSTC"].UpcomingDividends {
		got = append(got, p.ExDate+" "+p.Status)
	}
	if s := strings.Join(got, ", "); s != "2030-02-10 not stated, 2030-05-10 declared, 2030-08-10 estimated" {
		t.Errorf("%s", s)
	}
}

func TestTheYieldNamesTheCurrencyItRestsOn(t *testing.T) {
	file := strings.NewReplacer("currency: USD\n  payments_per_year", "currency: EUR\n  payments_per_year").Replace(lateFile(0.7))
	const facts = "stocks/TSTC/edgar_facts.yaml"
	derive := func(more map[string]string) Derived {
		t.Helper()
		if more["stocks/TSTC/financial_data.yaml"] == "" {
			more["stocks/TSTC/financial_data.yaml"] = file
		}
		return deriveFlags(t, ledgerData(t, "", more), "TSTC")["TSTC"]
	}
	// Nothing states the declared currency: the amounts as paid, converted, and the note says so.
	d := derive(map[string]string{})
	if *d.YieldPct != 5 || !strings.Contains(d.YieldCurrencyNote, "no source here states the currency it declares its dividend in") {
		t.Errorf("%v %q", *d.YieldPct, d.YieldCurrencyNote)
	}
	// A filing states the ledger's: nothing to say.
	if d = derive(map[string]string{facts: fmt.Sprintf(secFacts, 2, "EUR")}); *d.YieldPct != 5 || d.YieldCurrencyNote != "" {
		t.Errorf("%v %q", *d.YieldPct, d.YieldCurrencyNote)
	}
	// It states another, and no payment in it is here: still the amounts as paid.
	if d = derive(map[string]string{facts: fmt.Sprintf(secFacts, 2.4, "USD")}); *d.YieldPct != 5 || !strings.HasPrefix(d.YieldCurrencyNote, "the company declares in USD (edgar_facts.yaml annual dps, year to 2029-12-31); no source here states its payments") {
		t.Errorf("%v %q", *d.YieldPct, d.YieldCurrencyNote)
	}
	// The payments in it are here: 4 × 0.6 dollars over 50, no rate needed, and not the February one.
	declared := "  declared:\n    currency: USD\n    source: desk/dividends\n    converted: 2\n    payments:\n"
	for _, ex := range []string{"2029-02-12", "2029-05-10", "2029-08-10", "2029-11-10", "2030-02-10"} {
		declared += fmt.Sprintf("    - {ex_date: %q, dps: 0.6}\n", ex)
	}
	d = derive(map[string]string{facts: fmt.Sprintf(secFacts, 2.4, "USD"), "stocks/TSTC/financial_data.yaml": strings.Replace(file, "  payments:\n", declared+"  payments:\n", 1)})
	if *d.YieldPct != 4.8 || d.YieldFXNote != "" || !strings.Contains(d.YieldCurrencyNote, "the yield is struck on the payments in USD") || !strings.Contains(d.YieldCurrencyNote, "restated 2 of them") ||
		d.TTMDividendUsed == nil || *d.TTMDividendUsed.PerShare != 2.4 || d.TTMDividendUsed.Currency != "USD" || d.DividendCurrency != "EUR" {
		t.Errorf("%v %q %q %+v %s", *d.YieldPct, d.YieldFXNote, d.YieldCurrencyNote, d.TTMDividendUsed, d.DividendCurrency)
	}
	// Declared in a third currency: 2.4 GBP × 4.04/4 = 2.424 dollars.
	d = derive(map[string]string{facts: fmt.Sprintf(secFacts, 2.4, "GBP"), "stocks/TSTC/financial_data.yaml": strings.Replace(file, "  payments:\n", strings.Replace(declared, "USD", "GBP", 1)+"  payments:\n", 1)})
	if *d.YieldPct != 4.85 || !strings.HasPrefix(d.YieldFXNote, "trailing dividend 2.4 GBP = ") {
		t.Errorf("%v %q", *d.YieldPct, d.YieldFXNote)
	}
}

func TestAMarkTheSourcesDisagreeOnIsFlagged(t *testing.T) {
	desk := strings.NewReplacer("  payments_per_year: 4\n", "  source: desk/dividends\n  payments_per_year: 4\n", `"2029-08-10", dps: 0.5`, `"2029-08-10", dps: 0.5, vendor_type: special`).Replace(lateFile(0.7))
	broker := strings.ReplaceAll(paid("USD", 0.5), "2029-08-11\", ", "2029-08-11\", frequency: QUARTERLY, ")
	d := deriveFlags(t, ledgerData(t, "USD", map[string]string{"stocks/TSTC/financial_data.yaml": desk, "stocks/TSTC/broker.yaml": broker}), "TSTC")["TSTC"]
	g := gapWith(d, specialsDisagree)
	if !strings.Contains(g, "ex 2029-08-10 (0.5: Eulerpool marks it special, the broker's ledger quarterly)") || strings.Contains(g, "2029-11-10") || *d.YieldPct != 4 {
		t.Errorf("%q, yield %v", g, *d.YieldPct)
	}
	if gapTouchesStatementsOrDividends(g) {
		t.Error("a mark no figure uses lowers the coverage grade")
	}
	d = deriveFlags(t, ledgerData(t, "USD", map[string]string{"stocks/TSTC/financial_data.yaml": desk, "stocks/TSTC/broker.yaml": strings.Replace(broker, "QUARTERLY", "SPECIAL", 1)}), "TSTC")["TSTC"]
	if g := gapWith(d, specialsDisagree); g != "" {
		t.Errorf("both say special: %q", g)
	}
}

func TestADeclaredCutIsOneBeforeItIsPaid(t *testing.T) {
	// The chair's dossier is from 2030-06-10; its next payment is in August.
	cut := func(status string, v float64) Derived {
		t.Helper()
		if status != "" {
			status = ", status: " + status
		}
		up := fmt.Sprintf("  upcoming:\n  - {ex_date: \"2030-08-01\", dps: %g%s}\n", v, status)
		doc := strings.Replace(chairDossier([5]float64{5, 5, 5, 5, 5}, quarterly(0.5)), "  payments:\n", up+"  payments:\n", 1)
		if !strings.Contains(doc, "upcoming") {
			t.Fatal("no upcoming block in the file")
		}
		return deriveChair(t, []string{"dividend_cut_12m"}, chairFiles{dossier: doc})
	}
	hits := func(d Derived) []VetoHit {
		if d.VetoesHit == nil {
			t.Fatal("no vetoes_hit")
		}
		return *d.VetoesHit
	}
	if h := hits(cut("declared", 0.3)); len(h) != 1 || !strings.Contains(h[0].Detail, "ex 2030-08-01 0.3, not paid yet (declared), against 0.5 a year earlier (ex 2029-08-01), -40.0%") || h[0].PossibleArtifact != "" {
		t.Errorf("declared: %+v", h)
	}
	if h := hits(cut("", 0.3)); len(h) != 1 || !strings.Contains(h[0].PossibleArtifact, "does not say whether the payment is declared or estimated") {
		t.Errorf("not stated: %+v", h)
	}
	if h := hits(cut("estimated", 0.3)); len(h) != 0 {
		t.Errorf("an estimate is no cut: %+v", h)
	}
	if h := hits(cut("declared", 0.5)); len(h) != 0 {
		t.Errorf("the same again is no cut: %+v", h)
	}
	// A payment the file counts as paid, lower and a few days off: judged as one still to come.
	d := deriveChair(t, []string{"dividend_cut_12m"}, chairFiles{dossier: strings.Replace(chairDossier([5]float64{5, 5, 5, 5, 5}, quarterly(0.5)+"  - {ex_date: \"2030-08-01\", dps: 0.3}\n"), "price: {current: 50}", "price: {current: 50, price_as_of: \"2030-06-09\"}", 1)})
	if h := hits(d); len(h) != 1 || !strings.Contains(h[0].Detail, "not paid yet (status not stated)") {
		t.Errorf("an older file: %+v", h)
	}
}

// The readers of the raw file show what was paid by the price's day.
func TestReadersOfAFileThatCountsAFuturePayment(t *testing.T) {
	data := ledgerData(t, "USD", map[string]string{"stocks/TSTC/financial_data.yaml": lateFile(0.7),
		"watchlist.yaml": "as_of: x\nsource: t\nitems:\n  - {ticker: TSTC, kind: stock}\n"})
	e := &env{data: data}
	raw := readStr(t, filepath.Join(data, "stocks", "TSTC", "financial_data.yaml"))
	if o := impliedRun(t, data, "TSTC").Names[0]; o.Inputs["ttm_dps"].Value != 2 || o.Inputs["gross_yield_pct"].Value != 4 {
		t.Errorf("implied %+v %+v", o.Inputs["ttm_dps"], o.Inputs["gross_yield_pct"])
	}
	if s := run(t, data, "get", "TSTC", "--merged", "dividend_history.cagr_pct"); !strings.Contains(s, `"1y":0`) {
		t.Errorf("merged %s", s)
	}
	// In euro, with no rate: the file's own yield counted the payment, so none is left to state.
	other := ledgerData(t, "", map[string]string{"stocks/TSTC/financial_data.yaml": strings.Replace(lateFile(0.7), "currency: USD\n  payments_per_year", "currency: EUR\n  payments_per_year", 1), "macro.yaml": "as_of: \"2030-03-01\"\nsource: test\n"})
	if o := impliedRun(t, other, "TSTC").Names[0]; o.Inputs["gross_yield_pct"] != nil {
		t.Errorf("implied without a rate %+v", o.Inputs["gross_yield_pct"])
	}
	if b := e.snapshotName("TSTC", kindStock); b.TTMDPS == nil || *b.TTMDPS != 2 {
		t.Errorf("run review %+v", b)
	}
	m := e.financialByPriceDay("stocks", "TSTC")
	if v := numAt(m, "dividend_history.ttm_per_share"); v == nil || *v != 2 {
		t.Errorf("report %v", v)
	}
	if h, _ := dig(pruneFinancial(m), "dividend_history").(map[string]any); h == nil || h["upcoming"] != nil || h["payments"] != nil {
		t.Errorf("the page's ledger %v", h)
	}
	if s := run(t, data, "facts", "TSTC"); !strings.Contains(s, `"dps": 2`) && !strings.Contains(s, `"dps":2`) || strings.Contains(s, `"dps": 2.2`) || strings.Contains(s, `"dps":2.2`) {
		t.Errorf("facts %s", s)
	}
	if readStr(t, filepath.Join(data, "stocks", "TSTC", "financial_data.yaml")) != raw {
		t.Error("a reader changed the file")
	}
}

func TestPrepareLeavesOutWhatCountsAFuturePayment(t *testing.T) {
	data := prepareData(t)
	prepared := func() string {
		run(t, data, "run", "prepare", "--run", "2031-01-02", "--agent", "scenario-analyst", "--tickers", "TSTA")
		return readStr(t, filepath.Join(data, "runs", "2031-01-02", "prepared", "scenario-analyst.md"))
	}
	seed(t, data, "stocks/TSTA/financial_data.yaml", lateFile(0.7))
	const note = "the file counts a dividend that goes ex after the price's day"
	s := prepared()
	if !strings.Contains(s, note) || strings.Contains(s, "dividend_history.ttm_per_share: 2.2") || strings.Contains(s, "dividend_history.cagr_1y: 10") || strings.Contains(s, "dividend_yield: 4.4") ||
		strings.Contains(s, `dividend_history.last_ex_date: "2030-02-10"`) || !strings.Contains(s, "dividend_history.payments_per_year: 4") || !strings.Contains(s, "pe: 10") {
		t.Errorf("%s", s)
	}
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, "DATA UNAVAILABLE") && strings.Contains(l, "upcoming_dividends") {
			t.Errorf("a field pb derive writes only where it applies reads as missing: %s", l)
		}
	}
	seed(t, data, "stocks/TSTA/financial_data.yaml", strings.Replace(lateFile(0.7), "2030-02-01", "2030-02-10", 1))
	if s := prepared(); strings.Contains(s, note) || !strings.Contains(s, "dividend_history.ttm_per_share: 2.2") {
		t.Errorf("%s", s)
	}
}

// A payment that went ex after the price's day and is paid by today is in the calendar; an estimate is not.
func TestTheIncomeCalendarReadsDeclaredPayments(t *testing.T) {
	data := ledgerData(t, "USD", map[string]string{"stocks/TSTC/financial_data.yaml": strings.Replace(lateFile(0.7), "  payments:\n",
		"  upcoming:\n  - {ex_date: \"2030-02-08\", pay_date: \"2030-02-28\", dps: 0.7, status: declared}\n  - {ex_date: \"2030-02-09\", pay_date: \"2030-03-01\", dps: 0.7, status: estimated}\n  payments:\n", 1)})
	s := calendarSources((&env{data: data}).lineFiles(rules.Line{Ticker: "TSTC"}))
	var got []string
	for _, p := range s.Ledger {
		if p.ExDate > "2030-02" {
			got = append(got, p.ExDate)
		}
	}
	if strings.Join(got, " ") != "2030-02-10 2030-02-08" {
		t.Errorf("%v", got)
	}
}
