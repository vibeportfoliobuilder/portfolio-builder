package pbcli

// derive_quality.go - vendor artefacts flagged in derived.yaml data_gaps before an agent reads them as
// facts: split artefacts in the share count, a one-off dividend at either end of a growth window,
// implausible year-on-year jumps, an aggregate payout that disagrees with the per-share one, a
// dividend currency the broker declares otherwise, and (across names) ratios or quarterly lines that
// two companies share to the last digit. Each line names its file and field; nothing is changed.

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

const (
	qualityPrefix = "pb derive: data quality: "
	// splitTolerance is how close a year-on-year share-count ratio must sit to a split factor.
	splitTolerance = 0.08
	// spikeFactor is how far a fiscal year's dividend must stand above both neighbours to be a one-off.
	spikeFactor = 1.3
	// jumpFactor is the year-on-year change (either way) in revenue or assets that is implausible
	// without an event; debtJumpFactor the same for total debt, when the change is also large
	// against the balance sheet (debtJumpAssetsShare of assets).
	jumpFactor          = 3.0
	debtJumpFactor      = 2.0
	debtJumpAssetsShare = 0.1
	// payoutGapPP is how far, in percentage points, the aggregate and per-share payouts may differ.
	payoutGapPP = 10.0
)

// dataQuality is the per-name checks over the dossier as repaired and the broker's file.
func dataQuality(d eulerpool.Dossier, out Derived) []string {
	var gaps []string
	gaps = append(gaps, shareSplitArtefacts(d)...)
	gaps = append(gaps, oneOffDividends(d.Dividends)...)
	gaps = append(gaps, implausibleJumps(d)...)
	if g := payoutDisagrees(d, out); g != "" {
		gaps = append(gaps, g)
	}
	return gaps
}

// shareSplitArtefacts flags a fiscal year whose share count is about k (or 1/k) times the year
// before's, k a split factor: the vendor mixing pre- and post-split counts, not a k-fold issue.
func shareSplitArtefacts(d eulerpool.Dossier) []string {
	type pt struct {
		period string
		v      float64
	}
	var ps []pt
	src := "shares.share_count_trend"
	for _, s := range d.Shares.ShareCountTrend {
		if s.Shares > 0 {
			ps = append(ps, pt{s.Period, s.Shares})
		}
	}
	if len(ps) < 2 {
		ps, src = nil, "years[].statements.diluted_shares"
		for _, y := range d.Years {
			if v := y.Statements.DilutedShares; v != nil && *v > 0 {
				ps = append(ps, pt{cmpOr(strconv.Itoa(y.FiscalYear), y.PeriodEnd), *v})
			}
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].period < ps[j].period })
	var out []string
	for i := 1; i < len(ps); i++ {
		r := ps[i].v / ps[i-1].v
		for _, k := range splitFactors {
			up, down := math.Abs(r/k-1) <= splitTolerance, math.Abs(r*k-1) <= splitTolerance
			if !up && !down {
				continue
			}
			how := fmt.Sprintf("×%g", k)
			if down {
				how = fmt.Sprintf("÷%g", k)
			}
			out = append(out, fmt.Sprintf("%sfinancial_data.yaml %s goes from %s m (%s) to %s m (%s), %s: a split counted in some years and not others, not a %s; compare per-share figures across it with care",
				qualityPrefix, src, gnum(ps[i-1].v), ps[i-1].period, gnum(ps[i].v), ps[i].period, how, map[bool]string{true: "dilution", false: "buyback"}[up]))
			break
		}
	}
	return out
}

// oneOffDividends flags a fiscal year whose dividend stands spikeFactor above both neighbours when it
// is the first or last year of a growth rate dividend_history states: a one-off at the start makes the
// rate too low, at the end too high.
func oneOffDividends(h *eulerpool.DividendHistory) []string {
	if h == nil {
		return nil
	}
	var ys []eulerpool.FYTotal
	for _, y := range h.ByFY {
		if y.FullyPaid && fyValue(y) > 0 {
			ys = append(ys, y)
		}
	}
	if len(ys) < 3 {
		return nil
	}
	last := ys[len(ys)-1].FiscalYear
	spike := map[int]string{}
	for i := 1; i+1 < len(ys); i++ {
		a, b, c := fyValue(ys[i-1]), fyValue(ys[i]), fyValue(ys[i+1])
		if ys[i-1].FiscalYear == ys[i].FiscalYear-1 && ys[i+1].FiscalYear == ys[i].FiscalYear+1 && b >= spikeFactor*math.Max(a, c) {
			spike[ys[i].FiscalYear] = fmt.Sprintf("FY%d's %s against FY%d's %s and FY%d's %s", ys[i].FiscalYear, gnum(b), ys[i-1].FiscalYear, gnum(a), ys[i+1].FiscalYear, gnum(c))
		}
	}
	var out []string
	for _, w := range []struct {
		n int
		v *float64
	}{{1, h.CAGR1y}, {3, h.CAGR3y}, {5, h.CAGR5y}, {10, h.CAGR10y}} {
		if w.v == nil {
			continue
		}
		for _, end := range []struct {
			fy  int
			how string
		}{{last - w.n, "starts at a one-off year, so the rate reads too low"}, {last, "ends at a one-off year, so the rate reads too high"}} {
			if s, ok := spike[end.fy]; ok {
				out = append(out, fmt.Sprintf("%sdividend_growth_pct.%dy (%s%%) %s: financial_data.yaml dividend_history.by_fy %s (a special or an extra payment?); quote the growth with this caveat or from the regular payments",
					qualityPrefix, w.n, gnum(*w.v), end.how, s))
			}
		}
	}
	return out
}

