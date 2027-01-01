package eulerpool

// priceday.go - the dividend ledger ends at the day of the price. The vendor lists a dividend as soon as
// it is announced, so the ledger runs past that day: such a payment is upcoming, never part of a trailing
// sum, a fiscal year's total, a streak or a growth rate.

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// The states of an upcoming payment. "" is not stated by the source: never read it as declared.
const (
	StatusDeclared  = "declared"
	StatusEstimated = "estimated"
)

// priceDay is the day the price is from, else the day the file was written.
func (d *Dossier) priceDay() string { return cmp.Or(day10(d.Price.AsOf), day10(d.AsOf)) }

// trailingWindow is the trailing year over these payments, to the newest one when no day is known.
func (d *Dossier) trailingWindow(ps []Payment) (from, to string, ok bool) {
	dates := make([]string, len(ps))
	last := ""
	for i, p := range ps {
		dates[i], last = p.ExDate, max(last, p.ExDate)
	}
	return returns.TrailingYear(dates, cmp.Or(d.priceDay(), last))
}

// TrailingPayments are the payments the trailing dividend sums, oldest first.
func (d *Dossier) TrailingPayments() []Payment {
	if d.Dividends == nil {
		return nil
	}
	from, to, ok := d.trailingWindow(d.Dividends.Payments)
	if !ok {
		return nil
	}
	var out []Payment
	for _, p := range d.Dividends.Payments {
		if p.ExDate > from && p.ExDate <= to {
			out = append(out, p)
		}
	}
	return out
}

func sumDPS(ps []Payment) float64 {
	v := 0.0
	for _, p := range ps {
		v += p.DPS
	}
	return v
}

// ToPriceDay moves the payments that go ex after the price's day from Payments to Upcoming, in memory,
// and recomputes what counted them: the last ex-date, the trailing dividend, the yield, and the fiscal
// years, streaks and growth. A file fetched before v0.2.8 holds them in Payments. The note says what
// moved; "" when nothing did.
func (d *Dossier) ToPriceDay() string {
	if d.Dividends == nil || d.priceDay() == "" {
		return ""
	}
	on := d.priceDay()
	future := func(p Payment) bool { return p.ExDate > on }
	if !slices.ContainsFunc(d.Dividends.Payments, future) {
		return d.overdue(on)
	}
	h := *d.Dividends
	d.Dividends = &h
	all := h.Payments
	var ahead []Payment
	h.Payments = nil
	for _, p := range all {
		if future(p) {
			ahead = append(ahead, p)
		} else {
			h.Payments = append(h.Payments, p)
		}
	}
	h.Upcoming = mergeUpcoming(h.Upcoming, ahead)
	h.LastExDate = ""
	if n := len(h.Payments); n > 0 {
		h.LastExDate = h.Payments[n-1].ExDate
	}
	var moved []string
	for _, p := range ahead {
		moved = append(moved, fmt.Sprintf("%s (%g)", p.ExDate, p.DPS))
	}
	note := fmt.Sprintf("pb repair: dividend payment(s) ex %s go ex after the price's day (%s): upcoming, not paid", strings.Join(moved, ", "), on)
	if h.TTMPerShare != nil {
		old := *h.TTMPerShare
		h.TTMPerShare = round(f(sumDPS(d.TrailingPayments())), 6)
		if *h.TTMPerShare != old {
			note += fmt.Sprintf("; the trailing dividend is %g, not %g", *h.TTMPerShare, old)
		}
		h.Yield = d.trailingYield()
		d.Ratios.DividendYield = h.Yield
	}
	open, dated := h.openYears(all, on, func(ex string) int { return fyOf(d, ex) })
	if len(open) > 0 {
		note += "; " + strings.Join(open, ", ") + " counted them and is not paid in full yet, so the streaks and the growth end a year earlier"
	}
	if len(dated) > 0 {
		note += "; " + strings.Join(dated, ", ") + " summed again by ex-date"
	}
	if len(open)+len(dated) > 0 {
		restreak(&h)
	}
	return note
}

