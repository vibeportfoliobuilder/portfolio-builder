package dossier

// dividends.go - the dividend history: a connector's payment ledger summed by calendar year, the
// SEC's dividend per share by fiscal year, or Eulerpool's fiscal-year totals; the streaks and
// CAGRs are computed the same way for each (eulerpool.Restreak).

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// Payment is one dividend or distribution of the merged ledger, in Currency.
type Payment struct {
	ExDate    string  `yaml:"ex_date,omitempty" json:"ex_date,omitempty"`
	PayDate   string  `yaml:"pay_date,omitempty" json:"pay_date,omitempty"`
	PerShare  float64 `yaml:"per_share" json:"per_share"`
	Currency  string  `yaml:"currency,omitempty" json:"currency,omitempty"`
	Frequency string  `yaml:"frequency,omitempty" json:"frequency,omitempty"`
}

// Date is the payment's ex-date, else its pay date.
func (p Payment) Date() string { return cmp.Or(p.ExDate, p.PayDate) }

// Ledger is the merged dividend history of one name.
type Ledger struct {
	Origin   Origin
	Currency string
	// History holds the yearly totals (by_fy: calendar years for a connector, fiscal years for
	// the SEC and Eulerpool) with the streaks and CAGRs computed from them.
	History eulerpool.DividendHistory
	// Floors names the streaks the source cannot close (eulerpool.StreakFloors), each "at least".
	Floors map[string]string
	// Payments are the source's own rows, oldest first: a connector's whole ledger, Eulerpool's
	// last three years, none from the SEC (it states yearly totals only).
	Payments []Payment
}

// Dividends merges the dividend history for a rule that needs need fully paid years.
func Dividends(in Inputs, need int) (Ledger, bool) {
	var cs []candidate[Ledger]
	if l, ok := connectorLedger(in.Connector.DividendPayments, in.connectorFile()+" dividend_payments", in.AsOf); ok {
		cs = append(cs, candidate[Ledger]{l.Origin, l})
	}
	if l, ok := secLedger(in.SEC, yearEnds(in)); ok {
		cs = append(cs, candidate[Ledger]{l.Origin, l})
	}
	if l, ok := vendorLedger(in.Vendor); ok {
		cs = append(cs, candidate[Ledger]{l.Origin, l})
	}
	c, ok := pick(in.Order.For(BlockDividends), cs, need)
	if !ok {
		return Ledger{}, false
	}
	l := c.value
	l.Origin = c.origin
	for _, o := range cs {
		if o.origin.Kind != l.Origin.Kind {
			if d, ok := compareLedgers(l, o.value); ok {
				l.Origin.SourcesDisagree = append(l.Origin.SourcesDisagree, d)
			}
		}
	}
	// The connector's second provider is compared, never chosen.
	if b := in.Connector.Second; b != nil && slices.Contains(in.Order.For(BlockDividends), Connector) {
		if o, ok := connectorLedger(b.DividendPayments, cmp.Or(in.Connector.SecondFile, in.connectorFile()+" (second provider)")+" dividend_payments", in.AsOf); ok {
			if d, ok := compareLedgers(l, o); ok {
				l.Origin.SourcesDisagree = append(l.Origin.SourcesDisagree, d)
			}
		}
	}
	return l, true
}

// The disagreement test on dividends: the totals of the last (up to) five years both sources
// paid in full, apart by more than 5%. Summed, so a payment that one source counts in December
// and the other in January (calendar against fiscal years) does not read as a disagreement.
const (
	compareYears  = 5
	dividendRel   = 0.05
	dividendAbsPS = 0.005
)

