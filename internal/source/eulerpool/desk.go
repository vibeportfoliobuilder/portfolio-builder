package eulerpool

// desk.go - the dividend ledger from desk/dividends, and equity/dividends where that one cannot be used.
// desk/dividends has the specials the older route misses and says which coming payment is declared and
// which is an estimate; but it repeats a payment now and then, lists leftovers of a fraction of a cent,
// and restates some European payers in dollars at the rate of each payment's own day. Its amounts are
// used after those are out; its yield, track record, cuts and currency label are never taken as facts.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/core"
)

// SourceDesk is DividendHistory.Source of a ledger read from desk/dividends; "" is equity/dividends.
const SourceDesk = "desk/dividends"

const (
	// A payment this many days after another of about the same size is the same one listed twice.
	deskRepeatDays = 15
	// A payment under this share of the ones around it is a leftover of the vendor's arithmetic.
	deskTinyShare = 0.01
)

// DeskPayment is one desk/dividends payment; Adjusted is Amount restated for later splits.
type DeskPayment struct {
	ExDate    string `json:"ex_date"`
	PayDate   string `json:"pay_date"`
	Amount    Num    `json:"amount"`
	Adjusted  Num    `json:"adjusted"`
	Currency  string `json:"currency"`
	Converted bool   `json:"converted"`
	Type      string `json:"type"`
	Label     string `json:"label"`
	Status    string `json:"status"`
}

func (p DeskPayment) value() float64 {
	if p.Adjusted.OK && p.Adjusted.V > 0 {
		return p.Adjusted.V
	}
	return p.Amount.V
}

func (p DeskPayment) special() bool { return strings.EqualFold(p.Type, "special") }

// DeskDividends is desk/dividends/{id}: the payments, and the coming ones with their status.
type DeskDividends struct {
	PaymentsPerYear Num           `json:"payments_per_year"`
	Payments        []DeskPayment `json:"payments"`
	Upcoming        []DeskPayment `json:"upcoming"`
}

// DeskDividends reads desk/dividends.
func (c *Client) DeskDividends(ctx context.Context, id string) (DeskDividends, error) {
	b, err := c.get(ctx, "desk/dividends/"+seg(id), nil, c.fundamentTTL())
	if err != nil {
		return DeskDividends{}, err
	}
	var v DeskDividends
	if b = bytes.TrimSpace(b); len(b) > 0 && b[0] == '[' {
		return v, nil // a name the vendor has nothing for answers with an empty list
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return DeskDividends{}, fmt.Errorf("eulerpool: decoding desk/dividends: %w", err)
	}
	return v, nil
}

// clean drops the rows that are no payment of their own: leftovers under a hundredth of the payments
// around them, and repeats. gaps says how many of the last three years' went.
func (v *DeskDividends) clean(now time.Time) (gaps []string) {
	ps := slices.DeleteFunc(slices.Clone(v.Payments), func(p DeskPayment) bool { return p.ExDate == "" || !(p.value() > 0) })
	slices.SortStableFunc(ps, func(a, b DeskPayment) int { return strings.Compare(a.ExDate, b.ExDate) })
	around := func(i int) float64 {
		var near []float64
		for j, q := range ps {
			if j != i && daysBetween(q.ExDate, ps[i].ExDate) <= 730 {
				near = append(near, q.value())
			}
		}
		slices.Sort(near)
		if len(near) == 0 {
			return 0
		}
		return near[len(near)/2]
	}
	since := day(now.AddDate(-paymentYears, 0, 0))
	var kept []DeskPayment
	var tiny, twice []string
	note := func(l *[]string, p DeskPayment) {
		if p.ExDate > since {
			*l = append(*l, fmt.Sprintf("%s (%g %s)", p.ExDate, *round(f(p.value()), 6), p.Currency))
		}
	}
	for i, p := range ps {
		if p.value() < deskTinyShare*around(i) {
			note(&tiny, p)
			continue
		}
		n := len(kept)
		if n == 0 || !repeats(kept[n-1], p) {
			kept = append(kept, p)
			continue
		}
		// Of the two, the one nearer to the payments around it is the declared one.
		off := func(q DeskPayment) float64 { return math.Abs(math.Log(q.value() / max(around(i), 1e-9))) }
		if off(p) < off(kept[n-1])-0.01 {
			p, kept[n-1] = kept[n-1], p
		}
		note(&twice, p)
	}
	v.Payments = kept
	if len(tiny) > 0 {
		gaps = append(gaps, "eulerpool: desk/dividends lists leftovers that are no dividend, left out: "+strings.Join(tiny, ", "))
	}
	if len(twice) > 0 {
		gaps = append(gaps, "eulerpool: desk/dividends lists a dividend twice, left out once: "+strings.Join(twice, ", "))
	}
	return gaps
}