// overdue recomputes the trailing dividend of a file whose newest payment is so old that the next one is
// overdue: the trailing year then ends at the price's day (returns.TrailingYear), where an older file
// ends it at the last ex-date.
func (d *Dossier) overdue(on string) string {
	_, to, ok := d.trailingWindow(d.Dividends.Payments)
	if !ok || to != on || d.Dividends.LastExDate == on || d.Dividends.TTMPerShare == nil {
		return ""
	}
	now := round(f(sumDPS(d.TrailingPayments())), 6)
	if old := *d.Dividends.TTMPerShare; *now < old {
		h := *d.Dividends
		h.TTMPerShare = now
		d.Dividends = &h
		h.Yield = d.trailingYield()
		d.Ratios.DividendYield = h.Yield
		return fmt.Sprintf("pb repair: no dividend payment since %s, longer than any gap of the last three years: the trailing dividend to the price's day (%s) is %g, not %g", h.LastExDate, on, *now, old)
	}
	return ""
}

// openYears takes the payments after day out of the fiscal years whose total counts them. The vendor's
// fiscal year of a payment is not always the one its ex-date falls in, so a year counts a future payment
// when its payments by date do not make its total and a run of as many payments that ends in a future one
// does. Such a year with all its payments by ex-date already paid is summed from those (dated), and so is
// the year before it, or one payment would be in both; any other is not fully paid (open).
func (h *DividendHistory) openYears(all []Payment, day string, fy func(ex string) int) (open, dated []string) {
	same := func(a, b float64) bool { return math.Abs(a-b) <= 0.002*math.Abs(b) }
	h.ByFY = slices.Clone(h.ByFY)
	paid := func(year int) (own []Payment) {
		for _, p := range all {
			if p.ExDate <= day && fy(p.ExDate) == year {
				own = append(own, p)
			}
		}
		return own
	}
	byDate := func(y *FYTotal) bool {
		own := paid(y.FiscalYear)
		if len(own) != y.Count || !y.FullyPaid || fy(all[0].ExDate) >= y.FiscalYear {
			return false // the kept payments may start inside the year
		}
		if v := sumDPS(own); !same(v, y.Total) {
			if y.Normalised != nil {
				y.Normalised = round(f(*y.Normalised/y.Total*v), 6)
			}
			y.Total = *round(f(v), 6)
			dated = append(dated, fmt.Sprintf("FY%d", y.FiscalYear))
		}
		return true
	}
	for i := max(0, len(h.ByFY)-2); i < len(h.ByFY); i++ {
		y := &h.ByFY[i]
		if y.Count <= 0 || y.Count > len(all) {
			continue
		}
		own := paid(y.FiscalYear)
		if len(own) == y.Count && same(sumDPS(own), y.Total) {
			continue
		}
		for end := len(all); end >= y.Count && all[end-1].ExDate > day; end-- {
			run := all[end-y.Count : end]
			if !same(sumDPS(run), y.Total) {
				continue
			}
			if byDate(y) {
				if i > 0 {
					byDate(&h.ByFY[i-1])
				}
				break
			}
			full := y.FullyPaid
			for _, p := range run {
				if p.ExDate > day {
					y.Total = *round(f(y.Total-p.DPS), 6)
					y.Count--
				}
			}
			y.Normalised, y.FullyPaid = nil, false
			if full {
				open = append(open, fmt.Sprintf("FY%d", y.FiscalYear))
			}
			break
		}
	}
	slices.Sort(dated)
	return open, dated
}

// mergeUpcoming adds payments to a list of upcoming ones, one row per ex-date, oldest first; a row that
// states its status wins over one that does not.
func mergeUpcoming(have, add []Payment) []Payment {
	out := slices.Clone(have)
	for _, p := range add {
		i := slices.IndexFunc(out, func(q Payment) bool { return q.ExDate == p.ExDate && sameDividend(q.DPS, p.DPS) })
		switch {
		case i < 0:
			out = append(out, p)
		case out[i].Status == "":
			out[i] = p
		}
	}
	slices.SortStableFunc(out, func(a, b Payment) int { return strings.Compare(a.ExDate, b.ExDate) })
	return out
}
