package rules

// incomemonth_test.go - income by calendar month on made-up calendars.

import (
	"slices"
	"strings"
	"testing"
	"time"
)

var calToday = time.Date(2030, 12, 20, 0, 0, 0, 0, time.UTC)

func pay(ex, paid string, dps float64) DatedPayment {
	return DatedPayment{ExDate: ex, PayDate: paid, PerShare: p(dps)}
}

func ledger(ps ...DatedPayment) CalendarSources {
	return CalendarSources{Ledger: ps, LedgerSource: "financial_data.yaml dividend_history.payments",
		DeclaredSource: "broker.yaml upcoming_events[].payment_date", ConnectorSource: "broker.yaml dividend_payments"}
}

func months(c Calendar) []int {
	var out []int
	for _, p := range c.Payments {
		out = append(out, p.Month)
	}
	return out
}

// incomeReport is a check of made-up lines: ticker → weight and net yield, 1200 of year-1 income.
func incomeReport(lines ...LineReport) *Report {
	return &Report{Currency: "XTS", Lines: lines, Path: []YearRow{{Year: 2031, NetIncome: 1200}}}
}

func TestAQuarterlyPayerFillsFourMonths(t *testing.T) {
	c := LineCalendar("TSTQ", ledger(
		pay("2029-11-10", "2029-12-01", 0.5), // outside the trailing year
		pay("2030-02-10", "2030-03-01", 0.5), pay("2030-05-10", "2030-06-01", 0.5),
		pay("2030-08-10", "2030-09-01", 0.5), pay("2030-11-10", "2030-12-01", 0.5),
		pay("2030-12-15", "2031-01-05", 0.5), // declared, paid after today
	), calToday)
	if got := months(c); !slices.Equal(got, []int{3, 6, 9, 12}) || c.Source != "financial_data.yaml dividend_history.payments" {
		t.Fatalf("months %v source %q", got, c.Source)
	}
	r := incomeReport(LineReport{Ticker: "TSTQ", WeightPct: 100, NetYieldPct: p(4)})
	r.AddIncomeByMonth([]Calendar{c}, 0)
	ib := r.IncomeByMonth
	for _, m := range ib.Months {
		want := 0.0
		if m.Month%3 == 0 {
			want = 300
		}
		if m.NetIncome == nil || *m.NetIncome != want {
			t.Errorf("%s: %v, want %v", m.Name, m.NetIncome, want)
		}
	}
	if ib.MinMonth == nil || ib.MinMonth.Month != 1 || ib.MaxMonth == nil || ib.MaxMonth.Month != 3 || *ib.UnplacedPct != 0 {
		t.Errorf("min %+v max %+v unplaced %v", ib.MinMonth, ib.MaxMonth, ib.UnplacedPct)
	}
	if !strings.Contains(ib.Basis, "yoc_path[0].net_income") {
		t.Errorf("basis %q", ib.Basis)
	}
}

func TestTheExDateFallbackIsFlagged(t *testing.T) {
	c := LineCalendar("TSTX", ledger(pay("2030-04-10", "", 1), pay("2030-10-10", "", 1)), calToday)
	if got := months(c); !slices.Equal(got, []int{4, 10}) {
		t.Fatalf("months %v", got)
	}
	for _, x := range c.Payments {
		if !slices.Contains(x.Flags, FlagMonthFromExDate) {
			t.Errorf("payment %+v not flagged", x)
		}
	}
	// A broker.yaml row with the same ex date supplies the pay date.
	s := ledger(pay("2030-04-10", "", 1))
	s.Declared = []DatedPayment{{ExDate: "2030-04-10", PayDate: "2030-05-02"}}
	c = LineCalendar("TSTX", s, calToday)
	if len(c.Payments) != 1 || c.Payments[0].Month != 5 || !slices.Contains(c.Payments[0].Flags, FlagPayDateMatched) {
		t.Errorf("matched %+v", c.Payments)
	}
}

