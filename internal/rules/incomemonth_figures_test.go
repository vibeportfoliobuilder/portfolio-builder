package rules

// incomemonth_figures_test.go - the calendar's windows at their first and last day, and every figure of a
// two-line year worked out by hand.

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestTheCalendarWindowsAtTheirEdges(t *testing.T) {
	// calToday is 2030-12-20.
	for _, tc := range []struct {
		paid              string
		trailing, declare bool
	}{
		{"2029-12-20", false, false}, {"2029-12-21", true, false}, {"2030-12-19", true, false},
		{"2030-12-20", true, true}, {"2030-12-21", false, true}, {"2031-12-19", false, true}, {"2031-12-20", false, false},
	} {
		row := []DatedPayment{pay("", tc.paid, 1)}
		for name, s := range map[string]CalendarSources{"ledger": {Ledger: row, LedgerSource: "here"}, "connector": {Connector: row, ConnectorSource: "here"}, "declared": {Declared: row, DeclaredSource: "here"}} {
			want := tc.trailing
			if name == "declared" {
				want = tc.declare
			}
			c := LineCalendar("TSTA", s, calToday)
			if got := len(c.Payments) == 1; got != want || want && (c.Source != "here" || c.Payments[0].Date != tc.paid || c.Payments[0].Flags != nil || *c.Payments[0].PerShare != 1) {
				t.Errorf("%s paid %s: %+v, want placed %v", name, tc.paid, c, want)
			}
		}
	}
}

func TestWhereAPaymentsDateComesFrom(t *testing.T) {
	est := pay("2030-03-10", "2030-04-02", 1)
	est.Estimated = true
	s := CalendarSources{
		Ledger:    []DatedPayment{pay("2030-09-10T00:00:00Z", "", 1), pay("2030-06-10", "", 1), est, pay("2030-01-15", "", 1), pay("not a date", "", 1), pay("", "", 1)},
		Connector: []DatedPayment{pay("2030-09-10", "2030-10-01", 1), pay("2030-01-15", "", 1)},
		Declared:  []DatedPayment{pay("2030-06-10", "2030-07-01", 1)},
	}
	want := []CalendarPayment{
		{Month: 1, Date: "2030-01-15", PerShare: p(1), Flags: []string{FlagMonthFromExDate}},
		{Month: 4, Date: "2030-04-02", PerShare: p(1), Flags: []string{FlagEstimated}},
		{Month: 7, Date: "2030-07-01", PerShare: p(1), Flags: []string{FlagPayDateMatched}},
		{Month: 10, Date: "2030-10-01", PerShare: p(1), Flags: []string{FlagPayDateMatched}},
	}
	if c := LineCalendar("TSTA", s, calToday); !reflect.DeepEqual(c.Payments, want) {
		t.Errorf("%+v", c.Payments)
	}
	// A connector's own row is not filled from another row.
	s.Ledger, s.Connector = nil, []DatedPayment{pay("2030-06-10", "", 1)}
	if c := LineCalendar("TSTA", s, calToday); c.Payments[0].Month != 6 {
		t.Errorf("%+v", c.Payments)
	}
}