func compareLedgers(chosen, other Ledger) (Disagreement, bool) {
	if !strings.EqualFold(chosen.Currency, other.Currency) || chosen.Currency == "" {
		return Disagreement{}, false
	}
	theirs := map[int]float64{}
	for _, y := range other.History.ByFY {
		if y.FullyPaid {
			theirs[y.FiscalYear] = yearValue(y)
		}
	}
	var years []int
	a, b := 0.0, 0.0
	for i := len(chosen.History.ByFY) - 1; i >= 0 && len(years) < compareYears; i-- {
		y := chosen.History.ByFY[i]
		v, ok := theirs[y.FiscalYear]
		if !y.FullyPaid || !ok {
			continue
		}
		years = append(years, y.FiscalYear)
		a += yearValue(y)
		b += v
	}
	if len(years) < 2 || !differ(a, b, dividendRel, dividendAbsPS*float64(len(years))) {
		return Disagreement{}, false
	}
	slices.Sort(years)
	return Disagreement{Source: other.Origin.Source, Period: fmt.Sprintf("the dividends per share of %d-%d summed", years[0], years[len(years)-1]),
		Value: round6(b), Chosen: round6(a)}, true
}

func yearValue(y eulerpool.FYTotal) float64 {
	if y.Normalised != nil {
		return *y.Normalised
	}
	return y.Total
}

// connectorLedger sums a connector's ledger by calendar year of the ex-date (else pay date).
// Projected rows are left out. A year is fully paid when the ledger covers all of it: from the
// block's from date (else its first row) to its to date (else its as_of, else the run date).
func connectorLedger(dp *broker.DividendPayments, source string, asOf time.Time) (Ledger, bool) {
	if dp == nil {
		return Ledger{}, false
	}
	var ps []Payment
	ccy := map[string]int{}
	for _, p := range dp.Payments {
		if p.Estimated || (p.ExDate == "" && p.PayDate == "") {
			continue
		}
		ps = append(ps, Payment{ExDate: p.ExDate, PayDate: p.PayDate, PerShare: p.PerShare, Currency: strings.ToUpper(p.Currency), Frequency: p.Frequency})
		ccy[strings.ToUpper(p.Currency)]++
	}
	if len(ps) == 0 {
		return Ledger{}, false
	}
	slices.SortStableFunc(ps, func(a, b Payment) int { return strings.Compare(a.Date(), b.Date()) })
	l := Ledger{Origin: metaOrigin(Connector, source, dp.Meta), Payments: ps, Currency: mode(ccy)}
	start := cmp.Or(dp.From, ps[0].Date())
	// A ledger that runs on to an announced payment still covers only the days up to its reading.
	read := cmp.Or(dp.AsOf, asOf.Format("2006-01-02"))
	end := min(cmp.Or(dp.To, read), read)
	first, _ := strconv.Atoi(start[:min(4, len(start))])
	last, _ := strconv.Atoi(end[:min(4, len(end))])
	if first == 0 || last < first {
		return Ledger{}, false
	}
	byYear := map[int]*eulerpool.FYTotal{}
	for y := first; y <= last; y++ {
		byYear[y] = &eulerpool.FYTotal{FiscalYear: y,
			// Covered from its first to its last day: the ledger starts by 31 January, and ends after the year.
			FullyPaid: (y > first || start[min(4, len(start)):] <= "-01-31") && y < last}
	}
	for _, p := range ps {
		if p.Currency != l.Currency || p.Date() > read {
			continue // a row in another currency, or not paid yet, is not added to the year's total
		}
		y, _ := strconv.Atoi(p.Date()[:4])
		if t := byYear[y]; t != nil {
			t.Total = round6(t.Total + p.PerShare)
			t.Count++
		}
	}
	counts := map[string]int{}
	for y := first; y <= last; y++ {
		t := byYear[y]
		l.History.ByFY = append(l.History.ByFY, *t)
		if t.FullyPaid && t.Count > 0 {
			l.Origin.Years++
			counts[strconv.Itoa(t.Count)]++
		}
	}
	if n, err := strconv.Atoi(mode(counts)); err == nil && n > 0 {
		f := float64(n)
		l.History.PaymentsPerYear = &f
	}
	l.Origin.From, l.Origin.To = cmp.Or(l.Origin.From, start), cmp.Or(l.Origin.To, end)
	l.finish()
	return l, true
}

