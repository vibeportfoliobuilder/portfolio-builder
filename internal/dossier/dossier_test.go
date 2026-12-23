package dossier

// dossier_test.go - the merge on made-up sources: the order (connector over SEC over Eulerpool),
// a short connector ledger falling through, a disagreement kept and flagged, depth against a 10-
// and a 20-year rule, an order from data/config.yaml, and the trailing ratios.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

var asOf = time.Date(2030, 3, 8, 0, 0, 0, 0, time.UTC)

// ledger is a quarterly payer's connector ledger from first to 2029, rising 5% a year.
func ledger(first int, scale float64) *broker.DividendPayments {
	d := &broker.DividendPayments{Meta: broker.Meta{Source: "Test Connector", Provider: "Test Vendor", AsOf: "2030-03-08", From: fmt.Sprintf("%d-01-01", first), To: "2030-03-08"}}
	v := 0.25 * scale
	for y := first; y <= 2029; y++ {
		for _, m := range []string{"02", "05", "08", "11"} {
			d.Payments = append(d.Payments, broker.DividendPayment{ExDate: fmt.Sprintf("%d-%s-10", y, m), PerShare: v, Currency: "XTS"})
		}
		v *= 1.05
	}
	d.Payments = append(d.Payments, broker.DividendPayment{ExDate: "2030-05-10", PerShare: 9, Currency: "XTS", Estimated: true})
	return d
}

// secFacts has a dps for each fiscal year from first to 2029.
func secFacts(first int) *edgar.FactsDoc {
	f := &edgar.FactsDoc{AsOf: "2030-03-01", Source: "sec edgar xbrl companyfacts"}
	v := 1.0
	for y := first; y <= 2029; y++ {
		d := v
		f.Annual = append(f.Annual, edgar.FactRow{PeriodEnd: fmt.Sprintf("%d-12-31", y), FiscalYear: y, Currency: "XTS", DPS: &d})
		v *= 1.05
	}
	return f
}

// vendor has 12 fully paid fiscal years to 2029.
func vendor() *eulerpool.Dossier {
	h := &eulerpool.DividendHistory{Currency: "XTS"}
	v := 1.0
	for y := 2018; y <= 2029; y++ {
		h.ByFY = append(h.ByFY, eulerpool.FYTotal{FiscalYear: y, Total: v, Count: 4, FullyPaid: true})
		v *= 1.05
	}
	eulerpool.Restreak(h)
	return &eulerpool.Dossier{AsOf: "2030-03-01", Currency: "XTS", Dividends: h}
}

func TestTheConnectorComesFirstThenTheSECThenEulerpool(t *testing.T) {
	in := Inputs{Connector: broker.Blocks{DividendPayments: ledger(2008, 1)}, SEC: secFacts(2009), Vendor: vendor(), AsOf: asOf}
	l, ok := Dividends(in, 11)
	if !ok || l.Origin.Kind != Connector || l.Origin.Years != 22 || l.Origin.Source != "broker.yaml dividend_payments" || l.Origin.By != "Test Connector" || l.Origin.Provider != "Test Vendor" {
		t.Fatalf("%+v", l.Origin)
	}
	if l.History.IncreaseStreakYears != 21 || l.History.CAGR10y == nil || *l.History.CAGR10y != 5 || len(l.Payments) != 88 {
		t.Errorf("history %+v (%d payments)", l.History, len(l.Payments))
	}
	if !strings.Contains(l.Floors["increase"], "reaches the start of broker.yaml dividend_payments, 2008") {
		t.Errorf("floors %v", l.Floors)
	}
	in.Connector = broker.Blocks{}
	if l, _ := Dividends(in, 11); l.Origin.Kind != SEC || l.Origin.Years != 21 {
		t.Errorf("without a connector: %+v", l.Origin)
	}
	in.SEC = nil
	if l, _ := Dividends(in, 11); l.Origin.Kind != Vendor || l.Origin.Years != 12 || l.History.IncreaseStreakYears != 11 {
		t.Errorf("Eulerpool alone: %+v", l.Origin)
	}
	if _, ok := Dividends(Inputs{AsOf: asOf}, 11); ok {
		t.Error("a ledger from no source")
	}
}

