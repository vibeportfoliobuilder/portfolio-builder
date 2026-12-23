package rules

// correlation.go - measured correlation for pb portfolio check: monthly simple returns of each
// line's own closes over the last CorrWindowMonths, the weight-weighted average pairwise ρ, the same
// over the months the benchmark fell, the effective number of bets, and the pairs over the
// strategy's max_pair_correlation. Each line is in its own currency: data/ holds no FX history.

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

// The correlation window and the history a figure needs: fixed data-quality definitions, not limits.
const (
	CorrWindowMonths  = 120 // monthly returns read, to the latest month any line has
	CorrMinMonths     = 36  // common return months a pair needs, else insufficient_history
	CorrMinDownMonths = 12  // common months of a falling benchmark the down-market ρ needs
	corrTopPairs      = 5   // pairs listed when max_pair_correlation is unset
)

// EffectiveBetsBasis is how effective_bets is read.
const EffectiveBetsBasis = "(Σw)² / ΣᵢΣⱼ wᵢwⱼρᵢⱼ over the lines with history: equal volatility assumed"

// MonthClose is one month's last close ("YYYY-MM").
type MonthClose struct {
	Month string  `yaml:"month" json:"month"`
	Close float64 `yaml:"close" json:"close"`
}

// CorrSeries is one line's closes and the file and field they were read from.
type CorrSeries struct {
	Ticker string
	Source string
	Closes []MonthClose
}

// CorrInput is what the correlation reads: one series per allocation line (same order; an empty
// series is a line with no history) and the benchmark's closes.
type CorrInput struct {
	Lines           []CorrSeries
	Benchmark       []MonthClose
	BenchmarkSource string
}

// Correlation is the report's correlation block.
type Correlation struct {
	Window                *CorrWindow `yaml:"window,omitempty" json:"window,omitempty"`
	WeightedAvg           *float64    `yaml:"weighted_avg,omitempty" json:"weighted_avg,omitempty"`
	DownMarketWeightedAvg *float64    `yaml:"down_market_weighted_avg,omitempty" json:"down_market_weighted_avg,omitempty"`
	DownMarketMonths      int         `yaml:"down_market_months" json:"down_market_months"`
	BenchmarkSource       string      `yaml:"benchmark_source,omitempty" json:"benchmark_source,omitempty"`
	EffectiveBets         *float64    `yaml:"effective_bets,omitempty" json:"effective_bets,omitempty"`
	EffectiveBetsBasis    string      `yaml:"effective_bets_basis" json:"effective_bets_basis"`
	// CoveredWeightPct is the weight of the lines with enough history to enter the figures.
	CoveredWeightPct float64    `yaml:"covered_weight_pct" json:"covered_weight_pct"`
	Lines            []CorrLine `yaml:"lines" json:"lines"`
	// PairsOver are the pairs above max_pair_correlation; TopPairs the highest when it is unset.
	MaxPairCorrelation  *float64   `yaml:"max_pair_correlation,omitempty" json:"max_pair_correlation,omitempty"`
	PairsOver           []CorrPair `yaml:"pairs_over,omitempty" json:"pairs_over,omitempty"`
	TopPairs            []CorrPair `yaml:"top_pairs,omitempty" json:"top_pairs,omitempty"`
	InsufficientHistory []string   `yaml:"insufficient_history,omitempty" json:"insufficient_history,omitempty"`
	// Gaps are the figures that could not be computed, each with why.
	Gaps  []string `yaml:"gaps,omitempty" json:"gaps,omitempty"`
	Notes []string `yaml:"notes,omitempty" json:"notes,omitempty"`
	// knownPairs are every judged pair, highest ρ first (AddCorrelation's input).
	knownPairs []CorrPair
}

// CorrWindow is the span of return months read.
type CorrWindow struct {
	From   string `yaml:"from" json:"from"`
	To     string `yaml:"to" json:"to"`
	Months int    `yaml:"months" json:"months"`
}

