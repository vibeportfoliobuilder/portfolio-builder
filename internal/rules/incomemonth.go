package rules

// incomemonth.go - income by calendar month for pb portfolio check: each paying line's year-1 net
// income spread over the months it pays in, split by each payment's share of the line's trailing
// twelve months of dividends per share. Reported, judged by nothing.

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Payment flags.
const (
	FlagMonthFromExDate = "month_from_ex_date" // no pay date: the ex-date month is used
	FlagPossibleSpecial = "possible_special"   // over 2× the median of the line's payments, kept
	FlagEstimated       = "estimated"          // a connector's projected row, not declared or paid
	FlagPayDateMatched  = "pay_date_from_broker_yaml"
)

// DatedPayment is one payment as a source states it; PerShare is nil when not stated.
type DatedPayment struct {
	ExDate    string
	PayDate   string
	PerShare  *float64
	Estimated bool
}

// CalendarSources are a line's dividend calendars, in the order they are tried: the vendor's
// ledger (financial_data.yaml dividend_history.payments), a connector's ledger (broker.yaml
// dividend_payments) and the broker's declared payments (broker.yaml upcoming_events rows with a
// payment_date). Each Source names the file and field.
type CalendarSources struct {
	Ledger          []DatedPayment
	LedgerSource    string
	Declared        []DatedPayment
	DeclaredSource  string
	Connector       []DatedPayment
	ConnectorSource string
}