func fyValue(y eulerpool.FYTotal) float64 {
	if y.Normalised != nil {
		return *y.Normalised
	}
	return y.Total
}

// implausibleJumps flags revenue or assets moving jumpFactor-fold in a year, and total debt moving
// debtJumpFactor-fold by more than a tenth of assets: a vendor's definition change or a unit slip
// more often than an event, so the figure is checked before it is cited.
func implausibleJumps(d eulerpool.Dossier) []string {
	ys := slices.Clone(d.Years)
	sort.SliceStable(ys, func(i, j int) bool { return ys[i].PeriodEnd < ys[j].PeriodEnd })
	fields := []struct {
		name   string
		get    func(eulerpool.Statements) *float64
		factor float64
	}{
		{"revenue", func(s eulerpool.Statements) *float64 { return s.Revenue }, jumpFactor},
		{"assets", func(s eulerpool.Statements) *float64 { return s.Assets }, jumpFactor},
		{"total_debt", func(s eulerpool.Statements) *float64 { return s.TotalDebt }, debtJumpFactor},
	}
	var out []string
	for i := 1; i < len(ys); i++ {
		for _, f := range fields {
			a, b := f.get(ys[i-1].Statements), f.get(ys[i].Statements)
			if a == nil || b == nil || *a <= 0 || *b <= 0 {
				continue
			}
			r := *b / *a
			if r < f.factor && r > 1/f.factor {
				continue
			}
			if f.name == "total_debt" {
				as := ys[i].Statements.Assets
				if as == nil || *as <= 0 || math.Abs(*b-*a) < debtJumpAssetsShare**as {
					continue
				}
			}
			out = append(out, fmt.Sprintf("%sfinancial_data.yaml years %s %s is %.1f× %s's %s: an implausible jump without an acquisition, a spin-off or a definition change; check it in the filing before citing it",
				qualityPrefix, fyLabel(ys[i]), f.name+" "+gnum(*b), r, fyLabel(ys[i-1]), gnum(*a)))
		}
	}
	return out
}

func fyLabel(p eulerpool.Period) string {
	if p.FiscalYear > 0 {
		return "FY" + strconv.Itoa(p.FiscalYear)
	}
	return p.PeriodEnd
}

// payoutDisagrees compares derived.yaml's payout (the aggregate line: dividends paid over net income)
// with the per-share payout (the trailing dividend over TTM diluted EPS), in one currency.
func payoutDisagrees(d eulerpool.Dossier, out Derived) string {
	h := d.Dividends
	if out.PayoutPct == nil || h == nil || h.TTMPerShare == nil || *h.TTMPerShare <= 0 || d.TTM == nil {
		return ""
	}
	eps := d.TTM.Statements.EPSDiluted
	if eps == nil || *eps <= 0 || !strings.EqualFold(normCcy(h.Currency), normCcy(cmpOr(d.Currency, d.PriceCurrency))) {
		return ""
	}
	per := *h.TTMPerShare / *eps * 100
	if math.Abs(per-*out.PayoutPct) <= payoutGapPP {
		return ""
	}
	return fmt.Sprintf("%spayout_pct %s%% (dividends paid over net income, financial_data.yaml ratios.payout_ratio) against %.1f%% per share (dividend_history.ttm_per_share %s / ttm.statements.eps_diluted %s): the aggregate and per-share lines disagree (a cash-flow window, minorities or a share-count change); cite both",
		qualityPrefix, gnum(*out.PayoutPct), per, gnum(*h.TTMPerShare), gnum(*eps))
}