// CorrLine is one line's history and its most correlated other line.
type CorrLine struct {
	Ticker      string    `yaml:"ticker" json:"ticker"`
	Source      string    `yaml:"source,omitempty" json:"source,omitempty"`
	Months      int       `yaml:"months" json:"months"`
	MaxCorrWith *CorrPeer `yaml:"max_corr_with,omitempty" json:"max_corr_with,omitempty"`
	Gap         string    `yaml:"gap,omitempty" json:"gap,omitempty"`
}

// CorrPeer is the other line of a pair.
type CorrPeer struct {
	Ticker string  `yaml:"ticker" json:"ticker"`
	Rho    float64 `yaml:"rho" json:"rho"`
}

// CorrPair is one pair's ρ over its common months.
type CorrPair struct {
	A      string  `yaml:"a" json:"a"`
	B      string  `yaml:"b" json:"b"`
	Rho    float64 `yaml:"rho" json:"rho"`
	Months int     `yaml:"months" json:"months"`
}

// AddCorrelation measures the allocation's correlation from in and adds the max_pair_correlation
// rule. It reads the normalised weights from r.Lines, so it runs after CheckPortfolio.
func (r *Report) AddCorrelation(in CorrInput) {
	c := Correlate(in, r.lineWeights())
	r.Correlation = c
	limit := pack.Active().Strategy.MaxPairCorrelation
	c.MaxPairCorrelation = limit
	pairs := c.knownPairs
	switch {
	case limit == nil:
		c.TopPairs = pairs[:min(corrTopPairs, len(pairs))]
		r.add("max_pair_correlation", Skipped, "the pair correlation limit is "+pack.UnsetNote+"; the highest pairs are listed under correlation.top_pairs, judged by nothing")
	case len(pairs) == 0:
		r.add("max_pair_correlation", NeedsLook, fmt.Sprintf("no pair has %d common months of price history (limit ρ %g)", CorrMinMonths, *limit))
	default:
		var over []string
		for _, p := range pairs {
			if p.Rho > *limit {
				c.PairsOver = append(c.PairsOver, p)
				over = append(over, fmt.Sprintf("%s/%s %.2f", p.A, p.B, p.Rho))
			}
		}
		detail := fmt.Sprintf("monthly-return correlation per pair <= %g over %d pairs ", *limit, len(pairs)) + listOr(over)
		st := statusOf(over)
		var short []string
		for _, l := range c.Lines {
			if l.Gap != "" {
				short = append(short, l.Ticker)
			}
		}
		if st == Pass && len(c.InsufficientHistory)+len(short) > 0 {
			st = NeedsLook
			detail += fmt.Sprintf("; %d pairs have too little common history to judge (correlation.insufficient_history)", len(c.InsufficientHistory))
			if len(short) > 0 {
				detail += "; no usable price history for " + strings.Join(short, ", ")
			}
		}
		r.add("max_pair_correlation", st, strings.TrimSpace(detail))
	}
	c.knownPairs = nil
}

// lineWeights are the lines' normalised weights in percent.
func (r *Report) lineWeights() []float64 {
	w := make([]float64, len(r.Lines))
	for i, l := range r.Lines {
		w[i] = l.WeightPct
	}
	return w
}