// repeats reports two rows that are one payment: both regular or both special, days apart, and of one
// amount, or of one pay date or two currencies and a size one dividend can have in both. Two pay dates are
// two payments whatever the amounts: a monthly payer's supplemental dividend can equal the regular one.
func repeats(a, b DeskPayment) bool {
	if a.special() != b.special() || daysBetween(a.ExDate, b.ExDate) > deskRepeatDays ||
		a.PayDate != "" && b.PayDate != "" && daysBetween(a.PayDate, b.PayDate) > 3 {
		return false
	}
	if math.Abs(a.value()/b.value()-1) <= 0.005 {
		return true
	}
	return sameDividend(a.value(), b.value()) && (a.PayDate != "" && a.PayDate == b.PayDate || !sameMoney(a.Currency, b.Currency))
}

// unfit says why the rows since a day are not the amounts as they were paid: the vendor converted some,
// or they change currency. "" is a ledger to use; ccy is the currency of its newest row.
func (v DeskDividends) unfit(since string) (why, ccy string) {
	converted := 0
	seen := map[string]bool{}
	for _, p := range v.Payments {
		c, _ := core.CurrencyOf(p.Currency)
		if c != "" {
			ccy = c
		}
		if p.ExDate > since {
			seen[c] = true
			if p.Converted {
				converted++
			}
		}
	}
	switch {
	case len(v.Payments) == 0:
		return "it lists no payment", ccy
	case converted == 0 && len(seen) <= 1:
		return "", ccy
	case converted > 0:
		return fmt.Sprintf("it converts %d payments to %s at the rates of their own dates", converted, ccy), ccy
	}
	return "its payments change currency", ccy
}

// inCurrency are the recent rows in the currency a source other than this vendor says the company declares
// in; nil when the newest row is in another one.
func (v DeskDividends) inCurrency(declared, since string) *DeclaredPayments {
	out := &DeclaredPayments{Currency: declared, Source: SourceDesk}
	for _, p := range v.Payments {
		c, k := core.CurrencyOf(p.Currency)
		if p.ExDate <= since {
			continue
		}
		if c == "" || !sameMoney(c, declared) {
			out.Payments, out.Converted = nil, 0
			continue
		}
		q := Payment{ExDate: day10(p.ExDate), PayDate: day10(p.PayDate), DPS: *round(f(p.value()*k), 6)}
		if p.special() {
			q.VendorType = "special"
		}
		if p.Converted {
			out.Converted++
		}
		out.Payments = append(out.Payments, q)
	}
	if len(out.Payments) == 0 {
		return nil
	}
	return out
}

// DeclaredPayments are the recent payments in the currency the company declares in, beside a ledger in the
// one it pays in: the yield is struck on them, while the years, streaks and growth stay the long ledger's.
type DeclaredPayments struct {
	Currency string `yaml:"currency"`
	Source   string `yaml:"source"`
	// Converted counts the payments the vendor restated at the rate of their own date: near the declared
	// amounts, not equal to them.
	Converted int       `yaml:"converted,omitempty"`
	Payments  []Payment `yaml:"payments"`
}

