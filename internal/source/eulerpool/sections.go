package eulerpool

// sections.go - a light refresh: renew some blocks of an existing dossier (pb ep fetch --sections)
// and keep the others, so a name that just reported costs about 13 requests instead of 20.

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The sections a light refresh can renew, with the routes each asks for.
const (
	SectionQuarterly = "quarterly" // quarterly income, balance, cash flow + LTM: 4
	SectionAnnual    = "annual"    // annual income, balance, cash flow: 3 (+ the quarterly balance sheet)
	SectionDividends = "dividends" // desk/dividends, dividend-safety: 2 (+2, dividends and its by-fy, when the desk's cannot be used)
	SectionAnalyst   = "analyst"   // estimates, price-target: 2
	SectionPrice     = "price"     // overview, candles: 2 (+1, ohlcv, when the candles are in another currency)
	SectionRatios    = "ratios"    // metrics, valuation-history: 2
	SectionOwnership = "ownership" // ownership, fund ownership: 2
	SectionInsider   = "insider"   // Form 4 or EU insiders: 1
	// The two that only --sections (or --only) asks for: a full fetch leaves them out, and a refresh keeps
	// what the file has. Both are a second source with holes (segments.go).
	SectionSegments = "segments" // revenue-segments: 1
	SectionFilings  = "filings"  // events/filings: 1
)

// Sections are every section, in the order a refresh fetches them.
var Sections = []string{SectionQuarterly, SectionAnnual, SectionPrice, SectionRatios, SectionAnalyst, SectionDividends, SectionOwnership, SectionInsider, SectionSegments, SectionFilings}

// sectionRoutes are the route prefixes each section's data comes from, for its fetched date. The
// quarterly balance sheet feeds the annual balance lines too.
var sectionRoutes = map[string][]string{
	SectionQuarterly: {string(IncomeQuarterly), string(BalanceQuarterly), string(CashQuarterly), "equity/financials-ltm/"},
	SectionAnnual:    {string(IncomeAnnual), string(BalanceAnnual), string(CashflowAnnual), string(BalanceQuarterly)},
	SectionDividends: {"desk/dividends/", "equity/dividends/", "equity/dividends-by-fy/", "equity/dividend-safety/"},
	SectionAnalyst:   {"equity/estimates/", "equity/price-target/"},
	SectionPrice:     {"equity/overview/", "equity/candles/", "charting/ohlcv/"},
	SectionRatios:    {"equity/metrics/", "equity/valuation-history/"},
	SectionOwnership: {"equity/ownership/", "sentiment/fund-ownership/"},
	SectionInsider:   {"equity/sec-form4/", "equity/insider-trades-eu/"},
	SectionSegments:  {"equity/revenue-segments/"},
	SectionFilings:   {"events/filings/"},
}

// ParseSections reads a comma-separated list of sections, each once, in Sections order.
func ParseSections(list string) ([]string, error) {
	want := map[string]bool{}
	for _, p := range strings.Split(list, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if !slices.Contains(Sections, p) {
			return nil, fmt.Errorf("unknown section %q (sections: %s)", p, strings.Join(Sections, ", "))
		}
		want[p] = true
	}
	if len(want) == 0 {
		return nil, fmt.Errorf("no section named (sections: %s)", strings.Join(Sections, ", "))
	}
	var out []string
	for _, s := range Sections {
		if want[s] {
			out = append(out, s)
		}
	}
	return out, nil
}

// gapMarkers attribute a data gap to the section whose routes produce it, so a refresh replaces
// that section's gaps and keeps the rest. Checked in order; a gap matching none is kept.
var gapMarkers = []struct{ marker, section string }{
	{"(vendor-wide, full text", ""}, // recomputed on every refresh
	{"quarterly income statement", SectionQuarterly},
	{"quarterly balance sheet", SectionQuarterly},
	{"quarterly cash-flow statement", SectionQuarterly},
	{"trailing-twelve-month financials", SectionQuarterly},
	{"annual income statement", SectionAnnual},
	{"annual balance sheet", SectionAnnual},
	{"annual cash-flow statement", SectionAnnual},
	{"the latest annual statement is", SectionAnnual},
	{"valuation history", SectionRatios},
	{"metrics", SectionRatios},
	{"price target", SectionAnalyst},
	{"analyst estimates", SectionAnalyst},
	{"overview (ticker, price)", SectionPrice},
	{"daily prices", SectionPrice},
	{"LSE prices are quoted in GBX", SectionPrice},
	{"dividend", SectionDividends},
	{"ownership", SectionOwnership},
	{"insider", SectionInsider},
	{"Form 4", SectionInsider},
	{"revenue segments", SectionSegments},
	{"company filings", SectionFilings},
}

// gapSection is the section a gap belongs to; vendorWide marks the one-line vendor-wide summary.
func gapSection(g string) (section string, vendorWide bool) {
	for _, m := range gapMarkers {
		if strings.Contains(g, m.marker) {
			return m.section, m.section == ""
		}
	}
	return "", false
}

