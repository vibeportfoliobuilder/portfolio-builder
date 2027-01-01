package eulerpool

// series.go - the cheap reads behind pb ep returns: an 11-year monthly price series and the
// whole dividend ledger, without the ~20-request dossier. 2 requests per stock (up to 5 where a route's
// answer cannot be used), 2 per fund.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/core"
)

// StockSeries is one stock's monthly closes, its full dividend ledger and the per-fiscal-year
// dividend CAGRs (fully paid years, as the dossier computes them).
type StockSeries struct {
	ISIN         string
	Closes       []Close
	LastClose    float64
	PriceAsOf    string
	Payments     []Payment
	DividendCAGR map[string]*float64
	// NoCutYears and IncreaseYears are the streaks from fully paid fiscal years (the Stable groups).
	NoCutYears, IncreaseYears int
	// Currency is what the vendor states for the closes, PaymentsCurrency a stated one of the payments that
	// differs from it: then no yield and no total return can be read from the two. "" is not stated, or the same.
	Currency, PaymentsCurrency string
	// Source names the routes the payments and their yearly totals came from.
	Source string
	Gaps   []string
}

// StockSeries reads the daily closes (11 years, the dossier's own window so a same-day fetch is a cache
// hit) and the dividend ledger, each from its first route that can be used. scale converts the quote unit
// (0.01 for an LSE line quoted in pence) where the vendor does not state one; the ledger is already in
// the currency.
func (c *Client) StockSeries(ctx context.Context, isin string, scale float64) (*StockSeries, error) {
	if scale == 0 {
		scale = 1
	}
	now := c.now().UTC()
	today := now.Truncate(24 * time.Hour)
	out := &StockSeries{ISIN: isin, DividendCAGR: map[string]*float64{}}
	want := ""
	if scale != 1 {
		want = "GBP"
	}
	o, err := c.DailyCloses(ctx, isin, want, today.AddDate(-priceYears, 0, 0), today.Add(24*time.Hour))
	if c.Estimate {
		// Each route below is counted whatever the one before it answered.
		_, _ = c.ledger(ctx, isin, "", now)
		return nil, cmp.Or(err, ErrEstimated)
	}
	if err != nil {
		return nil, err
	}
	ccy, factor := closesUnit(o, scale)
	out.Currency = ccy
	out.Closes = monthlyCloses(o, factor)
	if n := alignUnits(out.Closes); n > 0 {
		out.Gaps = append(out.Gaps, fmt.Sprintf("eulerpool: %d monthly closes jumped about 100x against the next month (pence and pounds mixed); they were rescaled to the latest unit", n))
	}
	if n := len(out.Closes); n > 0 {
		out.LastClose = out.Closes[n-1].Close
	}
	if n := len(o.T); n > 0 && o.T[n-1].OK {
		out.PriceAsOf = day(time.Unix(int64(o.T[n-1].V), 0).UTC())
	}
	if len(out.Closes) == 0 {
		return nil, errors.New("eulerpool: no daily prices for " + isin)
	}
	led, err := c.ledger(ctx, isin, "", now)
	out.Gaps = append(out.Gaps, led.gaps...)
	switch {
	case errors.Is(err, ErrNotFound):
		out.Gaps = append(out.Gaps, "eulerpool: no dividend ledger (http 404)")
	case err != nil:
		if fatal(ctx, err) {
			return nil, err
		}
		out.Gaps = append(out.Gaps, "eulerpool: dividend ledger failed: "+err.Error())
	}
	on := cmp.Or(out.PriceAsOf, day(now))
	var ahead []Payment
	for _, p := range led.rows {
		if day10(p.ExDate) > on { // announced, not paid by the day of the last close
			ahead = append(ahead, Payment{ExDate: day10(p.ExDate), DPS: *round(&p.Amount.V, 6)})
			continue
		}
		out.Payments = append(out.Payments, Payment{ExDate: day10(p.ExDate), PayDate: p.PayDate, DPS: *round(&p.Amount.V, 6)})
		if c, _ := core.CurrencyOf(p.Currency); c != "" && ccy != "" && c != ccy && day10(p.ExDate) >= out.Closes[0].Month {
			out.PaymentsCurrency = c
		}
	}
	slices.SortFunc(out.Payments, func(a, b Payment) int { return strings.Compare(a.ExDate, b.ExDate) })
	if len(out.Payments) == 0 {
		return out, nil
	}
	repaired := 0
	if (scale != 1 || factor != 1) && out.PaymentsCurrency == "" {
		repaired = repairPence(out.Payments, out.Closes)
		if repaired > 0 {
			out.Gaps = append(out.Gaps, fmt.Sprintf("eulerpool: %d ledger payments were in pence against a GBP price (over a quarter of the price); divided by 100, and dividend growth recomputed from calendar years", repaired))
			out.DividendCAGR = calendarCAGR(out.Payments, now.Year())
			return out, nil
		}
	}
	out.Source = "equity/dividends + equity/dividends-by-fy"
	if led.desk {
		out.Source = SourceDesk + " (growth on calendar years)"
		year := func(ex string) int { y, _ := strconv.Atoi(ex[:min(4, len(ex))]); return y }
		h := &DividendHistory{PaymentsPerYear: led.perYear, ByFY: yearsByDate(out.Payments, nil, led.perYear, year,
			func(y int) string { return fmt.Sprintf("%04d-12-31", y) }, on)}
		out.fromYears(h)
		return out, nil
	}
	fy, err := c.DividendsByFY(ctx, isin)
	if err != nil {
		if fatal(ctx, err) {
			return nil, err
		}
		out.Gaps = append(out.Gaps, "eulerpool: dividends by fiscal year failed: "+err.Error())
		return out, nil
	}
	h := &DividendHistory{}
	for _, r := range fy {
		y, _ := strconv.Atoi(r.FYEnd[:min(4, len(r.FYEnd))])
		if y == 0 || !r.Total.OK {
			continue
		}
		t := FYTotal{FiscalYear: y, Total: r.Total.V, Count: int(r.Count.V), FullyPaid: r.FullyPaid == "YES"}
		if fr := r.ExpectedFreq.V; r.ExpectedFreq.OK && fr > 0 && t.Count > 0 && t.Count != int(fr) && t.FullyPaid {
			t.Normalised = f(t.Total / float64(t.Count) * fr)
		}
		h.ByFY = append(h.ByFY, t)
	}
	slices.SortFunc(h.ByFY, func(a, b FYTotal) int { return a.FiscalYear - b.FiscalYear })
	if len(ahead) > 0 {
		slices.SortFunc(ahead, func(a, b Payment) int { return strings.Compare(a.ExDate, b.ExDate) })
		yearEnd := ""
		for _, r := range fy {
			yearEnd = max(yearEnd, day10(r.FYEnd))
		}
		d := &Dossier{Years: []Period{{PeriodEnd: yearEnd}}}
		h.openYears(slices.Concat(out.Payments, ahead), on, func(ex string) int { return fyOf(d, ex) })
	}
	out.fromYears(h)
	return out, nil
}

func (s *StockSeries) fromYears(h *DividendHistory) {
	streaks(h)
	s.DividendCAGR = map[string]*float64{"1y": h.CAGR1y, "3y": h.CAGR3y, "5y": h.CAGR5y, "10y": h.CAGR10y}
	s.NoCutYears, s.IncreaseYears = h.NoCutYears, h.IncreaseStreakYears
}

// fatal reports an error that ends a series rather than leaving a gap in it: a refused key, a plan
// limit or a cancelled run.
func fatal(ctx context.Context, err error) bool {
	return errors.Is(err, ErrUnauthorized) || Limited(err) || ctx.Err() != nil
}

// ETFSeries is one fund listing's monthly closes, as the vendor resolves the ISIN.
type ETFSeries struct {
	ISIN      string
	Symbol    string // the listing the vendor picked
	Currency  string
	Domicile  string
	TER       *float64
	Closes    []Close
	LastClose float64
	PriceAsOf string
	Gaps      []string
}

// ETFSeries reads etf/profile and etf/quotes (2 requests). Eulerpool carries no distributions.
func (c *Client) ETFSeries(ctx context.Context, isin string) (*ETFSeries, error) {
	return c.ETFSeriesLine(ctx, isin, Line{})
}

// ETFSeriesLine is ETFSeries on the line the investor trades where the vendor has it (see ETFLine).
func (c *Client) ETFSeriesLine(ctx context.Context, isin string, line Line) (*ETFSeries, error) {
	p, quoteID, quoteCcy, lineNote, err := c.lineProfile(ctx, isin, line)
	if err != nil {
		return nil, err
	}
	out := &ETFSeries{ISIN: isin, Symbol: p.Symbol, Currency: quoteCcy, Domicile: p.Domicile, TER: round(p.ExpenseRatio.Ptr(), 4)}
	if quoteID != isin {
		out.Symbol = quoteID
	}
	if line.Symbol != "" {
		out.Gaps = append(out.Gaps, lineNote)
	}
	qs, err := c.ETFQuotes(ctx, quoteID)
	if err != nil {
		return nil, err
	}
	if len(qs) == 0 {
		return nil, errors.New("eulerpool: no ETF quotes for " + isin)
	}
	o := OHLCV{}
	for _, q := range qs {
		o.T = append(o.T, Num{V: float64(q.Time.Unix()), OK: true})
		o.C = append(o.C, Num{V: q.Price, OK: true})
	}
	out.Gaps = append(out.Gaps, quoteGaps(qs, c.now().UTC())...)
	// A price ratio does not care about GBX against GBP as long as the series keeps one unit.
	out.Closes = monthlyCloses(o, 1)
	if n := alignUnits(out.Closes); n > 0 {
		out.Gaps = append(out.Gaps, fmt.Sprintf("eulerpool: %d monthly closes rescaled by 100 to the latest unit", n))
	}
	if len(out.Closes) > priceYears*12+1 {
		out.Closes = out.Closes[len(out.Closes)-priceYears*12-1:]
	}
	out.LastClose = out.Closes[len(out.Closes)-1].Close
	out.PriceAsOf = day(qs[len(qs)-1].Time)
	return out, nil
}

// repairPence divides by 100 each payment that is over a quarter of its ex-month close but
// plausible in pence: the vendor's LSE ledgers mix pence and pounds (NWG 2018: 2.1538 against
// a 2.35 price). It returns how many it changed.
func repairPence(ps []Payment, cs []Close) int {
	closeOf := map[string]float64{}
	for _, c := range cs {
		closeOf[c.Month] = c.Close
	}
	n := 0
	for i, p := range ps {
		c := closeOf[p.ExDate[:min(7, len(p.ExDate))]]
		if c <= 0 {
			continue
		}
		if p.DPS/c > 0.25 && p.DPS/100/c <= 0.25 {
			ps[i].DPS = math.Round(p.DPS/100*1e6) / 1e6
			n++
		}
	}
	return n
}

// ledgerToPounds is repairPence on the vendor's ledger, against the stored monthly closes; it returns the
// ex-dates of the payments it changed.
func ledgerToPounds(ledger []Dividend, closes map[string]float64) []string {
	var cs []Close
	for m, c := range closes {
		cs = append(cs, Close{Month: m, Close: c})
	}
	slices.SortFunc(cs, func(a, b Close) int { return strings.Compare(a.Month, b.Month) })
	alignUnits(cs) // a file stored before pb ep fetch aligned them
	var changed []string
	for i, p := range ledger {
		ps := []Payment{{ExDate: p.ExDate, DPS: p.Amount.V}}
		if repairPence(ps, cs) == 1 {
			ledger[i].Amount.V = ps[0].DPS
			changed = append(changed, p.ExDate)
		}
	}
	return changed
}

// yearInPounds sums a fiscal year's payments from the repaired ledger when one of them was in pence (the
// vendor's total adds pence to pounds); n is 0 for a year with none, whose total stands.
func yearInPounds(ledger []Dividend, inPence []string, r FYDividend) (total float64, n int) {
	end, ok := parseDay(day10(r.FYEnd))
	if !ok {
		return 0, 0
	}
	from, to := day(end.AddDate(-1, 0, 0)), day(end)
	in := func(ex string) bool { return day10(ex) > from && day10(ex) <= to }
	if !slices.ContainsFunc(inPence, in) {
		return 0, 0
	}
	for _, p := range ledger {
		if in(p.ExDate) {
			total += p.Amount.V
			n++
		}
	}
	return *round(&total, 6), n
}

// calendarCAGR is the dividend CAGR over 1, 3, 5 and 10 years from calendar-year totals, the
// current (partial) year left out.
func calendarCAGR(ps []Payment, year int) map[string]*float64 {
	tot := map[int]float64{}
	for _, p := range ps {
		y, _ := strconv.Atoi(p.ExDate[:min(4, len(p.ExDate))])
		if y > 0 && y < year {
			tot[y] += p.DPS
		}
	}
	last := year - 1
	out := map[string]*float64{}
	for _, n := range []int{1, 3, 5, 10} {
		a, b := tot[last-n], tot[last]
		if a > 0 && b > 0 {
			out[strconv.Itoa(n)+"y"] = round(f((math.Pow(b/a, 1/float64(n))-1)*100), 2)
		}
	}
	return out
}

// alignUnits walks back from the latest close and rescales by 100 any month that sits 30 to
// 300 times above or below the month after it: the vendor's LSE series switch between pence
// and pounds (LRE 2021). It returns how many closes it changed.
func alignUnits(cs []Close) int {
	n := 0
	for i := len(cs) - 2; i >= 0; i-- {
		next := cs[i+1].Close
		if next <= 0 || cs[i].Close <= 0 {
			continue
		}
		switch r := cs[i].Close / next; {
		case r > hundredfold && r < 300:
			cs[i].Close /= 100
			n++
		case r < 1.0/hundredfold && r > 1.0/300:
			cs[i].Close *= 100
			n++
		}
	}
	return n
}