// dividendLedger is the payments of one name from the better of the two routes, future ones included.
type dividendLedger struct {
	rows     []Dividend // as equity/dividends states them
	upcoming []DeskPayment
	desk     bool
	perYear  *float64
	gaps     []string
	// declared is set when the rows are in another currency than the company declares in and
	// desk/dividends has the recent ones in that currency.
	declared *DeclaredPayments
}

// ledger reads desk/dividends, and equity/dividends when it answers nothing usable: a name it does not
// have, or amounts it converted. declared is the currency a source other than this vendor says the
// company declares in, "" when none does.
func (c *Client) ledger(ctx context.Context, isin, declared string, now time.Time) (dividendLedger, error) {
	v, err := c.DeskDividends(ctx, isin)
	if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrEstimated) && fatal(ctx, err) {
		return dividendLedger{}, err
	}
	var out dividendLedger
	if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrEstimated) {
		out.gaps = append(out.gaps, fmt.Sprintf("eulerpool: desk/dividends failed (%v): the ledger is equity/dividends", err))
	}
	gaps := v.clean(now)
	since := day(now.AddDate(-paymentYears, 0, 0))
	why, _ := v.unfit(since)
	out.upcoming = v.Upcoming
	desk := func() {
		out.desk, out.perYear = true, v.PaymentsPerYear.Ptr()
		out.gaps = append(out.gaps, gaps...)
		for _, p := range v.Payments {
			out.rows = append(out.rows, Dividend{ExDate: day10(p.ExDate), PayDate: day10(p.PayDate), Amount: Num{V: *round(f(p.value()), 6), OK: true}, Currency: p.Currency, Special: p.special()})
		}
	}
	if why == "" {
		desk()
		return out, nil
	}
	pays, err := c.Dividends(ctx, isin)
	for _, p := range pays {
		if p.Amount.OK && p.Amount.V > 0 && p.ExDate != "" {
			out.rows = append(out.rows, p)
		}
	}
	if len(v.Payments) == 0 {
		return out, err
	}
	if len(out.rows) == 0 && (err == nil || errors.Is(err, ErrNotFound)) {
		desk()
		return out, nil
	}
	out.gaps = append(out.gaps, "eulerpool: the dividend ledger is equity/dividends, not desk/dividends: "+why)
	if n := len(out.rows); n > 0 && declared != "" {
		newest := slices.MaxFunc(out.rows, func(a, b Dividend) int { return strings.Compare(a.ExDate, b.ExDate) })
		if c, _ := core.CurrencyOf(newest.Currency); c != "" && !sameMoney(c, declared) {
			out.declared = v.inCurrency(declared, since)
		}
	}
	return out, err
}

// ahead are the payments that go ex after day, with the status desk/dividends gives each: the ledger's
// own rows, and its estimates for the next twelve months in the ledger's currency.
func (l dividendLedger) ahead(ps []Payment, ccy, day string) []Payment {
	until := ""
	if t, ok := parseDay(day); ok {
		until = t.AddDate(1, 0, 0).Format(time.DateOnly)
	}
	var out []Payment
	for _, p := range ps {
		for _, u := range l.upcoming {
			if daysBetween(u.ExDate, p.ExDate) <= 3 && p.Status != StatusDeclared {
				p.Status = statusOf(u.Status)
			}
		}
		out = append(out, p)
	}
	for _, u := range l.upcoming {
		c, k := core.CurrencyOf(u.Currency)
		if u.ExDate <= day || u.ExDate > until || !(u.value() > 0) || c != ccy ||
			slices.ContainsFunc(out, func(p Payment) bool { return daysBetween(p.ExDate, u.ExDate) <= 3 }) {
			continue
		}
		p := Payment{ExDate: day10(u.ExDate), PayDate: day10(u.PayDate), DPS: *round(f(u.value()*k), 6), Status: statusOf(u.Status)}
		if u.special() {
			p.VendorType = "special"
		}
		out = append(out, p)
	}
	return mergeUpcoming(nil, out)
}

