package pbcli

// returns_connector.go - pb ep returns from a connector's own monthly closes and dividend ledger,
// first: a name whose connector series covers the ten years asks Eulerpool for nothing.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/dossier"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// returnsYears is the longest horizon pb ep returns reports, the window a connector series must cover.
var returnsYears = returns.Horizons[len(returns.Horizons)-1]

// connectorReturns computes a name's figures from its connector blocks when the closes cover the
// longest horizon; ok is false otherwise (Eulerpool is asked as before). The ledger's own depth
// bounds the total return: a horizon it does not reach is "only K years from <source>".
func (e *env) connectorReturns(kind, ticker string, acc bool, fundYield *float64, now time.Time) (returns.Figures, bool) {
	mi, _ := e.mergeInputs(kind, ticker, nil)
	mi.SEC = nil // prices and distributions come from the connector alone here
	if mi.Connector.PriceHistory == nil {
		return returns.Figures{}, false
	}
	s, ok := dossier.MonthlyCloses(mi, returnsYears)
	if !ok || s.Origin.Kind != dossier.Connector || s.Origin.NeedsLook != "" {
		return returns.Figures{}, false
	}
	in := returns.Series{Closes: s.Closes, Accumulating: acc}
	var led dossier.Ledger
	hasLedger := false
	if mi.Connector.DividendPayments != nil {
		led, hasLedger = dossier.Dividends(mi, 0)
	}
	src := []string{s.Origin.Source + " (" + describeOrigin(s.Origin) + ")"}
	if hasLedger {
		in.Distributions = true
		for _, p := range led.Payments {
			in.Payments = append(in.Payments, returns.Payment{ExDate: p.Date(), Amount: p.PerShare})
		}
		in.Payments = returns.PaidBy(in.Payments, now.Format(time.DateOnly))
		h := led.History
		in.DividendGrowth = map[string]*float64{"1y": h.CAGR1y, "3y": h.CAGR3y, "5y": h.CAGR5y, "10y": h.CAGR10y}
		src = append(src, led.Origin.Source)
	}
	f := returns.Compute(in)
	f.AsOf, f.Source = s.Closes[len(s.Closes)-1].Month, strings.Join(src, " + ")
	if l := s.Line; l != nil {
		f.Listing = strings.TrimSpace(strings.Join([]string{l.Exchange, l.MIC, l.Currency}, " "))
	}
	last := s.Closes[len(s.Closes)-1].Close
	switch s.Adjusted {
	case broker.AdjustedTotal:
		// Closes that reinvest distributions already are the total return: the price CAGR is not.
		for _, y := range returns.Horizons {
			k := returns.Key(y)
			if f.PriceCAGR[k] != nil {
				f.TotalReturn[k] = f.PriceCAGR[k]
				delete(f.NA, "total_return_pct."+k)
			}
			f.PriceCAGR[k] = nil
			setNA(&f, "price_cagr_pct."+k, "total-return closes")
		}
		f.Notes = append(f.Notes, "the connector's closes are total-return adjusted (price_history.adjusted: total): total_return_pct is their CAGR, the price CAGR is not stated")
	case broker.AdjustedUnknown:
		f.Notes = append(f.Notes, "the connector does not say how its closes are adjusted (price_history.adjusted: unknown): if they reinvest distributions, the total return counts them twice")
	}
	if hasLedger && s.Adjusted != broker.AdjustedTotal {
		f.Notes = append([]string{returns.TotalReturnNote}, f.Notes...)
		ledgerFrom := led.Origin.From
		for _, y := range returns.Horizons {
			k := returns.Key(y)
			start := now.AddDate(-y, 0, 0).Format("2006-01-02")
			if ledgerFrom > start && f.TotalReturn[k] != nil {
				f.TotalReturn[k] = nil
				setNA(&f, "total_return_pct."+k, dossier.ShortNote(led.Origin.Years, led.Origin.Source))
			}
		}
		f.YieldPct = returns.TTMYield(in.Payments, last, now)
		f.Specials = returns.Specials(in.Payments, now)
		if h := led.History; h.NoCutYears > 0 || h.IncreaseStreakYears > 0 {
			f.Streaks = map[string]int{"no_cut": h.NoCutYears, "increase": h.IncreaseStreakYears}
		}
	}
	if kind == kindETF && !acc && fundYield != nil {
		f.YieldPct = fundYield
		f.Notes = append(f.Notes, "yield: the broker's fund data (trailing)")
	}
	if f.YieldPct == nil && !acc {
		setNA(&f, "yield_pct", returns.NoDividend)
		if !hasLedger {
			setNA(&f, "yield_pct", returns.NoSource)
		}
	}
	if acc {
		z := 0.0
		f.YieldPct = &z
	}
	if len(f.NA) == 0 {
		f.NA = nil
	}
	return f, true
}

// describeOrigin is a source's who and when, for a returns.yaml source line.
func describeOrigin(o dossier.Origin) string {
	var parts []string
	if o.By != "" {
		parts = append(parts, o.By)
	}
	if o.Provider != "" {
		parts = append(parts, "provider "+o.Provider)
	}
	if o.AsOf != "" {
		parts = append(parts, "as of "+o.AsOf)
	}
	parts = append(parts, fmt.Sprintf("%d years", o.Years))
	return strings.Join(parts, ", ")
}

type connectorFigures struct {
	kind string
	f    returns.Figures
}

// namesConnectorReturns is connectorReturns for a watchlist or command-line target.
func (e *env) namesConnectorReturns(t target, now time.Time) (connectorFigures, bool) {
	kind := kindStock
	acc, y := false, (*float64)(nil)
	if e.isFund(t) {
		kind = kindETF
		acc, y = e.fundInfo(t.Ticker, "")
	}
	f, ok := e.connectorReturns(kind, t.Ticker, acc, y, now)
	return connectorFigures{kind, f}, ok
}

// connectorFundReturns is connectorReturns for a screen fund ISIN: the first of its listings whose
// connector series covers the ten years (the listings share one series).
func (e *env) connectorFundReturns(funds []FundCandidate, isin string, now time.Time) (returns.Figures, bool) {
	for _, c := range funds {
		if c.ISIN != isin || c.Ticker == "" {
			continue
		}
		if f, ok := e.connectorReturns(kindETF, c.Ticker, strings.EqualFold(c.Class, "Acc"), nil, now); ok {
			return screenNotes(f), true
		}
	}
	return returns.Figures{}, false
}

// screenNotes drops the total-return basis note, which the Screen page states once; the connector's
// own notes (how its closes are adjusted) stay.
func screenNotes(f returns.Figures) returns.Figures {
	f.Notes = slices.DeleteFunc(f.Notes, func(n string) bool { return n == returns.TotalReturnNote })
	if len(f.Notes) == 0 {
		f.Notes = nil
	}
	return f
}
