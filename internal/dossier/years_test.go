package dossier

// years_test.go - which rows are fiscal years: a saved SEC file's wrong labels are read again from the
// period ends, half-year rows among the annual ones are ignored, and money comes out in millions.

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

func annualEnds(s Statements) string {
	var out []string
	for _, r := range s.Annual {
		out = append(out, r.PeriodEnd)
	}
	return strings.Join(out, " ")
}

// A connector whose annual list holds a half-year row beside each of two year ends.
func TestHalfYearRowsAreNotFiscalYears(t *testing.T) {
	st := &broker.Statements{Meta: broker.Meta{Source: "Test Connector"}, Units: "ones"}
	for _, end := range []string{"2026-12-31", "2027-06-30", "2027-12-31", "2028-06-30", "2028-12-31", "2029-12-31"} {
		st.Annual = append(st.Annual, broker.StatementRow{PeriodEnd: end, FiscalYear: yearOf(end), Currency: "XTS", Revenue: fp(2.5e9), Shares: fp(4e6), DPS: fp(1.25)})
	}
	s, ok := AnnualStatements(Inputs{Connector: broker.Blocks{Statements: st}}, 4)
	if !ok || annualEnds(s) != "2026-12-31 2027-12-31 2028-12-31 2029-12-31" || s.Origin.Years != 4 {
		t.Fatalf("%s %+v", annualEnds(s), s.Origin)
	}
	if len(s.Ignored) != 2 || !strings.Contains(s.Ignored[0], "statements.annual[period_end=2027-06-30]") {
		t.Errorf("ignored %q", s.Ignored)
	}
	// Money and share counts in millions, a dividend per share as it is.
	if r := s.Annual[0]; s.Units != "millions" || *r.Get("revenue") != 2500 || *r.Get("shares") != 4 || *r.Get("dps") != 1.25 {
		t.Errorf("units %s: %v %v %v", s.Units, *r.Get("revenue"), *r.Get("shares"), *r.Get("dps"))
	}
	if *st.Annual[0].Revenue != 2.5e9 {
		t.Error("the connector's own figure was changed")
	}
}

// As many half-year rows as year ends: the other sources' year ends decide.
func TestTheOtherSourcesSayWhichEndIsTheYearEnd(t *testing.T) {
	st := &broker.Statements{Units: "millions"}
	for _, end := range []string{"2028-06-30", "2028-12-31", "2029-06-30", "2029-12-31"} {
		st.Annual = append(st.Annual, broker.StatementRow{PeriodEnd: end, Currency: "XTS", Revenue: fp(10)})
	}
	v := vendor()
	for y := 2026; y <= 2029; y++ {
		v.Years = append(v.Years, eulerpool.Period{FiscalYear: y, PeriodEnd: strconv.Itoa(y) + "-12-31"})
	}
	s := AllStatements(Inputs{Connector: broker.Blocks{Statements: st}, Vendor: v})[0]
	if annualEnds(s) != "2028-12-31 2029-12-31" {
		t.Errorf("%s", annualEnds(s))
	}
}

// A company that moved its year end keeps both: the rows are more than a year apart.
func TestAMovedYearEndIsKept(t *testing.T) {
	f := &edgar.FactsDoc{}
	for _, end := range []string{"2025-11-28", "2026-12-31", "2027-12-31", "2028-12-31"} {
		f.Annual = append(f.Annual, edgar.FactRow{PeriodEnd: end, Currency: "XTS", Revenue: fp(10)})
	}
	if s := AllStatements(Inputs{SEC: f})[0]; len(s.Annual) != 4 {
		t.Errorf("%s", annualEnds(s))
	}
}

func TestASavedSECFileIsReadWithTheRightYears(t *testing.T) {
	f := &edgar.FactsDoc{Annual: []edgar.FactRow{
		{PeriodEnd: "2027-12-31", FiscalYear: 2027, Currency: "XTS", Revenue: fp(1), DPS: fp(1)},
		{PeriodEnd: "2028-06-30", FiscalYear: 2028, Currency: "XTS", Revenue: fp(1), DPS: fp(9)},
		{PeriodEnd: "2028-12-31", FiscalYear: 2029, Currency: "XTS", Revenue: fp(2), DPS: fp(1.1)},
		{PeriodEnd: "2029-12-31", FiscalYear: 2029, Currency: "XTS", Revenue: fp(3), DPS: fp(1.2)}}}
	in := Inputs{SEC: f, AsOf: asOf}
	s, _ := AnnualStatements(in, 1)
	var years []int
	for _, r := range s.Annual {
		years = append(years, r.FiscalYear)
	}
	if !slices.Equal(years, []int{2027, 2028, 2029}) {
		t.Errorf("years %v", years)
	}
	l, _ := Dividends(in, 1)
	if n := len(l.History.ByFY); n != 3 || l.History.ByFY[1].FiscalYear != 2028 || l.History.ByFY[1].Total != 1.1 || l.History.IncreaseStreakYears != 2 {
		t.Errorf("ledger %+v", l.History)
	}
	if f.Annual[2].FiscalYear != 2029 {
		t.Error("the caller's file was changed")
	}
}

// A ledger that runs on to an announced payment covers only what was paid when it was read.
func TestAConnectorsAnnouncedPaymentIsInNoYear(t *testing.T) {
	d := &broker.DividendPayments{Meta: broker.Meta{Source: "Test Connector", AsOf: "2029-11-15", From: "2028-01-01", To: "2030-01-10"}}
	for _, ex := range []string{"2028-03-01", "2028-06-01", "2028-09-01", "2028-12-01", "2029-03-01", "2029-06-01", "2029-09-01", "2029-12-01", "2030-01-05"} {
		d.Payments = append(d.Payments, broker.DividendPayment{ExDate: ex, PerShare: 1, Currency: "XTS"})
	}
	l, ok := connectorLedger(d, "Test Connector", time.Date(2029, 11, 20, 0, 0, 0, 0, time.UTC))
	if !ok || len(l.History.ByFY) != 2 || !l.History.ByFY[0].FullyPaid || l.History.ByFY[1].FullyPaid || l.History.ByFY[1].Count != 3 {
		t.Errorf("%+v", l.History.ByFY)
	}
}
