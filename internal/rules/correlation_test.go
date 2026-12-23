package rules

// correlation_test.go - the correlation block on made-up price series.

import (
	"math"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
)

// wave is a made-up monthly return series.
func wave(n int, a, b float64) []float64 {
	out := make([]float64, n)
	for t := range out {
		out[t] = 0.04*math.Sin(float64(t)*a) + 0.02*math.Cos(float64(t)*b)
	}
	return out
}

// closesFrom turns returns into month-end closes ending 2030-12 (one more close than returns).
func closesFrom(rets []float64) []MonthClose {
	end, _ := monthIndex("2030-12")
	start := end - len(rets)
	out := []MonthClose{{Month: monthStr(start), Close: 100}}
	c := 100.0
	for k, r := range rets {
		c *= 1 + r
		out = append(out, MonthClose{Month: monthStr(start + k + 1), Close: c})
	}
	return out
}

func neg(xs []float64) []float64 {
	out := make([]float64, len(xs))
	for k, x := range xs {
		out[k] = -x
	}
	return out
}

func corrReport(weights map[string]float64, order ...string) *Report {
	r := &Report{}
	for _, t := range order {
		r.Lines = append(r.Lines, LineReport{Ticker: t, WeightPct: weights[t]})
	}
	return r
}

func withPairLimit(t *testing.T, v float64) {
	t.Helper()
	s := packtest.Set()
	s.Strategy.MaxPairCorrelation = &v
	pack.Use(s)
	t.Cleanup(packtest.Activate)
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestIdenticalSeriesGiveOneAndNegatedGiveMinusOne(t *testing.T) {
	x := wave(120, 0.9, 0.4)
	in := CorrInput{Lines: []CorrSeries{{Ticker: "TSTA", Closes: closesFrom(x)}, {Ticker: "TSTB", Closes: closesFrom(x)}, {Ticker: "TSTC", Closes: closesFrom(neg(x))}}}
	r := corrReport(map[string]float64{"TSTA": 50, "TSTB": 25, "TSTC": 25}, "TSTA", "TSTB", "TSTC")
	r.AddCorrelation(in)
	c := r.Correlation
	if c.Window == nil || c.Window.Months != 120 || c.Window.To != "2030-12" {
		t.Fatalf("window %+v", c.Window)
	}
	if m := c.Lines[0].MaxCorrWith; m == nil || m.Ticker != "TSTB" || !near(m.Rho, 1) {
		t.Errorf("TSTA max_corr_with %+v", m)
	}
	if m := c.Lines[2].MaxCorrWith; m == nil || !near(m.Rho, -1) {
		t.Errorf("TSTC max_corr_with %+v", m)
	}
	// Weights: AB 50×25 at 1, AC 50×25 at −1, BC 25×25 at −1 → −625/3125.
	if c.WeightedAvg == nil || !near(*c.WeightedAvg, -0.2) {
		t.Errorf("weighted_avg %v, want -0.2", c.WeightedAvg)
	}
	if !strings.Contains(c.EffectiveBetsBasis, "equal volatility assumed") {
		t.Errorf("basis %q", c.EffectiveBetsBasis)
	}
	if !strings.Contains(strings.Join(c.Notes, " "), "own price currency") {
		t.Errorf("notes %v", c.Notes)
	}
}

func TestEffectiveBetsOfTwinsIsOne(t *testing.T) {
	x := wave(60, 0.7, 0.2)
	in := CorrInput{Lines: []CorrSeries{{Ticker: "TSTA", Closes: closesFrom(x)}, {Ticker: "TSTB", Closes: closesFrom(x)}}}
	c := Correlate(in, []float64{50, 50})
	if c.EffectiveBets == nil || !near(*c.EffectiveBets, 1) {
		t.Errorf("effective_bets %v", c.EffectiveBets)
	}
}

func TestAShortHistoryIsFlagged(t *testing.T) {
	x := wave(120, 0.9, 0.4)
	in := CorrInput{Lines: []CorrSeries{{Ticker: "TSTA", Closes: closesFrom(x)}, {Ticker: "TSTN", Closes: closesFrom(x[120-20:])}, {Ticker: "TSTZ"}}}
	c := Correlate(in, []float64{40, 30, 30})
	if !strings.Contains(c.Lines[1].Gap, "insufficient_history") || c.Lines[1].MaxCorrWith != nil {
		t.Errorf("short line %+v", c.Lines[1])
	}
	if c.Lines[2].Gap != "no monthly closes" {
		t.Errorf("empty line %+v", c.Lines[2])
	}
	if c.WeightedAvg != nil || c.EffectiveBets == nil || c.CoveredWeightPct != 40 {
		t.Errorf("avg %v bets %v covered %v", c.WeightedAvg, c.EffectiveBets, c.CoveredWeightPct)
	}
	if !strings.Contains(strings.Join(c.Gaps, " "), "DATA UNAVAILABLE") {
		t.Errorf("gaps %v", c.Gaps)
	}
	// Two long lines whose overlap is short: the pair is insufficient, effective_bets a gap.
	all := closesFrom(x)
	in = CorrInput{Lines: []CorrSeries{{Ticker: "TSTA", Closes: all[:41]}, {Ticker: "TSTB", Closes: all[60:]}}}
	c = Correlate(in, []float64{50, 50})
	if len(c.InsufficientHistory) != 1 || c.EffectiveBets != nil {
		t.Errorf("insufficient %v bets %v", c.InsufficientHistory, c.EffectiveBets)
	}
}

func TestTheDownMarketAverageReadsOnlyMonthsTheBenchmarkFell(t *testing.T) {
	n := 120
	x, y := wave(n, 0.9, 0.4), wave(n, 2.3, 1.1)
	b := make([]float64, n)
	twin := make([]float64, n)
	for k := range n {
		b[k], twin[k] = 0.01, y[k]
		if k%3 == 0 {
			b[k], twin[k] = -0.02, x[k]
		}
	}
	in := CorrInput{Lines: []CorrSeries{{Ticker: "TSTA", Closes: closesFrom(x)}, {Ticker: "TSTB", Closes: closesFrom(twin)}}, Benchmark: closesFrom(b), BenchmarkSource: "benchmark.yaml monthly_closes"}
	c := Correlate(in, []float64{50, 50})
	if c.DownMarketMonths != 40 || c.DownMarketWeightedAvg == nil || !near(*c.DownMarketWeightedAvg, 1) {
		t.Errorf("down months %d avg %v", c.DownMarketMonths, c.DownMarketWeightedAvg)
	}
	if c.WeightedAvg == nil || *c.WeightedAvg > 0.9 {
		t.Errorf("all-month avg %v should be below the down-market one", c.WeightedAvg)
	}
	// No benchmark: the down-market figure is a gap.
	in.Benchmark = nil
	if c := Correlate(in, []float64{50, 50}); c.DownMarketWeightedAvg != nil || !strings.Contains(strings.Join(c.Gaps, " "), "benchmark.yaml") {
		t.Errorf("no benchmark: %v %v", c.DownMarketWeightedAvg, c.Gaps)
	}
}

func TestPairCorrelationRule(t *testing.T) {
	x, y := wave(120, 0.9, 0.4), wave(120, 2.3, 1.1)
	in := func() CorrInput {
		return CorrInput{Lines: []CorrSeries{{Ticker: "TSTA", Closes: closesFrom(x)}, {Ticker: "TSTB", Closes: closesFrom(x)}, {Ticker: "TSTC", Closes: closesFrom(y)}}}
	}
	w := map[string]float64{"TSTA": 40, "TSTB": 30, "TSTC": 30}

	// Unset: skipped, the highest pairs listed, nothing judged.
	r := corrReport(w, "TSTA", "TSTB", "TSTC")
	r.AddCorrelation(in())
	if c := ruleOf(t, *r, "max_pair_correlation"); c.Status != Skipped || !strings.Contains(c.Detail, pack.StrategyFile) {
		t.Errorf("unset: %+v", c)
	}
	if tp := r.Correlation.TopPairs; len(tp) != 3 || tp[0].A != "TSTA" || tp[0].B != "TSTB" || len(r.Correlation.PairsOver) != 0 {
		t.Errorf("top pairs %+v", tp)
	}

	withPairLimit(t, 0.8)
	r = corrReport(w, "TSTA", "TSTB", "TSTC")
	r.AddCorrelation(in())
	if c := ruleOf(t, *r, "max_pair_correlation"); c.Status != Fail || !strings.Contains(c.Detail, "TSTA/TSTB") {
		t.Errorf("over: %+v", c)
	}
	if po := r.Correlation.PairsOver; len(po) != 1 || r.Correlation.TopPairs != nil {
		t.Errorf("pairs over %+v", po)
	}

	withPairLimit(t, 1)
	r = corrReport(w, "TSTA", "TSTB", "TSTC")
	r.AddCorrelation(in())
	if c := ruleOf(t, *r, "max_pair_correlation"); c.Status != Pass {
		t.Errorf("under: %+v", c)
	}
	// A line with no history cannot pass: the rule needs a look.
	w["TSTZ"] = 10
	r = corrReport(w, "TSTA", "TSTB", "TSTC", "TSTZ")
	r.AddCorrelation(CorrInput{Lines: append(in().Lines, CorrSeries{Ticker: "TSTZ"})})
	if c := ruleOf(t, *r, "max_pair_correlation"); c.Status != NeedsLook || !strings.Contains(c.Detail, "TSTZ") {
		t.Errorf("gap: %+v", c)
	}
}
