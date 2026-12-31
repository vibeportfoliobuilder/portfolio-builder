package rules

// correlation_figures_test.go - every figure of the correlation block on whole-number closes. The expected
// values were worked out outside this code, from the definition of the correlation.

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

// closesOf are f's closes for months first to 130, where month 130 is 2030-12.
func closesOf(first int, f func(t int) int) []MonthClose {
	end, _ := monthIndex("2030-12")
	var out []MonthClose
	for t := first; t <= 130; t++ {
		out = append(out, MonthClose{Month: monthStr(end - 130 + t), Close: float64(f(t))})
	}
	return out
}

func fiveSeries() CorrInput {
	a := func(t int) int { return 200 + t*t*7%31 }
	return CorrInput{BenchmarkSource: "benchmark.yaml", Lines: []CorrSeries{
		{Ticker: "TSTA", Source: "a.yaml", Closes: closesOf(0, a)}, // ten months more than the window
		{Ticker: "TSTB", Closes: closesOf(0, func(t int) int { return a(t) + t*5%13 })},
		{Ticker: "TSTC", Closes: closesOf(70, func(t int) int { return 300 - t*11%47 })},
		{Ticker: "TSTD", Closes: closesOf(94, func(t int) int { return 150 + t*t*3%29 })}, // 36 returns: just enough
		{Ticker: "TSTE", Closes: closesOf(95, func(t int) int { return 100 + t*3%7 })},    // 35: one too few
	}, Benchmark: closesOf(0, func(t int) int { // falls every third month
		if t%3 == 0 {
			return 497 + t
		}
		return 500 + t
	})}
}

func TestEveryFigureOfTheCorrelation(t *testing.T) {
	r := &Report{}
	for i, w := range []float64{30, 25, 20, 15, 10} {
		r.Lines = append(r.Lines, LineReport{Ticker: fiveSeries().Lines[i].Ticker, WeightPct: w})
	}
	r.AddCorrelation(fiveSeries())
	c := r.Correlation
	if *c.Window != (CorrWindow{From: "2021-01", To: "2030-12", Months: 120}) || c.DownMarketMonths != 40 || c.BenchmarkSource != "benchmark.yaml" || c.CoveredWeightPct != 90 {
		t.Errorf("window %+v, down %d, covered %v, %s", *c.Window, c.DownMarketMonths, c.CoveredWeightPct, c.BenchmarkSource)
	}
	if *c.WeightedAvg != 0.25 || *c.DownMarketWeightedAvg != 0.17 || *c.EffectiveBets != 2.24 {
		t.Errorf("avg %v, down %v, bets %v; want 0.25, 0.17, 2.24", *c.WeightedAvg, *c.DownMarketWeightedAvg, *c.EffectiveBets)
	}
	// The five highest of the six pairs, highest first.
	if want := []CorrPair{{"TSTA", "TSTB", 0.901, 120}, {"TSTA", "TSTD", 0.145, 36}, {"TSTB", "TSTD", 0.113, 36}, {"TSTC", "TSTD", 0.08, 36}, {"TSTA", "TSTC", -0.046, 60}}; !reflect.DeepEqual(c.TopPairs, want) {
		t.Errorf("top pairs %+v", c.TopPairs)
	}
	for i, want := range []CorrLine{
		{Ticker: "TSTA", Source: "a.yaml", Months: 120, MaxCorrWith: &CorrPeer{"TSTB", 0.901}},
		{Ticker: "TSTB", Months: 120, MaxCorrWith: &CorrPeer{"TSTA", 0.901}},
		{Ticker: "TSTC", Months: 60, MaxCorrWith: &CorrPeer{"TSTD", 0.08}},
		{Ticker: "TSTD", Months: 36, MaxCorrWith: &CorrPeer{"TSTA", 0.145}},
		{Ticker: "TSTE", Months: 35, Gap: "insufficient_history: 35 return months in the window (< 36)"},
	} {
		if !reflect.DeepEqual(c.Lines[i], want) {
			t.Errorf("line %+v, want %+v", c.Lines[i], want)
		}
	}
	if want := []string{"too little price history, left out of every figure: TSTE"}; !reflect.DeepEqual(c.Gaps, want) || len(c.Notes) != 1 || len(c.InsufficientHistory) != 0 {
		t.Errorf("gaps %q, notes %q, insufficient %q", c.Gaps, c.Notes, c.InsufficientHistory)
	}
}