func TestAFundWithNoCalendarIsUnplaced(t *testing.T) {
	stock := LineCalendar("TSTS", ledger(pay("2030-05-10", "2030-06-01", 1)), calToday)
	r := incomeReport(LineReport{Ticker: "TSTS", WeightPct: 50, NetYieldPct: p(3)}, LineReport{Ticker: "TSTF", Kind: KindETFDist, WeightPct: 50, NetYieldPct: p(1)},
		LineReport{Ticker: "TSTU", WeightPct: 0, NetYieldPct: nil})
	r.AddIncomeByMonth([]Calendar{stock, {Ticker: "TSTF"}, {}}, 800)
	ib := r.IncomeByMonth
	if ib.UnplacedPct == nil || *ib.UnplacedPct != 25 || !slices.Equal(ib.UnplacedLines, []string{"TSTF"}) {
		t.Errorf("unplaced %v %v", ib.UnplacedPct, ib.UnplacedLines)
	}
	if jun := ib.Months[5]; *jun.NetIncome != 900 || jun.SharePct != 75 {
		t.Errorf("June %+v", jun)
	}
	// Every month but June is below the target.
	if len(ib.MonthsBelowTarget) != 11 || slices.Contains(ib.MonthsBelowTarget, 6) {
		t.Errorf("below target %v", ib.MonthsBelowTarget)
	}
	if !strings.Contains(strings.Join(ib.Notes, " "), "TSTU") {
		t.Errorf("unknown yield not named: %v", ib.Notes)
	}
}

func TestTheDividendPaymentsPath(t *testing.T) {
	s := ledger()
	s.ConnectorSource = "broker.yaml dividend_payments (example-connector)"
	s.Connector = []DatedPayment{pay("2030-01-20", "2030-02-05", 0.2), pay("2030-07-20", "2030-08-05", 0.3), pay("2028-07-20", "2028-08-05", 0.3)}
	c := LineCalendar("TSTF", s, calToday)
	if got := months(c); !slices.Equal(got, []int{2, 8}) || !strings.Contains(c.Source, "dividend_payments") {
		t.Fatalf("months %v source %q", got, c.Source)
	}
	r := incomeReport(LineReport{Ticker: "TSTF", WeightPct: 100, NetYieldPct: p(2)})
	r.AddIncomeByMonth([]Calendar{c}, 0)
	if feb, aug := r.IncomeByMonth.Months[1], r.IncomeByMonth.Months[7]; *feb.NetIncome != 480 || *aug.NetIncome != 720 {
		t.Errorf("split by DPS: Feb %v Aug %v", *feb.NetIncome, *aug.NetIncome)
	}
	// The connector's ledger comes before a single declared payment, which alone would place
	// one month; without the ledger the declared row is used, with a note.
	s.Declared = []DatedPayment{{ExDate: "2031-01-10", PayDate: "2031-01-25", PerShare: p(0.25)}}
	if c := LineCalendar("TSTF", s, calToday); !slices.Equal(months(c), []int{2, 8}) {
		t.Errorf("ledger hidden by a declared row: %+v", c)
	}
	s.Connector = nil
	if c := LineCalendar("TSTF", s, calToday); len(c.Payments) != 1 || c.Payments[0].Month != 1 || len(c.Notes) == 0 {
		t.Errorf("declared %+v", c)
	}
}

func TestASpecialPaymentIsFlaggedAndKept(t *testing.T) {
	c := LineCalendar("TSTP", ledger(pay("2030-02-10", "2030-03-01", 0.5), pay("2030-05-10", "2030-06-01", 0.5),
		pay("2030-08-10", "2030-09-01", 0.5), pay("2030-09-10", "2030-10-01", 2)), calToday)
	if len(c.Payments) != 4 {
		t.Fatalf("payments %+v", c.Payments)
	}
	for _, x := range c.Payments {
		if got := slices.Contains(x.Flags, FlagPossibleSpecial); got != (x.Month == 10) {
			t.Errorf("%+v", x)
		}
	}
	r := incomeReport(LineReport{Ticker: "TSTP", WeightPct: 100, NetYieldPct: p(5)})
	r.AddIncomeByMonth([]Calendar{c}, 0)
	if oct := r.IncomeByMonth.Months[9]; oct.NetIncome == nil || *oct.NetIncome < 685 || *oct.NetIncome > 686 || !slices.Contains(oct.Lines[0].Flags, FlagPossibleSpecial) {
		t.Errorf("October %+v", oct)
	}
}

func TestIncomeByMonthWithNoAmountsCarriesShares(t *testing.T) {
	c := LineCalendar("TSTQ", ledger(pay("2030-05-10", "2030-06-01", 1)), calToday)
	r := &Report{Currency: "XTS", Lines: []LineReport{{Ticker: "TSTQ", WeightPct: 100, NetYieldPct: p(4)}}}
	r.AddIncomeByMonth([]Calendar{c}, 500)
	ib := r.IncomeByMonth
	if ib.Months[5].NetIncome != nil || ib.Months[5].SharePct != 100 || len(ib.Gaps) < 2 {
		t.Errorf("%+v gaps %v", ib.Months[5], ib.Gaps)
	}
}