// Correlate computes the block from the series and the lines' weights (same order).
func Correlate(in CorrInput, weights []float64) *Correlation {
	c := &Correlation{EffectiveBetsBasis: EffectiveBetsBasis, BenchmarkSource: in.BenchmarkSource,
		Notes: []string{"each line's returns are in its own price currency: data/ holds no FX history, so currency risk stays with the stress test's currency shock"}}
	n := len(in.Lines)
	rets := make([]map[int]float64, n)
	end := -1
	for i, s := range in.Lines {
		rets[i] = monthlyReturns(s.Closes)
		for m := range rets[i] {
			end = max(end, m)
		}
	}
	if end < 0 {
		for _, s := range in.Lines {
			c.Lines = append(c.Lines, CorrLine{Ticker: s.Ticker, Source: s.Source, Gap: "no monthly closes"})
		}
		c.Gaps = append(c.Gaps, "no line has monthly closes (financial_data.yaml price.monthly_closes or broker.yaml price_history): DATA UNAVAILABLE")
		return c
	}
	start := end - CorrWindowMonths + 1
	first := end
	for i := range rets {
		for m := range rets[i] {
			if m < start {
				delete(rets[i], m)
			} else {
				first = min(first, m)
			}
		}
	}
	c.Window = &CorrWindow{From: monthStr(first), To: monthStr(end), Months: end - first + 1}

	bench := monthlyReturns(in.Benchmark)
	down := map[int]bool{}
	for m, v := range bench {
		if m >= start && m <= end && v < 0 {
			down[m] = true
		}
	}
	c.DownMarketMonths = len(down)

	// Lines with enough history enter the figures.
	ok := make([]bool, n)
	for i, s := range in.Lines {
		l := CorrLine{Ticker: s.Ticker, Source: s.Source, Months: len(rets[i])}
		switch {
		case len(s.Closes) == 0:
			l.Gap = "no monthly closes"
		case len(rets[i]) < CorrMinMonths:
			l.Gap = fmt.Sprintf("insufficient_history: %d return months in the window (< %d)", len(rets[i]), CorrMinMonths)
		default:
			ok[i] = true
		}
		c.Lines = append(c.Lines, l)
	}

	rho := make([][]*float64, n)
	for i := range rho {
		rho[i] = make([]*float64, n)
	}
	var sw, swr, dsw, dswr, covered float64
	allKnown, coveredN, downPairs := true, 0, 0
	for i := range n {
		if !ok[i] {
			continue
		}
		coveredN++
		covered += weights[i]
		for j := i + 1; j < n; j++ {
			if !ok[j] {
				continue
			}
			x, y := common(rets[i], rets[j], nil)
			v, good := pearson(x, y)
			if len(x) < CorrMinMonths || !good {
				allKnown = false
				why := fmt.Sprintf("%d common months", len(x))
				if len(x) >= CorrMinMonths {
					why = "a series with no variation"
				}
				c.InsufficientHistory = append(c.InsufficientHistory, fmt.Sprintf("%s/%s: %s", in.Lines[i].Ticker, in.Lines[j].Ticker, why))
				continue
			}
			rho[i][j], rho[j][i] = &v, &v
			c.knownPairs = append(c.knownPairs, CorrPair{A: in.Lines[i].Ticker, B: in.Lines[j].Ticker, Rho: round(v, 3), Months: len(x)})
			ww := weights[i] * weights[j]
			sw, swr = sw+ww, swr+ww*v
			if dx, dy := common(rets[i], rets[j], down); len(dx) >= CorrMinDownMonths {
				if dv, good := pearson(dx, dy); good {
					dsw, dswr = dsw+ww, dswr+ww*dv
					downPairs++
				}
			}
		}
	}
	for i := range n {
		var best *CorrPeer
		for j := range n {
			if rho[i][j] != nil && (best == nil || *rho[i][j] > best.Rho) {
				best = &CorrPeer{Ticker: in.Lines[j].Ticker, Rho: round(*rho[i][j], 3)}
			}
		}
		c.Lines[i].MaxCorrWith = best
	}
	slices.SortStableFunc(c.knownPairs, func(a, b CorrPair) int {
		switch {
		case a.Rho > b.Rho:
			return -1
		case a.Rho < b.Rho:
			return 1
		}
		return 0
	})
	c.CoveredWeightPct = round(covered, 2)
	if sw > 0 {
		c.WeightedAvg = round2(swr / sw)
	} else {
		c.Gaps = append(c.Gaps, fmt.Sprintf("weighted_avg: no pair has %d common months: DATA UNAVAILABLE", CorrMinMonths))
	}
	switch {
	case len(in.Benchmark) == 0:
		c.Gaps = append(c.Gaps, "down_market_weighted_avg: no benchmark.yaml monthly_closes: DATA UNAVAILABLE")
	case dsw > 0:
		c.DownMarketWeightedAvg = round2(dswr / dsw)
		if downPairs < len(c.knownPairs) {
			c.Notes = append(c.Notes, fmt.Sprintf("down_market_weighted_avg covers %d of %d pairs (a pair needs %d common months of a falling benchmark)", downPairs, len(c.knownPairs), CorrMinDownMonths))
		}
	default:
		c.Gaps = append(c.Gaps, fmt.Sprintf("down_market_weighted_avg: no pair has %d common months of a falling benchmark: DATA UNAVAILABLE", CorrMinDownMonths))
	}
	switch {
	case coveredN == 0:
		c.Gaps = append(c.Gaps, "effective_bets: no line has enough history: DATA UNAVAILABLE")
	case !allKnown:
		c.Gaps = append(c.Gaps, "effective_bets: some pairs of the lines with history have no correlation (insufficient_history): DATA UNAVAILABLE")
	default:
		var num, den float64
		for i := range n {
			if !ok[i] {
				continue
			}
			num += weights[i]
			for j := range n {
				if !ok[j] {
					continue
				}
				v := 1.0
				if i != j {
					v = *rho[i][j]
				}
				den += weights[i] * weights[j] * v
			}
		}
		if den > 0 {
			c.EffectiveBets = round2(num * num / den)
		}
	}
	if coveredN < n {
		var miss []string
		for i, l := range c.Lines {
			if !ok[i] {
				miss = append(miss, l.Ticker)
			}
		}
		c.Gaps = append(c.Gaps, "too little price history, left out of every figure: "+strings.Join(miss, ", "))
	}
	return c
}