// The limit itself still passes; a pair or a line that cannot be judged keeps the rule from passing.
func TestThePairLimitAtItsEdge(t *testing.T) {
	all := fiveSeries().Lines
	flat := CorrSeries{Ticker: "TSTX", Closes: closesOf(0, func(int) int { return 100 })}
	short := CorrSeries{Ticker: "TSTY", Closes: closesOf(0, func(t int) int { return 100 + t%5 })[:80]}
	for _, tc := range []struct {
		lines  []CorrSeries
		limit  float64
		status string
		detail string
		over   int
	}{
		{all[:2], 0.901, Pass, "<= 0.901 over 1 pairs", 0},
		{all[:2], 0.9, Fail, "TSTA/TSTB 0.90", 1},
		{all[:4], 0.12, Fail, "over 6 pairs", 2},
		{all, 0.95, NeedsLook, "0 pairs have too little common history to judge (correlation.insufficient_history); no usable price history for TSTE", 0},
		{[]CorrSeries{all[0], all[1], flat}, 0.95, NeedsLook, "2 pairs have too little common history", 0},
		{[]CorrSeries{all[0], flat}, 0.95, NeedsLook, "no pair has 36 common months of price history (limit ρ 0.95)", 0},
		{[]CorrSeries{all[2], short}, 0.95, NeedsLook, "no pair has 36 common months", 0},
	} {
		withPairLimit(t, tc.limit)
		r := &Report{}
		for range tc.lines {
			r.Lines = append(r.Lines, LineReport{WeightPct: 100 / float64(len(tc.lines))})
		}
		r.AddCorrelation(CorrInput{Lines: tc.lines})
		c := ruleOf(t, *r, "max_pair_correlation")
		if c.Status != tc.status || !strings.Contains(c.Detail, tc.detail) || len(r.Correlation.PairsOver) != tc.over || *r.Correlation.MaxPairCorrelation != tc.limit {
			t.Errorf("limit %v: %+v, over %+v; want %s %q", tc.limit, c, r.Correlation.PairsOver, tc.status, tc.detail)
		}
	}
}

func TestWhatTheCorrelationCannotSay(t *testing.T) {
	in := fiveSeries()
	flat := CorrSeries{Ticker: "TSTX", Closes: closesOf(0, func(int) int { return 100 })}
	// D has 12 falling months in common with A. Without its first two months it has 34 returns, so C stands
	// in: cut to 36 returns with the benchmark falling in 11 of them.
	bench := in.Benchmark
	rising := append([]MonthClose(nil), bench...)
	rising[130].Close, rising[129].Close = 640, 630 // month 129 no longer falls
	for _, tc := range []struct {
		name  string
		in    CorrInput
		down  bool
		bets  bool
		gaps  string
		notes string
		short string
	}{
		{"no closes at all", CorrInput{Lines: []CorrSeries{{Ticker: "TSTA"}}}, false, false, "no line has monthly closes", "", ""},
		{"no benchmark", CorrInput{Lines: in.Lines[:2]}, false, true, "down_market_weighted_avg: no benchmark.yaml", "", ""},
		{"eleven falling months in common", CorrInput{Lines: []CorrSeries{in.Lines[0], in.Lines[3]}, Benchmark: rising}, false, true, "no pair has 12 common months of a falling benchmark", "", ""},
		{"some pairs have too few falling months", CorrInput{Lines: []CorrSeries{in.Lines[0], in.Lines[1], in.Lines[3]}, Benchmark: rising}, true, true, "", "covers 1 of 3 pairs", ""},
		{"a price that never moves", CorrInput{Lines: []CorrSeries{in.Lines[0], in.Lines[1], flat}, Benchmark: bench}, true, false, "effective_bets: some pairs", "", "TSTA/TSTX: a series with no variation"},
		{"one long line", CorrInput{Lines: in.Lines[:1], Benchmark: bench}, false, true, "weighted_avg: no pair has 36 common months", "", ""},
		{"only a short line", CorrInput{Lines: in.Lines[4:], Benchmark: bench}, false, false, "effective_bets: no line has enough history", "", ""},
	} {
		w := []float64{50, 30, 20}
		c := Correlate(tc.in, w)
		if (c.DownMarketWeightedAvg != nil) != tc.down || (c.EffectiveBets != nil) != tc.bets {
			t.Errorf("%s: down %v, bets %v", tc.name, c.DownMarketWeightedAvg, c.EffectiveBets)
		}
		for what, x := range map[string][2]string{"gaps": {strings.Join(c.Gaps, "; "), tc.gaps}, "notes": {strings.Join(c.Notes, "; "), tc.notes}, "short": {strings.Join(c.InsufficientHistory, "; "), tc.short}} {
			if !strings.Contains(x[0], x[1]) {
				t.Errorf("%s: %s %q, want %q", tc.name, what, x[0], x[1])
			}
		}
		if tc.notes == "" && len(c.Notes) > 1 {
			t.Errorf("%s: notes %q", tc.name, c.Notes)
		}
	}
}

func TestMonthlyReturnsReadOnlyNeighbouringMonths(t *testing.T) {
	got := monthlyReturns([]MonthClose{{"2030-01", 100}, {"2030-02-28", 110}, {"2030-04", 200}, {"2030-05", 0}, {"2030-06", 90}, {"2030-13", 5}, {"2030/07", 5}, {"30-07", 5}, {"2030-00", 5}, {"2029-12", 80}})
	want := map[string]float64{"2030-01": 0.25, "2030-02": 0.1}
	if len(got) != len(want) {
		t.Errorf("%v", got)
	}
	for m, v := range got {
		if math.Abs(want[monthStr(m)]-v) > 1e-9 {
			t.Errorf("%s: %v", monthStr(m), v)
		}
	}
	if s := fmt.Sprint(pearson([]float64{1, 2, 4}, []float64{3, 3, 3})); s != "0 false" {
		t.Errorf("a flat series: %s", s)
	}
}
