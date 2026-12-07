package edgar

// late.go - whether the next periodic report (10-Q or 10-K) is past its SEC deadline. The
// deadline depends on the filer category, and a filed NT form extends it (Rule 12b-25).

import (
	"strconv"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/core"
)

// Late is a periodic report past its deadline: the period it covers, the report it is (10-Q or
// 10-K), the deadline, and the late-filing notice filed for it, if any.
type Late struct {
	PeriodEnd time.Time
	Form      string
	Due       time.Time
	// DueBasis says which deadline was applied, for a reader to check.
	DueBasis string
	// Notice is the NT form filed for this period; nil when none was.
	Notice *Filing
}

// FilerCategory is the SEC's filer category, which sets the deadlines.
type FilerCategory int

const (
	CategoryNotStated FilerCategory = iota
	CategoryLargeAccelerated
	CategoryAccelerated
	CategoryOther // non-accelerated
)

// DueBasisNotStated is what Late.DueBasis says when EDGAR states no category.
const DueBasisNotStated = "longest deadline, filer category not stated"

// FilerCategory reads the submissions JSON's "category" field ("Large accelerated filer",
// "Non-accelerated filer<br>Smaller reporting company"), and returns it as stated.
func (s Submissions) FilerCategory() (FilerCategory, string) {
	label := strings.TrimSpace(strings.Split(s.Category, "<br>")[0])
	l := strings.ToLower(label)
	switch {
	case strings.Contains(l, "large accelerated"):
		return CategoryLargeAccelerated, label
	case strings.Contains(l, "non-accelerated"):
		return CategoryOther, label
	case strings.Contains(l, "accelerated"):
		return CategoryAccelerated, label
	}
	return CategoryNotStated, ""
}

// deadlineDays is the days after the period end a report is due (Forms 10-Q and 10-K, General
// Instructions). An unstated category gets the longest, so a report is never called late early.
func deadlineDays(form string, c FilerCategory) int {
	if form == Form10K {
		switch c {
		case CategoryLargeAccelerated:
			return 60
		case CategoryAccelerated:
			return 75
		}
		return 90
	}
	if c == CategoryLargeAccelerated || c == CategoryAccelerated {
		return 40
	}
	return 45
}

// noticeExtension is the calendar days a filed NT form adds (Rule 12b-25(b)).
func noticeExtension(form string) int {
	if form == Form10K {
		return 15
	}
	return 5
}

// fiscalYearEndDays is how far an annual period may sit from the stated fiscal year end: a
// 52/53-week year ends on a weekday near it, up to a week off.
const fiscalYearEndDays = 10

// LateReport reports the report for the period after the newest 10-Q or 10-K, when its deadline
// has passed by asOf. That period is by construction one no report covers yet. A domestic filer
// only: a filer with no 10-Q or 10-K has no answer.
func (s Submissions) LateReport(asOf time.Time) (Late, bool) {
	var last Filing
	for _, f := range s.Rows() {
		if (sameForm(f.Form, Form10K) || sameForm(f.Form, Form10Q)) && f.Period.After(last.Period) {
			last = f
		}
	}
	if last.Period.IsZero() {
		return Late{}, false
	}
	next := addQuarter(last.Period)
	form := Form10Q
	if s.annualPeriod(next) {
		form = Form10K
	}
	cat, label := s.FilerCategory()
	days := deadlineDays(form, cat)
	due := weekday(next.AddDate(0, 0, days))
	basis := DueBasisNotStated
	if cat != CategoryNotStated {
		basis = label + " (EDGAR category): " + strconv.Itoa(days) + " days"
	}
	l := Late{PeriodEnd: next, Form: form}
	if nt, ok := s.noticeFor(form, next); ok {
		ext := noticeExtension(form)
		due = weekday(due.AddDate(0, 0, ext))
		basis += "; plus " + strconv.Itoa(ext) + " days for the NT " + form
		l.Notice = &nt
	}
	l.Due, l.DueBasis = due, basis
	if !core.UTCDay(asOf).After(due) {
		return Late{}, false
	}
	return l, true
}

// noticeFor is the newest NT form for a report and period: matched on its stated period, or,
// when it states none, filed after the period ended.
func (s Submissions) noticeFor(form string, period time.Time) (Filing, bool) {
	for _, f := range s.Rows() {
		if !sameForm(f.Form, "NT "+form) {
			continue
		}
		if f.Period.IsZero() && f.Filed.After(period) || !f.Period.IsZero() && core.DaysBetween(f.Period, period) <= periodMatchDays {
			return f, true
		}
	}
	return Filing{}, false
}

// annualPeriod reports a period end at the fiscal year end: the stated one ("0925"), else a year
// after the latest 10-K's period.
func (s Submissions) annualPeriod(t time.Time) bool {
	if m, d, ok := monthDay(s.FYEnd); ok {
		for y := t.Year() - 1; y <= t.Year()+1; y++ {
			if core.DaysBetween(dateClamped(y, m, d), t) <= fiscalYearEndDays {
				return true
			}
		}
		return false
	}
	if k, ok := s.Latest(Form10K); ok && !k.Period.IsZero() {
		return core.DaysBetween(k.Period.AddDate(1, 0, 0), t) <= fiscalYearEndDays
	}
	return false
}

// monthDay parses EDGAR's fiscal year end, "MMDD".
func monthDay(s string) (time.Month, int, bool) {
	s = strings.TrimSpace(s)
	if len(s) != 4 {
		return 0, 0, false
	}
	m, err1 := strconv.Atoi(s[:2])
	d, err2 := strconv.Atoi(s[2:])
	if err1 != nil || err2 != nil || m < 1 || m > 12 || d < 1 || d > 31 {
		return 0, 0, false
	}
	return time.Month(m), d, true
}

// addQuarter is the period end three months on. A month-end stays a month-end (June 30 to
// September 30), where AddDate would roll March 31 into July 1.
func addQuarter(t time.Time) time.Time {
	y, m, d := t.Date()
	tm := m + 3
	if d == daysIn(y, m) {
		ty := y
		if tm > 12 {
			ty, tm = y+1, tm-12
		}
		return time.Date(ty, tm, daysIn(ty, tm), 0, 0, 0, 0, time.UTC)
	}
	return dateClamped(y, tm, d)
}

// dateClamped is year, month (13 and up roll into the next year) and day, the day held to the
// month's last.
func dateClamped(y int, m time.Month, d int) time.Time {
	for m > 12 {
		y, m = y+1, m-12
	}
	return time.Date(y, m, min(d, daysIn(y, m)), 0, 0, 0, 0, time.UTC)
}

func daysIn(y int, m time.Month) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// weekday moves a due date off a weekend to the Monday (Rule 0-3). Federal holidays are not
// known here, so a deadline on one is read a day early.
func weekday(t time.Time) time.Time {
	switch t.Weekday() {
	case time.Saturday:
		return t.AddDate(0, 0, 2)
	case time.Sunday:
		return t.AddDate(0, 0, 1)
	}
	return t
}