// brokerDeclaredCurrency is the dividend currency broker.yaml states for this instrument: its newest
// paid (not estimated) dividend_payments row, else its newest dividend event; "" without either.
func brokerDeclaredCurrency(ly broker.Stock) (string, string) {
	if dp := ly.DividendPayments; dp != nil {
		best, when := "", ""
		for _, p := range dp.Payments {
			if p.Estimated || p.Currency == "" {
				continue
			}
			if k := cmpOr(p.ExDate, p.PayDate); k >= when {
				best, when = normCcy(p.Currency), k
			}
		}
		if best != "" {
			return best, "broker.yaml: dividend_payments (" + when + ")"
		}
	}
	best, when := "", ""
	for _, ev := range ly.Events {
		if !strings.Contains(strings.ToUpper(ev.Type), "DIVIDEND") || ev.Currency == "" {
			continue
		}
		if ev.InstrumentID != "" && ly.Instrument.ID != "" && ev.InstrumentID != ly.Instrument.ID {
			continue // another line's event
		}
		if k := cmpOr(ev.ExDate, ev.Time); k >= when {
			best, when = normCcy(ev.Currency), k
		}
	}
	if best != "" {
		return best, "broker.yaml: upcoming_events " + day10s(when)
	}
	return "", ""
}

// declaredDividendCurrency sets dividend_currency to the broker's declared currency when the vendor's
// differs; the credited currency (derive_ccy.go) is decided after it.
func declaredDividendCurrency(out *Derived, ly broker.Stock) {
	c, src := brokerDeclaredCurrency(ly)
	if c == "" || out.DividendCurrency == "" || c == out.DividendCurrency {
		return
	}
	out.DataGaps = append(out.DataGaps, fmt.Sprintf("%sdividend_currency %s from %s, the currency the dividend is declared in; financial_data.yaml dividend_history.currency says %s (the vendor's)",
		qualityPrefix, c, src, out.DividendCurrency))
	out.DividendCurrency = c
}

// crossNameChecks flags, on every derived name, a ratio (ratios.roic, roe, roa) or a quarter's
// revenue, op_income or net_income that another stock of this call or of data/watchlist.yaml
// states to the last digit: two companies rarely share one, a vendor copying a row does.
func (e *env) crossNameChecks(ds []Derived) {
	if len(ds) == 0 {
		return
	}
	dossiers := map[string]eulerpool.Dossier{}
	var names []string
	add := func(t string) {
		if _, seen := dossiers[t]; seen {
			return
		}
		var d eulerpool.Dossier
		if ok, _ := e.readYAML(&d, "stocks", t, "financial_data.yaml"); ok {
			dossiers[t] = d
			names = append(names, t)
		}
	}
	for _, d := range ds {
		add(d.Ticker)
	}
	if w, err := e.readWatchlist(); err == nil {
		for _, it := range w.Items {
			if it.Kind != kindETF {
				add(dirName(it.Ticker))
			}
		}
	}
	for i := range ds {
		me, ok := dossiers[ds[i].Ticker]
		if !ok {
			continue
		}
		for _, other := range names {
			if other == ds[i].Ticker {
				continue
			}
			for _, g := range sharedFigures(me, dossiers[other], other) {
				if !slices.Contains(ds[i].DataGaps, g) {
					ds[i].DataGaps = append(ds[i].DataGaps, g)
				}
			}
		}
	}
}

// sharedFigures lists what a and b (named other) state identically.
func sharedFigures(a, b eulerpool.Dossier, other string) []string {
	var out []string
	where := "data/stocks/" + other + "/financial_data.yaml"
	for _, r := range []struct {
		name string
		x, y *float64
	}{{"roic", a.Ratios.ROIC, b.Ratios.ROIC}, {"roe", a.Ratios.ROE, b.Ratios.ROE}, {"roa", a.Ratios.ROA, b.Ratios.ROA}} {
		if r.x != nil && r.y != nil && *r.x == *r.y && math.Abs(*r.x) >= 0.5 {
			out = append(out, fmt.Sprintf("%sratios.%s %s is also %s's (%s): two companies rarely share a ratio to the last digit, a vendor copy is likely; check it before citing", qualityPrefix, r.name, gnum(*r.x), other, where))
		}
	}
	for _, q := range a.Quarters {
		for _, p := range b.Quarters {
			if daysApart(q.PeriodEnd, p.PeriodEnd) > 15 {
				continue
			}
			for _, f := range []struct {
				name string
				x, y *float64
			}{{"revenue", q.Statements.Revenue, p.Statements.Revenue}, {"op_income", q.Statements.OpIncome, p.Statements.OpIncome}, {"net_income", q.Statements.NetIncome, p.Statements.NetIncome}} {
				if f.x != nil && f.y != nil && *f.x == *f.y && math.Abs(*f.x) >= 1 {
					out = append(out, fmt.Sprintf("%squarters %s %s %s is also %s's for the same quarter (%s): a vendor copy is likely; check it in the filing before citing", qualityPrefix, q.PeriodEnd, f.name, gnum(*f.x), other, where))
				}
			}
		}
	}
	return out
}
