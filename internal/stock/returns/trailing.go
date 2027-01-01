package returns

// trailing.go - which payments a trailing dividend sums. The trailing year ends at the day the price
// is from: a payment that goes ex later is announced or expected income, not trailing income.

import (
	"slices"
	"time"
)

const (
	// lagDays is how far a ledger may fall behind before a payment that is due reads as not paid.
	lagDays = 35
	// trailingDays is a year less the days an ex-date drifts: one payment of an annual payer, four of a
	// quarterly one.
	trailingDays = 350
)

// TrailingYear is the window of the payments a trailing dividend to day ("YYYY-MM-DD") sums: the
// ex-dates after from, up to and with to. exDates may come in any order; one after day never counts.
// A ledger lags its company by weeks, so while the next payment is not overdue (the longest gap between
// two payments of the last three years, and lagDays more) the year ends at the newest ex-date; once it
// is, at day, and a dividend that stopped leaves the window payment by payment. ok is false when no
// payment went ex by day.
func TrailingYear(exDates []string, day string) (from, to string, ok bool) {
	end, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return "", "", false
	}
	var past []time.Time
	for _, s := range exDates {
		if t, err := time.Parse(time.DateOnly, s[:min(10, len(s))]); err == nil && !t.After(end) {
			past = append(past, t)
		}
	}
	if len(past) == 0 {
		return "", day, false
	}
	slices.SortFunc(past, time.Time.Compare)
	last := past[len(past)-1]
	gap := 0
	for i := 1; i < len(past); i++ {
		if past[i].After(last.AddDate(-3, 0, 0)) {
			gap = max(gap, int(past[i].Sub(past[i-1]).Hours()/24))
		}
	}
	if gap == 0 || gap > 365 {
		gap = 365
	}
	if int(end.Sub(last).Hours()/24) <= gap+lagDays {
		return last.AddDate(0, 0, -trailingDays).Format(time.DateOnly), last.Format(time.DateOnly), true
	}
	return end.AddDate(-1, 0, 0).Format(time.DateOnly), day, true
}

// PaidBy is the payments that went ex by day, in the order given.
func PaidBy(ps []Payment, day string) []Payment {
	var out []Payment
	for _, p := range ps {
		if p.ExDate[:min(10, len(p.ExDate))] <= day {
			out = append(out, p)
		}
	}
	return out
}
