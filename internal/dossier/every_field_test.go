package dossier

// every_field_test.go - what each source hands on, row by row (its dates, currency, scale and where pb get
// finds it), and each window and tolerance at its edge.

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

func dp(ex, pay string, v float64, ccy string) broker.DividendPayment {
	return broker.DividendPayment{ExDate: ex, PayDate: pay, PerShare: v, Currency: ccy, Frequency: "semi"}
}

func TestAConnectorsLedgerRowByRow(t *testing.T) {
	d := &broker.DividendPayments{Meta: broker.Meta{Source: "Test Connector", AsOf: "2029-02-01"}, Payments: []broker.DividendPayment{
		dp("2028-09-10", "2028-10-01", 0.6, "XTS"), dp("2027-03-10", "", 0.5, "xts"), dp("", "2027-09-10", 0.5, "XTS"), // out of order, one with no ex-date
		dp("2026-02-01", "", 0.4, "XTS"), dp("2026-09-10", "", 0.4, "XTS"), dp("2028-03-10", "2028-04-01", 0.6, "XTS"),
		dp("2028-05-10", "", 7, "EUR"), dp("", "", 9, "XTS"), dp("2029-01-10", "", 0.7, "XTS"),
	}}
	l, ok := Dividends(Inputs{Connector: broker.Blocks{DividendPayments: d}, AsOf: asOf}, 0)
	if !ok {
		t.Fatal("no ledger")
	}
	// 2026 starts on 1 February, so its first month is not covered; 2029 is running; the EUR row is not added.
	if want := []eulerpool.FYTotal{{FiscalYear: 2026, Total: 0.8, Count: 2}, {FiscalYear: 2027, Total: 1, Count: 2, FullyPaid: true}, {FiscalYear: 2028, Total: 1.2, Count: 2, FullyPaid: true}, {FiscalYear: 2029, Total: 0.7, Count: 1}}; !reflect.DeepEqual(l.History.ByFY, want) {
		t.Errorf("%+v", l.History.ByFY)
	}
	if want := (Origin{Source: "broker.yaml dividend_payments", Kind: Connector, By: "Test Connector", AsOf: "2029-02-01", Years: 2, From: "2026-02-01", To: "2029-02-01"}); !reflect.DeepEqual(l.Origin, want) || l.Currency != "XTS" || *l.History.PaymentsPerYear != 2 || l.History.IncreaseStreakYears != 1 {
		t.Errorf("%+v %s %+v", l.Origin, l.Currency, l.History)
	}
	var dates []string
	for _, p := range l.Payments {
		dates = append(dates, p.Date())
	}
	if !slices.IsSorted(dates) || len(dates) != 8 || l.Payments[7].Currency != "XTS" || l.Payments[6] != (Payment{ExDate: "2028-09-10", PayDate: "2028-10-01", PerShare: 0.6, Currency: "XTS", Frequency: "semi"}) {
		t.Errorf("%+v", l.Payments)
	}
	// A ledger stated to begin by 31 January covers its first year; one with nothing usable is no ledger.
	d.From, d.To = "2026-01-31", "2028-12-31"
	if l, _ := Dividends(Inputs{Connector: broker.Blocks{DividendPayments: d}}, 0); !l.History.ByFY[0].FullyPaid || l.History.ByFY[2].FullyPaid || l.Origin.From != "2026-01-31" || l.Origin.To != "2028-12-31" {
		t.Errorf("%+v", l.History.ByFY)
	}
	d.From, d.To, d.AsOf = "", "", ""
	if l, _ := Dividends(Inputs{Connector: broker.Blocks{DividendPayments: d}, AsOf: asOf}, 0); l.Origin.To != "2030-03-08" || !l.History.ByFY[3].FullyPaid {
		t.Errorf("to the run date: %+v", l.Origin)
	}
	for _, x := range []*broker.DividendPayments{{}, {Payments: []broker.DividendPayment{dp("", "", 1, "XTS")}}, {Meta: broker.Meta{To: "2020-01-01"}, Payments: d.Payments}} {
		if _, ok := connectorLedger(x, "", asOf); ok {
			t.Errorf("%+v made a ledger", x)
		}
	}
	// A year the ledger covers with no payment is a year without one, not a covered paying year.
	d.Payments = []broker.DividendPayment{dp("2026-01-05", "", 1, "XTS"), dp("2028-01-05", "", 1, "XTS")}
	if l, _ := Dividends(Inputs{Connector: broker.Blocks{DividendPayments: d}, AsOf: asOf}, 0); l.Origin.Years != 2 || l.History.PaymentYears != 0 {
		t.Errorf("%+v %+v", l.Origin, l.History)
	}
}