func TestAShortConnectorLedgerFallsThrough(t *testing.T) {
	// Five fully paid years: short of the 11 a 10-year CAGR needs; the SEC's 21 cover it.
	in := Inputs{Connector: broker.Blocks{DividendPayments: ledger(2025, 1)}, SEC: secFacts(2009), Vendor: vendor(), AsOf: asOf}
	l, _ := Dividends(in, 11)
	if l.Origin.Kind != SEC || l.Origin.NeedsLook != "" {
		t.Errorf("%+v", l.Origin)
	}
	// With five years enough, the connector wins.
	if l, _ := Dividends(in, 5); l.Origin.Kind != Connector || l.Origin.Years != 5 {
		t.Errorf("%+v", l.Origin)
	}
}

func TestDepthAgainstA10AndA20YearRule(t *testing.T) {
	in := Inputs{SEC: secFacts(2016), Vendor: vendor(), AsOf: asOf}
	// 14 SEC years cover a 10-year rule (11 years of totals).
	if l, _ := Dividends(in, 11); l.Origin.Kind != SEC || l.Origin.NeedsLook != "" {
		t.Errorf("10-year rule: %+v", l.Origin)
	}
	// Nobody covers 21: the longest (the SEC's 14) is used, and it says so.
	l, _ := Dividends(in, 21)
	if l.Origin.Kind != SEC || l.Origin.NeedsLook != "only 14 years from edgar_facts.yaml annual dps" {
		t.Errorf("20-year rule: %+v", l.Origin)
	}
	if !strings.Contains(l.Floors["no_cut"], "edgar_facts.yaml annual dps") {
		t.Errorf("a run back to the source's start is at least: %v", l.Floors)
	}
}

func TestADisagreementIsKeptAndFlagged(t *testing.T) {
	// The connector says 20% more than Eulerpool for the same years: both kept, never averaged.
	in := Inputs{Connector: broker.Blocks{DividendPayments: ledger(2018, 1.2)}, Vendor: vendor(), AsOf: asOf}
	l, _ := Dividends(in, 11)
	if l.Origin.Kind != Connector || len(l.Origin.SourcesDisagree) != 1 {
		t.Fatalf("%+v", l.Origin)
	}
	d := l.Origin.SourcesDisagree[0]
	if d.Source != "financial_data.yaml dividend_history" || d.Chosen <= d.Value || !strings.Contains(d.Period, "2025-2029") {
		t.Errorf("%+v", d)
	}
	// Within 5% is agreement.
	in.Connector.DividendPayments = ledger(2018, 1.02)
	if l, _ := Dividends(in, 11); len(l.Origin.SourcesDisagree) != 0 {
		t.Errorf("%+v", l.Origin.SourcesDisagree)
	}
}

func TestAnOrderFromTheConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("country: testland\nsources:\n  dividend_payments: [eulerpool, connector]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o, err := LoadOrder(dir)
	if err != nil {
		t.Fatal(err)
	}
	in := Inputs{Connector: broker.Blocks{DividendPayments: ledger(2008, 1)}, SEC: secFacts(2009), Vendor: vendor(), AsOf: asOf, Order: o}
	if l, _ := Dividends(in, 11); l.Origin.Kind != Vendor {
		t.Errorf("%+v", l.Origin)
	}
	// The SEC, left out of the list, is not used even when nothing else covers the window.
	if l, _ := Dividends(in, 30); l.Origin.Kind != Connector || l.Origin.NeedsLook == "" {
		t.Errorf("%+v", l.Origin)
	}
	if got := o.For(BlockStatements); strings.Join(got, ",") != "connector,sec,eulerpool" {
		t.Errorf("default %v", got)
	}
	for _, bad := range []string{"sources:\n  dividends: [sec]\n", "sources:\n  statements: [broker]\n"} {
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadOrder(dir); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if o, err := LoadOrder(t.TempDir()); err != nil || o != nil {
		t.Errorf("no config: %v %v", o, err)
	}
}

func fp(v float64) *float64 { return &v }

func TestTrailingRatiosTakeTheFreshTwelveMonths(t *testing.T) {
	q := func(end string, fcf, div float64) broker.StatementRow {
		return broker.StatementRow{PeriodEnd: end, Currency: "XTS", FCF: fp(fcf), OCF: fp(fcf + 10), DividendsPaid: fp(-div), TotalDebt: fp(400)}
	}
	conn := &broker.Statements{Meta: broker.Meta{Source: "Test Connector", AsOf: "2030-03-08"},
		Annual:  []broker.StatementRow{{PeriodEnd: "2028-12-31", FiscalYear: 2028, FCF: fp(100), DividendsPaid: fp(50), TotalDebt: fp(300)}},
		Interim: []broker.StatementRow{q("2029-03-31", 25, 15), q("2029-06-30", 25, 15), q("2029-09-30", 25, 15), q("2029-12-31", 25, 15)}}
	v := vendor()
	v.Ratios = eulerpool.Ratios{FCFPayoutRatio: fp(61), OCFPayoutRatio: fp(40), DebtToFCF: fp(4)}
	v.TTM = &eulerpool.Period{PeriodEnd: "2029-12-31"}
	in := Inputs{Connector: broker.Blocks{Statements: conn}, Vendor: v, AsOf: asOf}
	r := TrailingRatios(in)
	fcf := r[FieldFCFPayout]
	if *fcf.Value != 60 || fcf.Origin.Kind != Connector || !strings.Contains(fcf.Origin.Source, "four quarters to 2029-12-31") || len(fcf.Origin.SourcesDisagree) != 0 {
		t.Errorf("fcf payout %+v %+v", *fcf.Value, fcf.Origin)
	}
	if d := r[FieldDebtToFCF]; *d.Value != 4 || len(d.Origin.SourcesDisagree) != 0 {
		t.Errorf("debt %+v", d)
	}
	if o := r[FieldOCFPayout]; *o.Value != 42.86 || len(o.Origin.SourcesDisagree) != 0 {
		t.Errorf("ocf %+v %+v", *o.Value, o.Origin)
	}
	// Stale connector quarters: Eulerpool's fresh TTM wins, and the connector's differing value is kept.
	conn.Interim = conn.Interim[:3]
	r = TrailingRatios(in)
	if fcf := r[FieldFCFPayout]; fcf.Origin.Kind != Vendor || *fcf.Value != 61 || len(fcf.Origin.SourcesDisagree) != 1 || fcf.Origin.SourcesDisagree[0].Value != 50 {
		t.Errorf("%+v %+v", *fcf.Value, fcf.Origin)
	}
}

func TestMonthlyClosesFromTheConnector(t *testing.T) {
	p := &broker.PriceHistory{Meta: broker.Meta{Source: "Test Connector", AsOf: "2030-03-08"}, Interval: "month", Adjusted: "odd", Line: &broker.Line{MIC: "XTST", Currency: "XTS"}}
	for y := 2019; y <= 2029; y++ {
		for m := 1; m <= 12; m++ {
			p.Closes = append(p.Closes, broker.DatedClose{Date: fmt.Sprintf("%d-%02d-28", y, m), Close: float64(y - 2000)})
		}
	}
	s, ok := MonthlyCloses(Inputs{Connector: broker.Blocks{PriceHistory: p}, AsOf: asOf}, 10)
	if !ok || s.Origin.Years != 10 || len(s.Closes) != 132 || s.Closes[0].Month != "2019-01" || s.Adjusted != broker.AdjustedUnknown || s.Line.MIC != "XTST" {
		t.Errorf("%+v %d", s.Origin, len(s.Closes))
	}
	p.Interval = "week"
	if _, ok := MonthlyCloses(Inputs{Connector: broker.Blocks{PriceHistory: p}}, 10); ok {
		t.Error("a weekly series was read as monthly")
	}
}