// statusOf keeps the two states this package knows; any other word states nothing.
func statusOf(s string) string {
	switch s = strings.ToLower(strings.TrimSpace(s)); s {
	case StatusDeclared, StatusEstimated:
		return s
	}
	return ""
}

// noGap reports that a year's ex-dates, with the ones before and after it, are never more than days apart;
// until is where the year ends, for a year with no later payment.
func noGap(ps []Payment, fy func(ex string) int, year int, days float64, until string) bool {
	prev := ""
	for _, p := range ps {
		y := fy(p.ExDate)
		if y >= year && (prev == "" || float64(daysBetween(prev, p.ExDate)) > days) {
			return false
		}
		if y > year {
			return true
		}
		prev = p.ExDate
	}
	return prev != "" && float64(daysBetween(prev, until)) <= days
}

// yearsByDate sums a ledger by fiscal year: fy names a payment's year, end its last day. A year is fully
// paid when it is over, or has its usual payments before that, and none is missing: it has the usual
// number (perYear), or a neighbour year's own number (a company that paid less often then), or no gap
// between its ex-dates is long enough for one (a payment slipped across the year's end). A year with
// another number than usual is normalised to it, as the vendor's own totals by year are, unless the
// company paid at another frequency then. other are payments in another currency: a year that has one is
// never fully paid.
func yearsByDate(ps []Payment, other []Dividend, perYear *float64, fy func(ex string) int, end func(year int) string, day string) []FYTotal {
	tot, n, regular := map[int]float64{}, map[int]int{}, map[int]int{}
	first, last := 0, 0
	for _, p := range ps {
		y := fy(p.ExDate)
		if y == 0 || p.ExDate > day {
			continue
		}
		if first == 0 {
			first = y
		}
		first, last = min(first, y), max(last, y)
		tot[y] += p.DPS
		n[y]++
		if p.VendorType == "" {
			regular[y]++
		}
	}
	if first == 0 {
		return nil
	}
	mixed := map[int]bool{}
	for _, p := range other {
		mixed[fy(p.ExDate)] = true
	}
	usual := 0
	if perYear != nil {
		usual = int(math.Round(*perYear))
	}
	var out []FYTotal
	for y := first; y <= last; y++ {
		t := FYTotal{FiscalYear: y, Total: *round(f(tot[y]), 6), Count: n[y]}
		over := end(y) <= day
		like := n[y] > 0 && (n[y] == n[y-1] || n[y] == n[y+1] && end(y+1) <= day)
		switch {
		case n[y] == 0 || mixed[y]:
		case over:
			t.FullyPaid = like || usual == 0 && y > first || usual > 0 && (n[y] >= usual || noGap(ps, fy, y, 1.75*365/float64(usual), min(end(y), day)))
			own := like && (n[y] < usual || 2*n[y] >= 3*usual) // its own frequency then
			if t.FullyPaid && !own && usual > 0 && n[y] != usual {
				t.Normalised = round(f(t.Total/float64(n[y])*float64(usual)), 6)
			}
		default:
			t.FullyPaid = usual > 0 && regular[y] >= usual
		}
		out = append(out, t)
	}
	return out
}

// The gap lines that say which of this vendor's routes the ledger came from, or which of its rows were no
// payment: they qualify the vendor, not the figures (RouteNote).
var routeNotes = []string{"desk/dividends lists leftovers", "desk/dividends lists a dividend twice", "the dividend ledger is equity/dividends", "the ledger is equity/dividends"}

// RouteNote reports such a gap line.
func RouteNote(gap string) bool {
	return slices.ContainsFunc(routeNotes, func(s string) bool { return strings.Contains(gap, s) })
}