// Refresh renews the named sections of old and keeps every other block as it was: the identity
// (no equity/profile request: the ISIN and country come from old), the other sections and their
// gaps. The derived figures (ratios from the TTM, the dividend yield, the share-count trend) are
// recomputed from the merged dossier, AsOf stays the last full fetch's, and SectionsAsOf dates the
// renewed sections. A limit or a refused key in any section returns an error, so the old file stays.
func (c *Client) Refresh(ctx context.Context, old *Dossier, sections []string) (*Dossier, error) {
	if old == nil || old.ISIN == "" {
		return nil, fmt.Errorf("eulerpool: a light refresh needs an existing dossier with an ISIN")
	}
	now := c.now().UTC()
	ctx, log := WithFetchLog(ctx)
	want := map[string]bool{}
	for _, s := range sections {
		want[s] = true
	}
	d := *old
	d.SectionsAsOf = maps.Clone(old.SectionsAsOf)
	d.SectionsFetched = maps.Clone(old.SectionsFetched)
	d.DataGaps = nil
	for _, g := range old.DataGaps {
		if sec, vendor := gapSection(g); !vendor && !want[sec] {
			d.DataGaps = append(d.DataGaps, g)
		}
	}
	s := &fetchState{d: &d}
	isin, country := old.ISIN, old.Identity.Country

	ticker := old.Ticker
	var ov Overview
	if want[SectionPrice] {
		var err error
		ov, err = c.Overview(ctx, isin)
		s.soft(ctx, "overview (ticker, price)", err)
		ticker = cmp.Or(ov.Ticker, old.Ticker)
		d.Ticker, d.Identity.AAQS = ticker, ov.AAQS.Ptr()
	}
	scale := 1.0
	if d.Currency == "GBP" && strings.HasSuffix(ticker, ".L") {
		scale = 0.01
		if want[SectionPrice] {
			s.gap("eulerpool: LSE prices are quoted in GBX (pence); price, 52-week range, market cap, monthly closes and price targets were divided by 100 to GBP")
		}
	}
	if w := (stmtWant{annual: want[SectionAnnual], quarterly: want[SectionQuarterly], valuation: want[SectionRatios]}); w != (stmtWant{}) {
		c.fetchStatementsFor(ctx, s, isin, now, w)
	}
	if want[SectionPrice] {
		d.Price = Price{}
		c.fetchPrice(ctx, s, isin, ov, scale, now)
	}
	if want[SectionRatios] {
		d.Ratios = Ratios{}
		c.fetchRatios(ctx, s, isin, ov, scale)
	}
	if want[SectionAnalyst] {
		d.Analyst = nil
		c.fetchAnalyst(ctx, s, isin, country, scale, now)
	}
	if want[SectionDividends] {
		d.Dividends, d.VendorSafety = nil, nil
		c.fetchDividends(ctx, s, isin, ticker, scale, now)
	} else if d.Dividends != nil && want[SectionPrice] {
		// The yield is the trailing dividends over the price just renewed.
		h := *d.Dividends
		d.Dividends = &h
		h.Yield = d.trailingYield()
	}
	if want[SectionOwnership] {
		var shares Num
		if old.Shares.Outstanding != nil {
			shares = Num{V: *old.Shares.Outstanding, OK: true}
		}
		d.Shares = Shares{}
		c.fetchOwnership(ctx, s, isin, Profile{Country: country, Shares: shares})
	} else if want[SectionAnnual] {
		d.Shares.ShareCountTrend = shareCountTrend(d.Years)
	}
	if want[SectionInsider] {
		d.Insider = nil
		c.fetchInsider(ctx, s, isin, country, now)
	}
	if want[SectionSegments] {
		c.fetchSegments(ctx, s, isin, now)
	}
	if want[SectionFilings] {
		c.fetchFilings(ctx, s, isin, now)
	}
	if s.fatal != nil {
		return nil, s.fatal
	}
	// The derived ratios are recomputed from the merged blocks; a stale one is never carried.
	r := &d.Ratios
	r.PayoutRatio, r.FCFPayoutRatio, r.OCFPayoutRatio, r.DebtToFCF, r.DividendYield, r.PEGY, r.PEGYBasis = nil, nil, nil, nil, nil, nil, ""
	finishRatios(&d)
	s.vendor = []VendorGap{gapAltmanZ}
	if len(d.Years) > 0 {
		s.vendor = append(s.vendor, gapBalance)
	}
	if d.Dividends != nil && d.Dividends.Source != SourceDesk {
		s.vendor = append(s.vendor, gapSpecial)
	}
	s.finishVendorGaps()
	if d.SectionsAsOf == nil {
		d.SectionsAsOf = map[string]string{}
	}
	for _, sec := range sections {
		d.SectionsAsOf[sec] = day(now)
		if f := log.OldestDay(sectionRoutes[sec]...); f != "" {
			if d.SectionsFetched == nil {
				d.SectionsFetched = map[string]string{}
			}
			d.SectionsFetched[sec] = f
		} else {
			delete(d.SectionsFetched, sec)
		}
	}
	return &d, nil
}