// secLedger is the SEC's dividend per share by fiscal year (edgar_facts.yaml annual dps).
func secLedger(f *edgar.FactsDoc, ends []string) (Ledger, bool) {
	if f == nil {
		return Ledger{}, false
	}
	annual, _ := fiscalYears(withYears(f).Annual, secEnd, ends)
	l := Ledger{Origin: Origin{Source: "edgar_facts.yaml annual dps", Kind: SEC, By: f.Source, AsOf: f.AsOf}}
	ccy := map[string]int{}
	for _, r := range annual {
		if r.DPS == nil {
			continue
		}
		l.History.ByFY = append(l.History.ByFY, eulerpool.FYTotal{FiscalYear: r.FiscalYear, Total: *r.DPS, FullyPaid: true})
		ccy[cmp.Or(r.DPSCurrency, r.Currency)]++
		if l.Origin.From == "" {
			l.Origin.From = r.PeriodEnd
		}
		l.Origin.To = r.PeriodEnd
	}
	if len(l.History.ByFY) == 0 {
		return Ledger{}, false
	}
	slices.SortStableFunc(l.History.ByFY, func(a, b eulerpool.FYTotal) int { return a.FiscalYear - b.FiscalYear })
	l.Origin.Years = len(l.History.ByFY)
	l.Currency = mode(ccy)
	l.finish()
	return l, true
}

// vendorLedger is Eulerpool's dividend history as fetched.
func vendorLedger(d *eulerpool.Dossier) (Ledger, bool) {
	if d == nil || d.Dividends == nil {
		return Ledger{}, false
	}
	h := *d.Dividends
	l := Ledger{Origin: Origin{Source: "financial_data.yaml dividend_history", Kind: Vendor, By: "eulerpool", AsOf: cmp.Or(d.SectionsAsOf[eulerpool.SectionDividends], d.AsOf)},
		History: h, Currency: strings.ToUpper(h.Currency), Floors: eulerpool.StreakFloors(&h)}
	for _, y := range h.ByFY {
		if y.FullyPaid {
			l.Origin.Years++
		}
	}
	if n := len(h.ByFY); n > 0 {
		l.Origin.From, l.Origin.To = "FY"+strconv.Itoa(h.ByFY[0].FiscalYear), "FY"+strconv.Itoa(h.ByFY[n-1].FiscalYear)
	}
	for _, p := range h.Payments {
		l.Payments = append(l.Payments, Payment{ExDate: p.ExDate, PayDate: p.PayDate, PerShare: p.DPS, Currency: l.Currency})
	}
	return l, true
}

// finish computes the streaks and CAGRs, and the streaks the source cannot close: a run back to
// the source's first year is "at least", since the ledger, not the dividend, starts there.
func (l *Ledger) finish() {
	eulerpool.Restreak(&l.History)
	l.Floors = eulerpool.StreakFloors(&l.History)
	full := 0
	for _, y := range l.History.ByFY {
		if y.FullyPaid {
			full++
		}
	}
	h := l.History
	reach := map[string]bool{"payment": h.PaymentYears >= full, "no_cut": h.NoCutYears >= full-1, "increase": h.IncreaseStreakYears >= full-1}
	firstFull := 0
	for _, y := range h.ByFY {
		if y.FullyPaid {
			firstFull = y.FiscalYear
			break
		}
	}
	for k, at := range reach {
		if !at || full == 0 {
			continue
		}
		if l.Floors == nil {
			l.Floors = map[string]string{}
		}
		l.Floors[k] = fmt.Sprintf("reaches the start of %s, %d", l.Origin.Source, firstFull)
	}
	for k, v := range l.Floors {
		l.Floors[k] = strings.Replace(v, "the start of the ledger", "the start of "+l.Origin.Source, 1)
	}
}

// mode is the most frequent key (the smallest on a tie); "" for none.
func mode(m map[string]int) string {
	best, n := "", 0
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if m[k] > n {
			best, n = k, m[k]
		}
	}
	return best
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }
