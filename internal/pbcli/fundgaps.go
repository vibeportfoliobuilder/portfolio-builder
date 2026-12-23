package pbcli

// fundgaps.go - a fund's returns block read against what the broker knows: a window the fund is
// too young for reads "launched <date>" rather than "no history"; an Eulerpool listing on another
// exchange or in another currency than the broker's line says so; and a distributing fund's total
// return is the price CAGR plus the trailing yield only where a distribution ledger covers the
// window, labelled total_return_basis: price_plus_ttm_yield. Anything else stays a gap.

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// cloneFigures copies a returns block deeply enough to change its maps and notes.
func cloneFigures(f *returns.Figures) *returns.Figures {
	cp := *f
	cp.PriceCAGR, cp.TotalReturn, cp.DividendGrowth = maps.Clone(f.PriceCAGR), maps.Clone(f.TotalReturn), maps.Clone(f.DividendGrowth)
	cp.NA, cp.Notes = maps.Clone(f.NA), slices.Clone(f.Notes)
	return &cp
}

// LaunchedGap is the reason for a window that starts before the fund was launched.
func LaunchedGap(launched string) string { return "launched " + launched }

// launchedGaps rewords every "no history" gap whose window starts before launched.
func launchedGaps(f *returns.Figures, launched string, now time.Time) {
	at, ok := parseDate(launched)
	if !ok || f == nil {
		return
	}
	for k, why := range f.NA {
		if why != returns.NoHistory {
			continue
		}
		_, h, _ := strings.Cut(k, ".")
		var y int
		if _, err := fmt.Sscanf(h, "%dy", &y); err != nil {
			continue
		}
		if now.AddDate(-y, 0, 0).Before(at) {
			f.NA[k] = LaunchedGap(launched[:min(10, len(launched))])
		}
	}
}

// vendorVenues are the MICs an Eulerpool ticker suffix stands for (no suffix: a US venue).
func vendorVenues(symbol string) []string {
	suffix := ""
	if i := strings.LastIndex(symbol, "."); i > 0 {
		suffix = symbol[i:]
	}
	var out []string
	for mic, s := range vendorSuffix {
		if strings.EqualFold(s, suffix) {
			out = append(out, mic)
		}
	}
	slices.Sort(out)
	return out
}

// listingNote says when Eulerpool's listing ("SYMBOL CCY") is not the broker's line: another
// currency, or a ticker suffix for another venue; "" when they agree or nothing is known.
func listingNote(listing string, line broker.Line) string {
	sym, ccy, _ := strings.Cut(strings.TrimSpace(listing), " ")
	if sym == "" {
		return ""
	}
	var diff []string
	if ccy != "" && line.Currency != "" && !strings.EqualFold(ccy, line.Currency) {
		diff = append(diff, fmt.Sprintf("it is in %s, the broker's line in %s", strings.ToUpper(ccy), strings.ToUpper(line.Currency)))
	}
	mic := strings.ToUpper(cmpOr(line.MIC, line.Exchange))
	if _, known := vendorSuffix[mic]; known && !slices.Contains(vendorVenues(sym), mic) {
		diff = append(diff, fmt.Sprintf("it trades on another exchange than the broker's line on %s", mic))
	}
	if len(diff) == 0 {
		return ""
	}
	return fmt.Sprintf("price series is Eulerpool's listing %s, not the broker's line: %s", listing, strings.Join(diff, "; "))
}

// ledgerCovers reports a distribution ledger that covers the y-year window to now: the ledger
// says it starts by then, or it holds a paid distribution in the window's first year, and it
// holds one in the last 13 months.
func ledgerCovers(dp *broker.DividendPayments, y int, now time.Time) bool {
	if dp == nil {
		return false
	}
	var dates []string
	for _, p := range dp.Payments {
		if d := cmpOr(p.ExDate, p.PayDate); !p.Estimated && d != "" {
			dates = append(dates, d[:min(10, len(d))])
		}
	}
	if len(dates) == 0 {
		return false
	}
	slices.Sort(dates)
	start := now.AddDate(-y, 0, 0)
	recent := now.AddDate(0, -13, 0).Format("2006-01-02")
	if dates[len(dates)-1] < recent {
		return false
	}
	if from, ok := parseDate(dp.From); ok && !from.After(start) {
		return true
	}
	return dates[0] <= start.AddDate(1, 0, 0).Format("2006-01-02")
}

// approxTotalReturn fills a distributing fund's missing total returns with the price CAGR plus the
// trailing yield, for each window the ledger covers, and labels the block; it reports whether it
// filled any.
func approxTotalReturn(f *returns.Figures, dp *broker.DividendPayments, now time.Time) bool {
	if f == nil || f.YieldPct == nil || *f.YieldPct <= 0 {
		return false
	}
	var done []string
	for _, y := range returns.Horizons {
		k := returns.Key(y)
		if f.TotalReturn[k] != nil || f.NA["total_return_pct."+k] != returns.NoSource || f.PriceCAGR[k] == nil || !ledgerCovers(dp, y, now) {
			continue
		}
		v := math.Round((*f.PriceCAGR[k]+*f.YieldPct)*100) / 100
		if f.TotalReturn == nil {
			f.TotalReturn = map[string]*float64{}
		}
		f.TotalReturn[k] = &v
		delete(f.NA, "total_return_pct."+k)
		done = append(done, k)
	}
	if len(done) == 0 {
		return false
	}
	if len(f.NA) == 0 {
		f.NA = nil
	}
	f.TotalReturnBasis = returns.TotalPricePlusTTMYield
	f.Notes = append(f.Notes, fmt.Sprintf("total return %s: an approximation, the price CAGR plus the trailing yield (total_return_basis: %s), since the broker's distribution ledger (broker.yaml dividend_payments, %s) covers those windows",
		strings.Join(done, ", "), returns.TotalPricePlusTTMYield, cmpOr(dp.Source, "connector")))
	return true
}

// savedETF is the broker.yaml a connector saved for a fund, nil when there is none.
func (e *env) savedETF(ticker string) *broker.ETF {
	var etf broker.ETF
	if ok, err := e.readYAML(&etf, "etfs", dirName(ticker), broker.File); !ok || err != nil {
		return nil
	}
	return &etf
}

// fundNameExtras applies the launch date and the ledger approximation to a watchlist fund's block.
func (e *env) fundNameExtras(ticker string, f *returns.Figures, now time.Time) {
	etf := e.savedETF(ticker)
	if etf == nil {
		return
	}
	if etf.Fund != nil {
		launchedGaps(f, etf.Fund.Launched, now)
	}
	approxTotalReturn(f, etf.DividendPayments, now)
}

// fundRowExtras applies the launch date, the listing note and the ledger approximation to one
// screen fund row's own copy of its ISIN's block.
func (e *env) fundRowExtras(c *FundCandidate, now time.Time) {
	if c.Returns == nil {
		return
	}
	f := cloneFigures(c.Returns)
	etf := e.savedETF(c.Ticker)
	if etf != nil && etf.Fund != nil && c.ISIN != "" && etf.Fund.ISIN != "" && !strings.EqualFold(etf.Fund.ISIN, c.ISIN) {
		etf = nil // another fund under the same ticker
	}
	launched := ""
	if c.BrokerFacts != nil {
		launched = c.BrokerFacts.Launched
	}
	if launched == "" && etf != nil && etf.Fund != nil {
		launched = etf.Fund.Launched
	}
	launchedGaps(f, launched, now)
	if n := listingNote(f.Listing, broker.Line{Exchange: c.Exchange, MIC: c.MIC, Currency: c.Currency}); n != "" && !slices.Contains(f.Notes, n) {
		f.Notes = append(f.Notes, n)
	}
	if etf != nil {
		approxTotalReturn(f, etf.DividendPayments, now)
	}
	c.Returns = f
}