// monthlyReturns are the simple returns of consecutive calendar months, keyed by month index.
func monthlyReturns(cs []MonthClose) map[int]float64 {
	idx := map[int]float64{}
	for _, c := range cs {
		if m, ok := monthIndex(c.Month); ok && c.Close > 0 {
			idx[m] = c.Close
		}
	}
	out := map[int]float64{}
	for m, v := range idx {
		if prev, ok := idx[m-1]; ok {
			out[m] = v/prev - 1
		}
	}
	return out
}

// common is the two series over their shared months (only the months in only, when given), in
// month order.
func common(a, b map[int]float64, only map[int]bool) ([]float64, []float64) {
	var ms []int
	for m := range a {
		if _, ok := b[m]; ok && (only == nil || only[m]) {
			ms = append(ms, m)
		}
	}
	slices.Sort(ms)
	x, y := make([]float64, len(ms)), make([]float64, len(ms))
	for k, m := range ms {
		x[k], y[k] = a[m], b[m]
	}
	return x, y
}

// pearson is the correlation of x and y; false when either has no variation.
func pearson(x, y []float64) (float64, bool) {
	n := float64(len(x))
	if n < 2 {
		return 0, false
	}
	var mx, my float64
	for k := range x {
		mx, my = mx+x[k], my+y[k]
	}
	mx, my = mx/n, my/n
	var sxy, sxx, syy float64
	for k := range x {
		dx, dy := x[k]-mx, y[k]-my
		sxy, sxx, syy = sxy+dx*dy, sxx+dx*dx, syy+dy*dy
	}
	if sxx <= 0 || syy <= 0 {
		return 0, false
	}
	return max(-1, min(1, sxy/math.Sqrt(sxx*syy))), true
}

// monthIndex reads "YYYY-MM" (or a longer date) as a month count.
func monthIndex(s string) (int, bool) {
	if len(s) < 7 || s[4] != '-' {
		return 0, false
	}
	y, err1 := strconv.Atoi(s[:4])
	m, err2 := strconv.Atoi(s[5:7])
	if err1 != nil || err2 != nil || m < 1 || m > 12 {
		return 0, false
	}
	return y*12 + m - 1, true
}

func monthStr(i int) string { return fmt.Sprintf("%04d-%02d", i/12, i%12+1) }