func TestTheSECsAndTheVendorsLedger(t *testing.T) {
	f := &edgar.FactsDoc{AsOf: "2030-03-01", Source: "sec", Annual: []edgar.FactRow{
		{PeriodEnd: "2028-12-31", Currency: "EUR", DPSCurrency: "XTS", DPS: fp(1.1)}, {PeriodEnd: "2027-12-31", Currency: "EUR", DPSCurrency: "XTS", DPS: fp(1)},
		{PeriodEnd: "2029-12-31", Currency: "EUR"}, // no dividend stated
	}}
	l, _ := Dividends(Inputs{SEC: f}, 0)
	if l.Currency != "XTS" || l.Origin.By != "sec" || l.Origin.AsOf != "2030-03-01" || l.Origin.Years != 2 || l.History.ByFY[0].FiscalYear != 2027 || l.History.IncreaseStreakYears != 1 {
		t.Errorf("%+v %s %+v", l.Origin, l.Currency, l.History)
	}
	if _, ok := Dividends(Inputs{SEC: &edgar.FactsDoc{Annual: f.Annual[2:]}}, 0); ok {
		t.Error("a ledger from no dividend")
	}
	v := vendor()
	v.Dividends.ByFY[0].FullyPaid = false
	v.Dividends.Payments = []eulerpool.Payment{{ExDate: "2029-11-10", PayDate: "2029-12-01", DPS: 0.4}}
	l, _ = Dividends(Inputs{Vendor: v}, 0)
	if want := (Origin{Source: "financial_data.yaml dividend_history", Kind: Vendor, By: "eulerpool", AsOf: "2030-03-01", Years: 11, From: "FY2018", To: "FY2029"}); !reflect.DeepEqual(l.Origin, want) {
		t.Errorf("%+v", l.Origin)
	}
	if want := []Payment{{ExDate: "2029-11-10", PayDate: "2029-12-01", PerShare: 0.4, Currency: "XTS"}}; !reflect.DeepEqual(l.Payments, want) || !reflect.DeepEqual(l.Floors, eulerpool.StreakFloors(v.Dividends)) {
		t.Errorf("%+v %v", l.Payments, l.Floors)
	}
	v.SectionsAsOf = map[string]string{eulerpool.SectionDividends: "2030-02-01"}
	if l, _ := Dividends(Inputs{Vendor: v}, 0); l.Origin.AsOf != "2030-02-01" {
		t.Errorf("as of %s", l.Origin.AsOf)
	}
}

// A run that reaches the source's first year is "at least"; one that ends inside it is known.
func TestWhichStreaksAreOnlyAtLeast(t *testing.T) {
	at := func(vs ...float64) map[string]string {
		l := Ledger{Origin: Origin{Source: "here"}}
		for i, v := range vs {
			l.History.ByFY = append(l.History.ByFY, eulerpool.FYTotal{FiscalYear: 2020 + i, Total: v, FullyPaid: true})
		}
		l.finish()
		return l.Floors
	}
	for _, tc := range []struct {
		vs   []float64
		want string
	}{
		{[]float64{1, 1.1, 1.2}, "increase no_cut payment"}, {[]float64{1, 1, 1.2}, "no_cut payment"},
		{[]float64{1, 0.5, 1.2}, "payment"}, {[]float64{1, 0, 1, 1.1}, ""}, {nil, ""},
	} {
		got := at(tc.vs...)
		var ks []string
		for k, v := range got {
			ks = append(ks, k)
			if v != "reaches the start of here, 2020" {
				t.Errorf("%v: %s %q", tc.vs, k, v)
			}
		}
		slices.Sort(ks)
		if strings.Join(ks, " ") != tc.want {
			t.Errorf("%v: %v, want %s", tc.vs, got, tc.want)
		}
	}
}

