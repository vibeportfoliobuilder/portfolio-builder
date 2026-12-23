package pbcli

// derive_drawdown.go - the realised worst fall for the stress test: returns.yaml's when pb ep returns
// ran, else from the month-end closes already stored (financial_data.yaml price.monthly_closes, else
// a connector's broker.yaml price_history), with its peak and trough months.

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// deriveDrawdown fills max_drawdown_pct when returns.yaml did not, and notes a one-month fall that
// sits on a split ratio (an unadjusted split reads as a crash).
func (e *env) deriveDrawdown(out *Derived, d eulerpool.Dossier, ly broker.Stock, lyOK bool) {
	var f returns.Figures
	if ok, _ := e.readYAML(&f, "stocks", out.Ticker, "returns.yaml"); ok && f.MaxDrawdownPct != nil {
		out.MaxDrawdownPct, out.MaxDrawdownFrom, out.MaxDrawdownTo = f.MaxDrawdownPct, f.MaxDrawdownFrom, f.MaxDrawdownTo
		out.MaxDrawdownSource = "returns.yaml: max_drawdown_pct (pb ep returns, as_of " + f.AsOf + ")"
		return
	}
	cs, src := closesOf(d.Price.MonthlyCloses), "financial_data.yaml: price.monthly_closes"
	if len(cs) < 2 && lyOK && ly.PriceHistory != nil {
		cs, src = brokerMonthCloses(ly.PriceHistory), "broker.yaml: price_history ("+ly.PriceHistory.Source+", adjusted: "+ly.PriceHistory.Adjusted+")"
	}
	if len(cs) < 2 {
		if out.NA == nil {
			out.NA = map[string]string{}
		}
		out.NA["max_drawdown_pct"] = returns.NoHistory
		return
	}
	pct, from, to := returns.MaxDrawdown(cs)
	if pct == nil {
		return
	}
	out.MaxDrawdownPct, out.MaxDrawdownFrom, out.MaxDrawdownTo = pct, from, to
	out.MaxDrawdownSource = fmt.Sprintf("%s, %d month-end closes %s to %s", src, len(cs), cs[0].Month, cs[len(cs)-1].Month)
	if m, k := splitLikeFall(cs); m != "" {
		out.DataGaps = append(out.DataGaps, fmt.Sprintf("pb derive: data quality: the close falls to about 1/%g in %s (%s): an unadjusted %g-for-1 split, not a crash? max_drawdown_pct may be overstated: check the split history",
			k, m, src, k))
	}
}

// brokerMonthCloses folds a connector's closes into one close per month (the month's last date).
func brokerMonthCloses(ph *broker.PriceHistory) []returns.Close {
	last := map[string]broker.DatedClose{}
	for _, c := range ph.Closes {
		if len(c.Date) < 7 || c.Close <= 0 {
			continue
		}
		m := c.Date[:7]
		if c.Date >= last[m].Date {
			last[m] = c
		}
	}
	out := make([]returns.Close, 0, len(last))
	for m, c := range last {
		out = append(out, returns.Close{Month: m, Close: c.Close})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Month < out[j].Month })
	return out
}

// splitLikeFall is the first month whose close is within 6% of 1/k of the month before (k a split
// factor), and k; "" when none.
func splitLikeFall(cs []returns.Close) (string, float64) {
	for i := 1; i < len(cs); i++ {
		if cs[i-1].Close <= 0 {
			continue
		}
		r := cs[i].Close / cs[i-1].Close
		for _, k := range splitFactors {
			if math.Abs(r*k-1) <= 0.06 {
				return strings.TrimSpace(cs[i].Month), k
			}
		}
	}
	return "", 0
}