// Calendar is one line's payments over a year; no payments means unplaced.
type Calendar struct {
	Ticker   string            `yaml:"ticker" json:"ticker"`
	Source   string            `yaml:"source,omitempty" json:"source,omitempty"`
	Payments []CalendarPayment `yaml:"payments,omitempty" json:"payments,omitempty"`
	Notes    []string          `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// CalendarPayment is one payment placed in a month (1-12).
type CalendarPayment struct {
	Month    int      `yaml:"month" json:"month"`
	Date     string   `yaml:"date" json:"date"`
	PerShare *float64 `yaml:"per_share,omitempty" json:"per_share,omitempty"`
	Flags    []string `yaml:"flags,omitempty" json:"flags,omitempty"`
}

// LineCalendar picks a line's calendar: the first source with a payment in its window. The two
// ledgers are read over the trailing twelve months to today (by pay date, else the ex date,
// flagged); the declared payments over the next twelve. A ledger row with no pay date takes one
// from a broker.yaml row with the same ex date.
func LineCalendar(ticker string, s CalendarSources, today time.Time) Calendar {
	c := Calendar{Ticker: ticker}
	lo, now, hi := today.AddDate(-1, 0, 0).Format(time.DateOnly), today.Format(time.DateOnly), today.AddDate(1, 0, 0).Format(time.DateOnly)
	payDates := map[string]string{}
	for _, p := range slices.Concat(s.Declared, s.Connector) {
		if p.ExDate != "" && p.PayDate != "" {
			payDates[day(p.ExDate)] = day(p.PayDate)
		}
	}
	trailing := func(ps []DatedPayment, fill bool) []CalendarPayment {
		var out []CalendarPayment
		for _, p := range ps {
			date, flags := day(p.PayDate), []string(nil)
			if date == "" && fill && payDates[day(p.ExDate)] != "" {
				date, flags = payDates[day(p.ExDate)], []string{FlagPayDateMatched}
			}
			if date == "" {
				date, flags = day(p.ExDate), []string{FlagMonthFromExDate}
			}
			if date == "" || date <= lo || date > now {
				continue
			}
			if p.Estimated {
				flags = append(flags, FlagEstimated)
			}
			out = append(out, placed(date, p.PerShare, flags))
		}
		return out
	}
	// The vendor's ledger first, then the connector's fuller ledger, then the broker's declared
	// rows: a single declared payment must not hide a twelve-month ledger.
	var declared []CalendarPayment
	for _, p := range s.Declared {
		if d := day(p.PayDate); d != "" && d >= now && d < hi {
			declared = append(declared, placed(d, p.PerShare, nil))
		}
	}
	if ps := trailing(s.Ledger, true); len(ps) > 0 {
		c.Source, c.Payments = s.LedgerSource, ps
	} else if ps := trailing(s.Connector, false); len(ps) > 0 {
		c.Source, c.Payments = s.ConnectorSource, ps
	} else if len(declared) > 0 {
		c.Source, c.Payments = s.DeclaredSource, declared
		c.Notes = append(c.Notes, fmt.Sprintf("declared payments only (%d in the next 12 months): the calendar may be partial", len(declared)))
	}
	sort.SliceStable(c.Payments, func(i, j int) bool { return c.Payments[i].Date < c.Payments[j].Date })
	// A payment far over the line's usual one is flagged, never dropped.
	var known []float64
	for _, p := range c.Payments {
		if p.PerShare != nil {
			known = append(known, *p.PerShare)
		}
	}
	if med := median(known); med > 0 {
		for i, p := range c.Payments {
			if p.PerShare != nil && *p.PerShare > 2*med {
				c.Payments[i].Flags = append(c.Payments[i].Flags, FlagPossibleSpecial)
			}
		}
	}
	return c
}

func placed(date string, perShare *float64, flags []string) CalendarPayment {
	m, _ := monthIndex(date)
	return CalendarPayment{Month: m%12 + 1, Date: date, PerShare: perShare, Flags: flags}
}

// day is the YYYY-MM-DD part of a date or timestamp; "" when it is none.
func day(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 10 {
		return ""
	}
	if _, err := time.Parse(time.DateOnly, s[:10]); err != nil {
		return ""
	}
	return s[:10]
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// IncomeByMonth is the report's income_by_month block, in the allocation's currency.
type IncomeByMonth struct {
	Currency          string        `yaml:"currency" json:"currency"`
	Basis             string        `yaml:"basis" json:"basis"`
	Months            []MonthIncome `yaml:"months" json:"months"`
	MinMonth          *MonthExtreme `yaml:"min_month,omitempty" json:"min_month,omitempty"`
	MaxMonth          *MonthExtreme `yaml:"max_month,omitempty" json:"max_month,omitempty"`
	UnplacedPct       *float64      `yaml:"unplaced_pct,omitempty" json:"unplaced_pct,omitempty"`
	UnplacedLines     []string      `yaml:"unplaced_lines,omitempty" json:"unplaced_lines,omitempty"`
	TargetMonthly     *float64      `yaml:"target_monthly,omitempty" json:"target_monthly,omitempty"`
	MonthsBelowTarget []int         `yaml:"months_below_target,omitempty" json:"months_below_target,omitempty"`
	Calendars         []Calendar    `yaml:"calendars" json:"calendars"`
	Gaps              []string      `yaml:"gaps,omitempty" json:"gaps,omitempty"`
	Notes             []string      `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// MonthIncome is one calendar month: net income (absent with no year-1 income), its share of the
// year's net income, and the lines paying in it.
type MonthIncome struct {
	Month     int         `yaml:"month" json:"month"`
	Name      string      `yaml:"name" json:"name"`
	NetIncome *float64    `yaml:"net_income,omitempty" json:"net_income,omitempty"`
	SharePct  float64     `yaml:"share_pct" json:"share_pct"`
	Lines     []MonthLine `yaml:"lines,omitempty" json:"lines,omitempty"`
}

// MonthLine is one line's payment in a month.
type MonthLine struct {
	Ticker    string   `yaml:"ticker" json:"ticker"`
	NetIncome *float64 `yaml:"net_income,omitempty" json:"net_income,omitempty"`
	SharePct  float64  `yaml:"share_pct" json:"share_pct"`
	Date      string   `yaml:"date" json:"date"`
	Flags     []string `yaml:"flags,omitempty" json:"flags,omitempty"`
}

// MonthExtreme is the lowest or highest month.
type MonthExtreme struct {
	Month     int      `yaml:"month" json:"month"`
	Name      string   `yaml:"name" json:"name"`
	NetIncome *float64 `yaml:"net_income,omitempty" json:"net_income,omitempty"`
	SharePct  float64  `yaml:"share_pct" json:"share_pct"`
}

// IncomeMonthBasis says how the months are filled.
const IncomeMonthBasis = "year-1 net income (yoc_path[0].net_income) per line by its share of the net yield, split across the line's payments by each payment's share of its trailing-12-month dividends per share"

// AddIncomeByMonth spreads the year-1 net income over the calendar months. cals are the lines'
// calendars in the allocation's order; targetMonthly (0: unset) lists the months below it.
func (r *Report) AddIncomeByMonth(cals []Calendar, targetMonthly float64) {
	ib := &IncomeByMonth{Currency: r.Currency, Basis: IncomeMonthBasis}
	r.IncomeByMonth = ib
	var year1 *float64
	if len(r.Path) > 0 {
		v := r.Path[0].NetIncome
		year1 = &v
	} else {
		ib.Gaps = append(ib.Gaps, "net_income: no year-1 income (no start amount or monthly contribution): months carry shares only")
	}
	share := make([]float64, len(r.Lines))
	var total float64
	var unknown []string
	for i, l := range r.Lines {
		if l.NetYieldPct == nil {
			unknown = append(unknown, l.Ticker)
			continue
		}
		share[i] = l.WeightPct * *l.NetYieldPct
		total += share[i]
	}
	if len(unknown) > 0 {
		ib.Notes = append(ib.Notes, "yield unknown, left out of every month: "+strings.Join(unknown, ", "))
	}
	for m := 1; m <= 12; m++ {
		ib.Months = append(ib.Months, MonthIncome{Month: m, Name: time.Month(m).String()[:3]})
	}
	if total <= 0 {
		ib.Gaps = append(ib.Gaps, "no line has a known net income: DATA UNAVAILABLE")
		return
	}
	amount := func(pct float64) *float64 {
		if year1 == nil {
			return nil
		}
		return round2(*year1 * pct / 100)
	}
	var unplaced float64
	monthPct := make([]float64, 13)
	for i := range r.Lines {
		if share[i] <= 0 {
			continue
		}
		linePct := share[i] / total * 100
		var c Calendar
		if i < len(cals) {
			c = cals[i]
		}
		c.Ticker = r.Lines[i].Ticker
		if len(c.Payments) == 0 {
			unplaced += linePct
			ib.UnplacedLines = append(ib.UnplacedLines, c.Ticker)
			c.Notes = append(c.Notes, "no calendar: no dividend_history.payments, upcoming_events payment_date or dividend_payments row in the window")
			ib.Calendars = append(ib.Calendars, c)
			continue
		}
		weights, equal := paymentWeights(c.Payments)
		if equal {
			c.Notes = append(c.Notes, "a payment has no amount: the line's income is split equally across its payments")
		}
		for k, p := range c.Payments {
			pct := linePct * weights[k]
			monthPct[p.Month] += pct
			mi := &ib.Months[p.Month-1]
			mi.Lines = append(mi.Lines, MonthLine{Ticker: c.Ticker, NetIncome: amount(pct), SharePct: round(pct, 2), Date: p.Date, Flags: p.Flags})
		}
		ib.Calendars = append(ib.Calendars, c)
	}
	for m := 1; m <= 12; m++ {
		mi := &ib.Months[m-1]
		mi.SharePct, mi.NetIncome = round(monthPct[m], 2), amount(monthPct[m])
	}
	ib.UnplacedPct = round2(unplaced)
	if unplaced < 100 {
		lo, hi := 1, 1
		for m := 2; m <= 12; m++ {
			if monthPct[m] < monthPct[lo] {
				lo = m
			}
			if monthPct[m] > monthPct[hi] {
				hi = m
			}
		}
		ext := func(m int) *MonthExtreme {
			return &MonthExtreme{Month: m, Name: ib.Months[m-1].Name, NetIncome: ib.Months[m-1].NetIncome, SharePct: ib.Months[m-1].SharePct}
		}
		ib.MinMonth, ib.MaxMonth = ext(lo), ext(hi)
	}
	if unplaced > 0 {
		ib.Notes = append(ib.Notes, fmt.Sprintf("%.1f%% of the income has no calendar (unplaced_lines), so every month is a lower bound", unplaced))
	}
	if targetMonthly > 0 {
		ib.TargetMonthly = &targetMonthly
		if year1 == nil {
			ib.Gaps = append(ib.Gaps, "months_below_target: no year-1 income to compare with target_monthly")
		} else {
			for _, mi := range ib.Months {
				if *mi.NetIncome < targetMonthly {
					ib.MonthsBelowTarget = append(ib.MonthsBelowTarget, mi.Month)
				}
			}
		}
	}
}

// paymentWeights are each payment's share of the line's dividends per share; equal shares (true)
// when an amount is missing.
func paymentWeights(ps []CalendarPayment) ([]float64, bool) {
	w := make([]float64, len(ps))
	var sum float64
	for _, p := range ps {
		if p.PerShare == nil || *p.PerShare <= 0 {
			sum = 0
			break
		}
		sum += *p.PerShare
	}
	for k, p := range ps {
		if sum > 0 {
			w[k] = *p.PerShare / sum
		} else {
			w[k] = 1 / float64(len(ps))
		}
	}
	return w, sum <= 0
}