func TestWhenTwoLedgersDisagree(t *testing.T) {
	of := func(ccy string, first int, vs ...float64) Ledger {
		l := Ledger{Currency: ccy, Origin: Origin{Source: "other"}}
		for i, v := range vs {
			l.History.ByFY = append(l.History.ByFY, eulerpool.FYTotal{FiscalYear: first + i, Total: v, FullyPaid: true})
		}
		return l
	}
	partial := of("XTS", 2027, 1, 1, 9)
	partial.History.ByFY[2].FullyPaid = false
	for _, tc := range []struct {
		name          string
		chosen, other Ledger
		want          string
	}{
		{"under 5% apart", of("XTS", 2028, 1, 1), of("XTS", 2028, 0.951, 0.951), ""},
		{"more", of("XTS", 2028, 1, 1), of("XTS", 2028, 0.94, 0.95), "other 2028-2029 1.89 against 2"},
		{"one common year says nothing", of("XTS", 2028, 1, 1), of("XTS", 2029, 2, 2), ""},
		{"only the common years", of("XTS", 2026, 9, 1, 1, 1), of("XTS", 2027, 2, 2, 2, 7), "other 2027-2029 6 against 3"},
		{"the last five", of("XTS", 2023, 9, 1, 1, 1, 1, 1), of("XTS", 2023, 1, 1, 1, 1, 1, 1), ""},
		{"a running year is not compared", of("XTS", 2027, 1, 1, 1), partial, ""},
		{"nor is the chosen one's", partial, of("XTS", 2027, 1, 1, 1), ""},
		{"half a cent a year", of("XTS", 2028, 0.01, 0.01), of("XTS", 2028, 0.015, 0.015), ""},
		{"more than half a cent", of("XTS", 2028, 0.01, 0.01), of("XTS", 2028, 0.0151, 0.0151), "other 2028-2029 0.0302 against 0.02"},
		{"two currencies", of("XTS", 2028, 1, 1), of("EUR", 2028, 5, 5), ""},
		{"no currency", of("", 2028, 1, 1), of("", 2028, 5, 5), ""},
	} {
		got := ""
		if d, ok := compareLedgers(tc.chosen, tc.other); ok {
			got = fmt.Sprintf("%s %s %v against %v", d.Source, strings.TrimSuffix(strings.TrimPrefix(d.Period, "the dividends per share of "), " summed"), d.Value, d.Chosen)
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestEveryFieldOfAStatementRow(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	want := func(scale float64) map[string]*float64 {
		m := map[string]*float64{}
		for i, k := range StatementFields {
			m[k] = v(float64(i+1) * scale)
		}
		return m
	}
	// A connector in thousands: money and share counts to millions, the dividend per share as it is.
	c := broker.StatementRow{PeriodEnd: "2028-01-02", FiscalQuarter: 3, Currency: "XTS", Revenue: v(1000), EBIT: v(2000), OpIncome: v(3000), NetIncome: v(4000), OCF: v(5000), Capex: v(6000), FCF: v(7000),
		TotalDebt: v(8000), NetDebt: v(9000), Cash: v(10000), DividendsPaid: v(11000), Shares: v(12000), DPS: v(13)}
	older := c
	older.PeriodEnd = "2027-01-02"
	st := &broker.Statements{Meta: broker.Meta{Source: "Test Connector"}, Units: "Thousands", Annual: []broker.StatementRow{c, older}, Interim: []broker.StatementRow{{PeriodEnd: "2028-04-02", FiscalYear: 2028}}}
	s := AllStatements(Inputs{Connector: broker.Blocks{Statements: st}})[0]
	if got, w := s.Annual[1], (Row{PeriodEnd: "2028-01-02", FiscalYear: 2027, FiscalQuarter: 3, Currency: "XTS", Path: "broker.yaml statements.annual[period_end=2028-01-02]", Fields: want(1)}); !reflect.DeepEqual(got, w) {
		t.Errorf("connector %+v", got)
	}
	if s.Annual[0].PeriodEnd != "2027-01-02" || s.Origin.From != "2027-01-02" || s.Origin.To != "2028-04-02" || s.Interim[0].FiscalYear != 2028 || s.Interim[0].Path != "broker.yaml statements.interim[period_end=2028-04-02]" {
		t.Errorf("%+v", s.Origin)
	}
	st.Units = "" // unknown: the figures as they are, and no unit claimed
	if s := AllStatements(Inputs{Connector: broker.Blocks{Statements: st}})[0]; s.Units != "" || *s.Annual[1].Get("revenue") != 1000 {
		t.Errorf("units %q, revenue %v", s.Units, *s.Annual[1].Get("revenue"))
	}

	f := edgar.FactRow{PeriodEnd: "2027-12-31", Currency: "XTS", DPSCurrency: "EUR", Revenue: v(1), OpIncome: v(3), NetIncome: v(4), OCF: v(5), Capex: v(6), FCF: v(7), TotalDebt: v(8), NetDebt: v(9), Cash: v(10), DividendsPaid: v(11), Shares: v(12), DPS: v(13)}
	q := edgar.FactRow{PeriodEnd: "2028-03-31", FiscalQuarter: 1}
	w := want(1)
	delete(w, "ebit") // the SEC's rows state none
	s = AllStatements(Inputs{SEC: &edgar.FactsDoc{Source: "sec", AsOf: "2030-03-01", Annual: []edgar.FactRow{f}, Quarterly: []edgar.FactRow{q}}})[0]
	if got, w := s.Annual[0], (Row{PeriodEnd: "2027-12-31", FiscalYear: 2027, Currency: "XTS", DPSCurrency: "EUR", Path: "edgar_facts.yaml annual[period_end=2027-12-31]", Fields: w}); !reflect.DeepEqual(got, w) {
		t.Errorf("sec %+v", got)
	}
	if w := (Origin{Source: "edgar_facts.yaml", Kind: SEC, By: "sec", AsOf: "2030-03-01", Years: 1, From: "2027-12-31", To: "2028-03-31"}); !reflect.DeepEqual(s.Origin, w) || s.Interim[0].FiscalQuarter != 1 || s.Units != "millions" {
		t.Errorf("sec %+v %+v", s.Origin, s.Interim)
	}

	d := vendor()
	d.Currency, d.Dividends.ByFY = "xts", []eulerpool.FYTotal{{FiscalYear: 2027, Total: 13}}
	d.Years = []eulerpool.Period{{PeriodEnd: "2027-12-31", Statements: eulerpool.Statements{Revenue: v(1), OpIncome: v(3), NetIncome: v(4), OCF: v(5), Capex: v(6), FCF: v(7), TotalDebt: v(8), NetDebt: v(9), Cash: v(10), DividendsPaid: v(11), DilutedShares: v(12)}}}
	d.Quarters = []eulerpool.Period{{PeriodEnd: "2028-03-31"}}
	s = AllStatements(Inputs{Vendor: d})[0]
	if got, w := s.Annual[0], (Row{PeriodEnd: "2027-12-31", FiscalYear: 2027, Currency: "XTS", Path: "financial_data.yaml years[fiscal_year=2027].statements", Fields: w}); !reflect.DeepEqual(got, w) {
		t.Errorf("vendor %+v", got)
	}
	if w := (Origin{Source: "financial_data.yaml years", Kind: Vendor, By: "eulerpool", AsOf: "2030-03-01", Years: 1, From: "2027-12-31", To: "2028-03-31"}); !reflect.DeepEqual(s.Origin, w) || s.Interim[0].Path != "financial_data.yaml quarters[period_end=2028-03-31].statements" {
		t.Errorf("vendor %+v %+v", s.Origin, s.Interim)
	}
	if s := AllStatements(Inputs{Connector: broker.Blocks{Statements: &broker.Statements{}}, SEC: &edgar.FactsDoc{}, Vendor: &eulerpool.Dossier{}}); len(s) != 0 {
		t.Errorf("statements from empty files: %+v", s)
	}
}

// Rows less than eleven months apart are not both fiscal years; days near a year end are the same end.
func TestHowFarApartTwoYearEndsMayLie(t *testing.T) {
	day := func(n int) string {
		return time.Date(2027, 12, 31, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n).Format("2006-01-02")
	}
	same := func(s string) string { return s }
	for _, tc := range []struct {
		later   int
		dropped bool
	}{{20, false}, {21, true}, {329, true}, {330, false}, {365, false}} {
		// The first row is the year end; the other sources end with it too.
		kept, dropped := fiscalYears([]string{day(0), day(tc.later)}, same, []string{day(0), day(-365)})
		if (len(dropped) == 1) != tc.dropped || kept[0] != day(0) || len(kept)+len(dropped) != 2 {
			t.Errorf("%d days: kept %v, dropped %v", tc.later, kept, dropped)
		}
	}
	for n, want := range map[int]bool{0: true, 20: true, -20: true, 21: false, -21: false} {
		if SamePeriod(day(0), day(n)) != want {
			t.Errorf("%d days: %v", n, !want)
		}
	}
	if SamePeriod("", day(0)) || SamePeriod(day(0), "FY27") {
		t.Error("an unreadable end closes no year")
	}
}

func TestTheTwelveMonthsAtTheirEdges(t *testing.T) {
	row := func(end string, fcf, ocf, capex, div, debt *float64) broker.StatementRow {
		return broker.StatementRow{PeriodEnd: end, FCF: fcf, OCF: ocf, Capex: capex, DividendsPaid: div, TotalDebt: debt}
	}
	val := func(p *float64) string {
		if p == nil {
			return "-"
		}
		return fmt.Sprint(*p)
	}
	at := func(annual, interim []broker.StatementRow) string {
		s, ok := connectorStatements(&broker.Statements{Annual: annual, Interim: interim}, "f", nil)
		x, ok2 := statementTrailing(s)
		if !ok || !ok2 {
			return "none"
		}
		return x.end + " " + val(x.values[FieldFCFPayout]) + " " + val(x.values[FieldOCFPayout]) + " " + val(x.values[FieldDebtToFCF])
	}
	year := func(fcf, ocf, capex, div, debt *float64) []broker.StatementRow {
		return []broker.StatementRow{row("2029-12-31", fcf, ocf, capex, div, debt)}
	}
	quarters := func(ends ...string) (out []broker.StatementRow) {
		for i, e := range ends {
			out = append(out, row(e, fp(10), fp(20), nil, fp(5), fp(float64(100*(i+1)))))
		}
		return out
	}
	for _, tc := range []struct {
		name            string
		annual, interim []broker.StatementRow
		want            string
	}{
		{"a stated free cash flow", year(fp(50), fp(80), fp(-20), fp(-25), fp(200)), nil, "2029-12-31 50 31.25 4"},
		{"else operating cash flow less capex, whatever its sign", year(nil, fp(80), fp(-20), fp(30), fp(200)), nil, "2029-12-31 50 37.5 3.33"},
		{"the same with a positive capex", year(nil, fp(80), fp(20), fp(30), fp(200)), nil, "2029-12-31 50 37.5 3.33"},
		{"no capex: no free cash flow", year(nil, fp(80), nil, fp(20), fp(200)), nil, "2029-12-31 - 25 -"},
		{"no operating cash flow", year(nil, nil, fp(20), fp(20), fp(200)), nil, "2029-12-31 - - -"},
		{"cash burnt: a negative payout, no debt multiple", year(fp(-40), fp(10), nil, fp(20), fp(200)), nil, "2029-12-31 -50 200 -"},
		{"nothing left over", year(fp(0), fp(0), nil, fp(20), fp(200)), nil, "2029-12-31 - - -"},
		{"no dividend", year(fp(50), fp(80), nil, fp(0), fp(200)), nil, "2029-12-31 - - 4"},
		{"no debt stated", year(fp(50), fp(80), nil, fp(20), nil), nil, "2029-12-31 40 25 -"},
		{"four quarters before the year", year(fp(50), fp(80), nil, fp(20), fp(1)), quarters("2028-12-31", "2029-03-31", "2029-06-30", "2029-09-30", "2029-12-31"), "2029-12-31 50 25 12.5"},
		{"quarters 80 and 100 days long", nil, quarters("2029-01-01", "2029-03-22", "2029-06-30", "2029-09-18"), "2029-09-18 50 25 10"},
		{"79 days is no quarter", year(fp(50), fp(80), nil, fp(20), fp(1)), quarters("2029-01-01", "2029-03-21", "2029-06-30", "2029-09-18"), "2029-12-31 40 25 0.02"},
		{"nor is 101", nil, quarters("2029-01-01", "2029-03-22", "2029-07-01", "2029-09-19"), "none"},
		{"an unreadable end", nil, quarters("2029-01-01", "2029-03-22", "2029-06", "2029-09-18"), "none"},
		{"three quarters are no year", nil, quarters("2029-03-31", "2029-06-30", "2029-09-30"), "none"},
	} {
		if got := at(tc.annual, tc.interim); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	q := quarters("2029-03-31", "2029-06-30", "2029-09-30", "2029-12-31")
	q[1].DividendsPaid = nil // one quarter unknown: the sum is unknown, never three quarters' sum
	if got := at(nil, q); got != "2029-12-31 - - 10" {
		t.Errorf("a missing quarter: %s", got)
	}
}

func TestWhichTwelveMonthsAreUsed(t *testing.T) {
	stmts := func(end string, payout float64) *broker.Statements {
		return &broker.Statements{Annual: []broker.StatementRow{{PeriodEnd: end, FiscalYear: 2029, FCF: fp(100), DividendsPaid: fp(payout)}}}
	}
	sec := func(end string, payout float64) *edgar.FactsDoc {
		return &edgar.FactsDoc{Annual: []edgar.FactRow{{PeriodEnd: end, FCF: fp(100), DividendsPaid: fp(payout)}}}
	}
	vend := func(end string, payout float64) *eulerpool.Dossier {
		return &eulerpool.Dossier{Ratios: eulerpool.Ratios{FCFPayoutRatio: fp(payout)}, TTM: &eulerpool.Period{PeriodEnd: end}}
	}
	// The run date is 2030-03-08; 200 days before it is 2029-08-20.
	for _, tc := range []struct {
		name     string
		in       Inputs
		want     float64
		kind     string
		look     bool
		disagree string
	}{
		{"200 days old is fresh", Inputs{Connector: broker.Blocks{Statements: stmts("2029-08-20", 50)}, Vendor: vend("2029-12-31", 51)}, 50, Connector, false, ""},
		{"201 is not", Inputs{Connector: broker.Blocks{Statements: stmts("2029-08-19", 50)}, Vendor: vend("2029-12-31", 51)}, 51, Vendor, false, ""},
		{"all old: the latest, said", Inputs{Connector: broker.Blocks{Statements: stmts("2028-12-31", 50)}, SEC: sec("2029-06-30", 60), Vendor: vend("2029-03-31", 60)}, 60, SEC, true, "broker.yaml statements (fiscal year 2029) twelve months to 2028-12-31 50 60"},
		{"all as old: the first in order", Inputs{Connector: broker.Blocks{Statements: stmts("2028-12-31", 50)}, SEC: sec("2028-12-31", 51)}, 50, Connector, true, ""},
		{"within 10%", Inputs{SEC: sec("2029-12-31", 90), Vendor: vend("2029-12-31", 100)}, 90, SEC, false, ""},
		{"over it", Inputs{SEC: sec("2029-12-31", 89.9), Vendor: vend("2029-12-31", 100)}, 89.9, SEC, false, "financial_data.yaml ratios twelve months to 2029-12-31 100 89.9"},
		{"two points", Inputs{SEC: sec("2029-12-31", 5), Vendor: vend("2029-12-31", 7)}, 5, SEC, false, ""},
		{"over two points", Inputs{SEC: sec("2029-12-31", 5), Vendor: vend("2029-12-31", 7.1)}, 5, SEC, false, "financial_data.yaml ratios twelve months to 2029-12-31 7.1 5"},
		{"a source the order leaves out", Inputs{SEC: sec("2029-12-31", 5), Vendor: vend("2029-12-31", 70), Order: Order{BlockStatements: {Vendor}}}, 70, Vendor, false, ""},
		{"another order", Inputs{SEC: sec("2029-12-31", 69), Vendor: vend("2029-12-31", 70), Order: Order{BlockStatements: {Vendor, SEC}}}, 70, Vendor, false, ""},
		{"a second provider beside it", Inputs{Connector: broker.Blocks{Statements: stmts("2029-12-31", 50), Second: &broker.Blocks{Statements: stmts("2029-12-31", 60)}}}, 50, Connector, false, "broker.yaml (second provider) statements (fiscal year 2029) twelve months to 2029-12-31 60 50"},
		{"no connector in the order: no second either", Inputs{Vendor: vend("2029-12-31", 50), Connector: broker.Blocks{Second: &broker.Blocks{Statements: stmts("2029-12-31", 60)}}, Order: Order{BlockStatements: {Vendor}}}, 50, Vendor, false, ""},
	} {
		tc.in.AsOf = asOf
		r, ok := TrailingRatios(tc.in)[FieldFCFPayout]
		if !ok {
			t.Errorf("%s: nothing", tc.name)
			continue
		}
		var ds []string
		for _, d := range r.Origin.SourcesDisagree {
			ds = append(ds, fmt.Sprint(d.Source, " ", d.Period, " ", d.Value, " ", d.Chosen))
		}
		if *r.Value != tc.want || r.Origin.Kind != tc.kind || (r.Origin.NeedsLook != "") != tc.look || strings.Join(ds, "; ") != tc.disagree {
			t.Errorf("%s: %v %+v, disagree %q", tc.name, *r.Value, r.Origin, ds)
		}
	}
	if ratioAbs(FieldDebtToFCF) != 0.2 {
		t.Error("the tolerance on debt/FCF")
	}
	v := vend("2029-12-31", 50)
	v.AsOf, v.SectionsAsOf = "2030-01-01", map[string]string{eulerpool.SectionQuarterly: "2030-02-01"}
	if o := TrailingRatios(Inputs{Vendor: v, AsOf: asOf})[FieldFCFPayout].Origin; o.AsOf != "2030-02-01" || o.Years != 1 {
		t.Errorf("%+v", o)
	}
	if r := TrailingRatios(Inputs{AsOf: asOf}); r != nil {
		t.Errorf("%+v", r)
	}
}

func TestMonthlyClosesFromEitherSource(t *testing.T) {
	v := &eulerpool.Dossier{AsOf: "2030-03-01"}
	v.Price.MonthlyCloses = map[string]float64{"2029-02": 12, "2027-03": 10, "2028-01": 11}
	s, ok := MonthlyCloses(Inputs{Vendor: v}, 0)
	want := Series{Origin: Origin{Source: "financial_data.yaml price.monthly_closes", Kind: Vendor, By: "eulerpool", AsOf: "2030-03-01", Years: 1, From: "2027-03", To: "2029-02"}, Adjusted: broker.AdjustedUnknown,
		Closes: []returns.Close{{Month: "2027-03", Close: 10}, {Month: "2028-01", Close: 11}, {Month: "2029-02", Close: 12}}}
	if !ok || !reflect.DeepEqual(s, want) {
		t.Errorf("%+v", s)
	}
	v.Price.MonthlyCloses["2029-03"] = 13 // two whole years now
	p := &broker.PriceHistory{Interval: " Month ", Adjusted: "split", Closes: []broker.DatedClose{{Date: "2028-12-10", Close: 5}, {Date: "2028-12-29", Close: 6}, {Date: "2029-12", Close: 7}, {Date: "2030-01-31", Close: 0}, {Date: "2030", Close: 9}}}
	in := Inputs{Connector: broker.Blocks{PriceHistory: p}, Vendor: v}
	if s, _ := MonthlyCloses(in, 1); s.Origin.Kind != Connector || s.Origin.Years != 1 || s.Origin.From != "2028-12" || s.Origin.To != "2029-12" || s.Adjusted != broker.AdjustedSplit || !reflect.DeepEqual(s.Closes, []returns.Close{{Month: "2028-12", Close: 6}, {Month: "2029-12", Close: 7}}) {
		t.Errorf("%+v", s)
	}
	if s, _ := MonthlyCloses(in, 2); s.Origin.Kind != Vendor || s.Origin.Years != 2 || s.Origin.NeedsLook != "" {
		t.Errorf("two years: %+v", s.Origin)
	}
	if s, _ := MonthlyCloses(in, 3); s.Origin.Kind != Vendor || s.Origin.NeedsLook != "only 2 years from financial_data.yaml price.monthly_closes" {
		t.Errorf("three years: %+v", s.Origin)
	}
	p.Closes = p.Closes[3:]
	if _, ok := MonthlyCloses(Inputs{Connector: in.Connector}, 0); ok {
		t.Error("a series with no usable close")
	}
	p.Closes = []broker.DatedClose{{Date: "2029-12-31", Close: 5}}
	if s, ok := MonthlyCloses(Inputs{Connector: in.Connector}, 0); !ok || s.Origin.Years != 0 || s.Origin.NeedsLook != "" {
		t.Errorf("one month: %+v", s.Origin)
	}
}

func TestTheOrderFileAndTheRest(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("sources:\n  statements: [' SEC ', sec, Eulerpool]\n  price_history: []\n")
	o, err := LoadOrder(dir)
	if err != nil || strings.Join(o.For(BlockStatements), ",") != "sec,eulerpool" || strings.Join(o.For(BlockPrices), ",") != "connector,sec,eulerpool" {
		t.Errorf("%v %v", o, err)
	}
	write("sources: [")
	if _, err := LoadOrder(dir); err == nil {
		t.Error("an unreadable config was taken for no order")
	}
	if err := os.Mkdir(filepath.Join(dir, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "d", "config.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrder(filepath.Join(dir, "d")); err == nil {
		t.Error("a config that cannot be read was taken for no order")
	}
	conn := broker.Blocks{Statements: &broker.Statements{}}
	for _, tc := range []struct {
		in   Inputs
		want bool
	}{
		{Inputs{}, true}, {Inputs{SEC: &edgar.FactsDoc{}}, true}, {Inputs{Connector: conn}, false},
		{Inputs{SEC: &edgar.FactsDoc{Annual: make([]edgar.FactRow, 1)}}, false}, {Inputs{SEC: &edgar.FactsDoc{Quarterly: make([]edgar.FactRow, 1)}}, false},
	} {
		if tc.in.OnlyVendor() != tc.want {
			t.Errorf("%+v: %v", tc.in, !tc.want)
		}
	}
	for d, want := range map[Disagreement]string{
		{Source: "a", Period: "FY2029", Value: 1.25, Chosen: 2}: "a says 1.25 for FY2029 against 2",
		{Source: "a", Value: 100, Chosen: 0.33338}:              "a says 100 against 0.3334",
	} {
		if d.String() != want {
			t.Errorf("%q, want %q", d.String(), want)
		}
	}
}

// The first row is a half year: only the other sources' year ends, whichever they are, say so.
func TestAnySourcesYearEndsDecide(t *testing.T) {
	ends := []string{"2028-06-30", "2028-12-31", "2029-06-30", "2029-12-31"}
	conn, sec := &broker.Statements{}, &edgar.FactsDoc{}
	for _, e := range ends {
		conn.Annual = append(conn.Annual, broker.StatementRow{PeriodEnd: e})
		sec.Annual = append(sec.Annual, edgar.FactRow{PeriodEnd: e})
	}
	good := []string{"2027-12-31", "2028-12-31", "2029-12-31"}
	goodConn, goodSEC := &broker.Statements{}, &edgar.FactsDoc{}
	for _, e := range good {
		goodConn.Annual = append(goodConn.Annual, broker.StatementRow{PeriodEnd: e})
		goodSEC.Annual = append(goodSEC.Annual, edgar.FactRow{PeriodEnd: e})
	}
	if s := AllStatements(Inputs{Connector: broker.Blocks{Statements: conn}, SEC: goodSEC})[0]; annualEnds(s) != "2028-12-31 2029-12-31" {
		t.Errorf("the SEC's ends: %s", annualEnds(s))
	}
	if s := AllStatements(Inputs{Connector: broker.Blocks{Statements: goodConn}, SEC: sec})[1]; annualEnds(s) != "2028-12-31 2029-12-31" {
		t.Errorf("the connector's ends: %s", annualEnds(s))
	}
}