// More than twice the usual payment is a possible special: twice is not.
func TestTheSpecialPaymentLimit(t *testing.T) {
	for _, tc := range []struct {
		amounts []float64
		want    []float64
	}{
		{[]float64{1, 1, 2}, nil},
		{[]float64{1, 1, 2.01}, []float64{2.01}},
		{[]float64{3, 1, 1, 3}, nil},              // the usual payment is 2
		{[]float64{1, 1, 3, 1}, []float64{3}},     // 1
		{[]float64{1, 2, 3, 5.1}, []float64{5.1}}, // 2.5
		{[]float64{1, 2, 3, 4.9}, nil},
	} {
		var ps []DatedPayment
		for i, a := range tc.amounts {
			ps = append(ps, pay("", "2030-0"+string(rune('1'+i))+"-10", a))
		}
		ps = append(ps, DatedPayment{PayDate: "2030-09-10"}) // no amount: not counted, not flagged
		var got []float64
		for _, x := range LineCalendar("TSTA", ledger(ps...), calToday).Payments {
			if slices.Contains(x.Flags, FlagPossibleSpecial) {
				got = append(got, *x.PerShare)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%v: %v, want %v", tc.amounts, got, tc.want)
		}
	}
}

func TestEveryFigureOfAYearByMonth(t *testing.T) {
	// Income shares: A 60×4 = 240, B 40×2 = 80, C 40×2 = 80, so 60, 20 and 20% of 1200. A pays 1 and 3; B
	// pays twice with one amount missing; C has no calendar.
	r := incomeReport(LineReport{Ticker: "TSTA", WeightPct: 60, NetYieldPct: p(4)}, LineReport{Ticker: "TSTB", WeightPct: 40, NetYieldPct: p(2)}, LineReport{Ticker: "TSTC", WeightPct: 40, NetYieldPct: p(2)})
	r.AddIncomeByMonth([]Calendar{
		LineCalendar("", ledger(pay("", "2030-02-05", 1), pay("", "2030-08-05", 3)), calToday),
		LineCalendar("", ledger(pay("", "2030-02-20", 1), DatedPayment{ExDate: "2030-11-20"}), calToday),
	}, 120)
	ib := r.IncomeByMonth
	type month struct{ net, share float64 }
	want := map[int]month{2: {300, 25}, 8: {540, 45}, 11: {120, 10}}
	for i, m := range ib.Months {
		if w := want[i+1]; m.Month != i+1 || *m.NetIncome != w.net || m.SharePct != w.share {
			t.Errorf("%s: %v %v, want %+v", m.Name, *m.NetIncome, m.SharePct, w)
		}
	}
	if want := []MonthLine{{Ticker: "TSTA", NetIncome: p(180), SharePct: 15, Date: "2030-02-05"}, {Ticker: "TSTB", NetIncome: p(120), SharePct: 10, Date: "2030-02-20"}}; !reflect.DeepEqual(ib.Months[1].Lines, want) {
		t.Errorf("February %+v", ib.Months[1].Lines)
	}
	if want := []MonthLine{{Ticker: "TSTB", NetIncome: p(120), SharePct: 10, Date: "2030-11-20", Flags: []string{FlagMonthFromExDate}}}; !reflect.DeepEqual(ib.Months[10].Lines, want) {
		t.Errorf("November %+v", ib.Months[10].Lines)
	}
	if !reflect.DeepEqual(*ib.MaxMonth, MonthExtreme{Month: 8, Name: "Aug", NetIncome: p(540), SharePct: 45}) || !reflect.DeepEqual(*ib.MinMonth, MonthExtreme{Month: 1, Name: "Jan", NetIncome: p(0)}) {
		t.Errorf("min %+v, max %+v", ib.MinMonth, ib.MaxMonth)
	}
	// A month exactly on the target is not below it.
	if !slices.Equal(ib.MonthsBelowTarget, []int{1, 3, 4, 5, 6, 7, 9, 10, 12}) || *ib.TargetMonthly != 120 || ib.Currency != "XTS" {
		t.Errorf("below %v of %v %s", ib.MonthsBelowTarget, *ib.TargetMonthly, ib.Currency)
	}
	if *ib.UnplacedPct != 20 || !slices.Equal(ib.UnplacedLines, []string{"TSTC"}) || len(ib.Notes) != 1 || !strings.HasPrefix(ib.Notes[0], "20.0% of the income has no calendar") || len(ib.Gaps) != 0 {
		t.Errorf("unplaced %v %v, notes %q, gaps %q", *ib.UnplacedPct, ib.UnplacedLines, ib.Notes, ib.Gaps)
	}
	if len(ib.Calendars) != 3 || ib.Calendars[0].Ticker != "TSTA" || len(ib.Calendars[0].Notes) != 0 || !strings.Contains(strings.Join(ib.Calendars[1].Notes, ""), "split equally") || !strings.Contains(strings.Join(ib.Calendars[2].Notes, ""), "no calendar") {
		t.Errorf("calendars %+v", ib.Calendars)
	}
}

func TestAYearWithNoMonthsToShow(t *testing.T) {
	// Every line unplaced: no lowest or highest month. No income known: said, and nothing else.
	r := incomeReport(LineReport{Ticker: "TSTA", WeightPct: 100, NetYieldPct: p(4)})
	r.AddIncomeByMonth(nil, 0)
	if ib := r.IncomeByMonth; ib.MinMonth != nil || ib.MaxMonth != nil || *ib.UnplacedPct != 100 || ib.TargetMonthly != nil {
		t.Errorf("%+v", ib)
	}
	r = incomeReport(LineReport{Ticker: "TSTA", WeightPct: 100}, LineReport{Ticker: "TSTB", NetYieldPct: p(0)})
	r.AddIncomeByMonth(nil, 100)
	if ib := r.IncomeByMonth; len(ib.Months) != 12 || ib.UnplacedPct != nil || len(ib.Gaps) != 1 || !strings.Contains(ib.Gaps[0], "DATA UNAVAILABLE") || !strings.Contains(ib.Notes[0], "TSTA") || len(ib.Notes) != 1 {
		t.Errorf("%+v", ib)
	}
}
