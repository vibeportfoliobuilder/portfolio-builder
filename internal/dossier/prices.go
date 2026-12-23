package dossier

// prices.go - the monthly closes: a connector's price_history of the line the investor buys, else
// Eulerpool's monthly closes. The SEC has no prices.

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// Series is the merged monthly closes, oldest first, with the line they belong to and what the
// closes are adjusted for (split, total or unknown).
type Series struct {
	Origin   Origin
	Closes   []returns.Close
	Line     *broker.Line
	Adjusted string
}

// MonthlyCloses merges the monthly closes for a rule that needs need years of them.
func MonthlyCloses(in Inputs, need int) (Series, bool) {
	var cs []candidate[Series]
	if s, ok := connectorSeries(in.Connector.PriceHistory, in.connectorFile()+" price_history"); ok {
		cs = append(cs, candidate[Series]{s.Origin, s})
	}
	if s, ok := vendorSeries(in.Vendor); ok {
		cs = append(cs, candidate[Series]{s.Origin, s})
	}
	c, ok := pick(in.Order.For(BlockPrices), cs, need)
	if !ok {
		return Series{}, false
	}
	s := c.value
	s.Origin = c.origin
	return s, true
}

func connectorSeries(p *broker.PriceHistory, source string) (Series, bool) {
	if p == nil || !strings.EqualFold(strings.TrimSpace(p.Interval), broker.IntervalMonth) {
		return Series{}, false
	}
	byMonth := map[string]float64{}
	for _, c := range p.Closes {
		if len(c.Date) >= 7 && c.Close > 0 {
			byMonth[c.Date[:7]] = c.Close // the last row of a month is its close
		}
	}
	if len(byMonth) == 0 {
		return Series{}, false
	}
	adj, _ := p.Adjustment()
	s := Series{Origin: metaOrigin(Connector, source, p.Meta), Line: p.Line, Adjusted: adj, Closes: sortedCloses(byMonth)}
	s.Origin.Years = spanYears(s.Closes)
	s.Origin.From = cmp.Or(s.Origin.From, s.Closes[0].Month)
	s.Origin.To = cmp.Or(s.Origin.To, s.Closes[len(s.Closes)-1].Month)
	return s, true
}

func vendorSeries(d *eulerpool.Dossier) (Series, bool) {
	if d == nil || len(d.Price.MonthlyCloses) == 0 {
		return Series{}, false
	}
	s := Series{Origin: Origin{Source: "financial_data.yaml price.monthly_closes", Kind: Vendor, By: "eulerpool", AsOf: cmp.Or(d.SectionsAsOf[eulerpool.SectionPrice], d.AsOf)},
		Adjusted: broker.AdjustedUnknown, Closes: sortedCloses(d.Price.MonthlyCloses)}
	s.Origin.Years = spanYears(s.Closes)
	s.Origin.From, s.Origin.To = s.Closes[0].Month, s.Closes[len(s.Closes)-1].Month
	return s, true
}

func sortedCloses(m map[string]float64) []returns.Close {
	out := make([]returns.Close, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, returns.Close{Month: k, Close: m[k]})
	}
	return out
}

// spanYears is the whole years between the first and the last month.
func spanYears(cs []returns.Close) int {
	if len(cs) < 2 {
		return 0
	}
	ym := func(s string) int {
		y, m := 0, 0
		for _, ch := range s[:4] {
			y = y*10 + int(ch-'0')
		}
		for _, ch := range s[5:7] {
			m = m*10 + int(ch-'0')
		}
		return y*12 + m
	}
	return (ym(cs[len(cs)-1].Month) - ym(cs[0].Month)) / 12
}
