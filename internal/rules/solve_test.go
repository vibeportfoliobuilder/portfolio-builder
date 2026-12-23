package rules

// solve_test.go - pb portfolio solve on a made-up version of the builder bench's mock problem (its
// optimum computed independently with another LP solver and written here), an infeasible mix that
// names its limits, the tie-break, and the same answer every time.

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
)

func withStrategy(t *testing.T, st pack.Strategy) {
	t.Helper()
	s := packtest.Set()
	s.Strategy = st
	pack.Use(s)
	t.Cleanup(packtest.Activate)
}

// mockStrategy is the bench's limit set, made up: weight cap 10, ETFs 20-60%, income per stock 15%,
// per fund 30%, the lines taxed at least 30% at source at most 30% of the income, price growth 5.
func mockStrategy() pack.Strategy {
	return pack.Strategy{WeightCapPct: p(10), ETFMinPct: p(20), ETFMaxPct: p(60), IncomeCapPct: p(15), ETFIncomeCapPct: p(30),
		PriceGrowthPct: p(5), IncomeGroups: map[string]pack.IncomeGroup{"high_tax": {MinWithholdingPct: p(30), MaxPct: p(30)}}}
}

func mockLines() []Line {
	l := func(t, kind string, y, wh, pg float64) Line {
		return Line{Ticker: t, Kind: kind, YieldPct: p(y), WithholdingPct: p(wh), PriceGrowthPct: p(pg), DividendCurrency: "XTS", TradingCurrency: "XTS"}
	}
	return []Line{
		l("TSTA", KindStock, 6, 30, 3), l("TSTB", KindStock, 5, 15, 4), l("TSTC", KindStock, 4, 0, 6), l("TSTD", KindStock, 3, 30, 8),
		l("TSTE", KindStock, 2, 15, 9), l("TSTF", KindStock, 7, 30, 1), l("TSTG", KindStock, 4.5, 15, 5),
		l("TETA", KindETFDist, 8, 0, 2), l("TETB", KindETFDist, 3, 0, 7), l("TETC", KindETFDist, 1.5, 0, 8), l("TETD", KindETFAcc, 0, 0, 9),
	}
}

func solveMock(t *testing.T, margin float64) (SolveResult, Allocation) {
	t.Helper()
	a := Allocation{Currency: "XTS", Lines: mockLines()}
	return Solve(a, make([]Bounds, len(a.Lines)), SolveOptions{Goal: GoalNetYield, MinPct: p(2), MarginPct: margin}), a
}

func TestSolveFindsTheMockOptimum(t *testing.T) {
	withStrategy(t, mockStrategy())
	r, a := solveMock(t, 0)
	if r.Status != "optimal" {
		t.Fatalf("%+v", r)
	}
	// The optimum, from an independent LP solve of the same limits: net yield 4.18935%, unique.
	want := map[string]float64{"TSTA": 3.3624, "TSTB": 10, "TSTC": 10, "TSTD": 2, "TSTE": 2, "TSTF": 10, "TSTG": 10,
		"TETA": 15.7101, "TETB": 32.9275, "TETC": 2, "TETD": 2}
	for _, l := range r.Lines {
		if math.Abs(l.WeightPct-want[l.Ticker]) > 0.006 {
			t.Errorf("%s %.4f, want %.4f", l.Ticker, l.WeightPct, want[l.Ticker])
		}
	}
	if r.NetYieldPct == nil || math.Abs(*r.NetYieldPct-4.189352517985612) > 2e-4 {
		t.Errorf("net yield %v, want 4.18935", r.NetYieldPct)
	}
	var binding []string
	for _, l := range r.Limits {
		if l.Binding {
			binding = append(binding, l.Key)
		}
	}
	for _, k := range []string{"min_pct", "weight_cap_pct", "etf_income_cap_pct", "price_growth_pct"} {
		if !slices.Contains(binding, k) {
			t.Errorf("%s not binding: %v", k, binding)
		}
	}
	// The weights pass every rule the check tests that the solve holds.
	a.Lines = withWeights(a.Lines, r)
	c := CheckPortfolio(a, homeFX)
	for _, name := range []string{"etf_share", "weight_cap", "income_cap", "income_group_high_tax_max", "price_growth"} {
		if st := ruleOf(t, c, name).Status; st != Pass {
			t.Errorf("check %s: %s %s", name, st, ruleOf(t, c, name).Detail)
		}
	}
}

func withWeights(lines []Line, r SolveResult) []Line {
	out := slices.Clone(lines)
	for i := range out {
		out[i].WeightPct = r.Lines[i].WeightPct
	}
	return out
}

func TestTheDefaultMarginKeepsRoundedWeightsInside(t *testing.T) {
	withStrategy(t, mockStrategy())
	r, a := solveMock(t, DefaultMarginPct)
	var sum float64
	for _, l := range r.Lines {
		sum += l.WeightPct
		if l.WeightPct != math.Round(l.WeightPct*100)/100 {
			t.Errorf("%s %v: not two decimals", l.Ticker, l.WeightPct)
		}
	}
	if math.Abs(sum-100) > 1e-9 {
		t.Errorf("weights add to %v", sum)
	}
	if *r.NetYieldPct > 4.18936 || *r.NetYieldPct < 4.18 {
		t.Errorf("net yield %v", *r.NetYieldPct)
	}
	a.Lines = withWeights(a.Lines, r)
	c := CheckPortfolio(a, homeFX)
	for _, x := range c.Rules {
		if x.Status == Fail {
			t.Errorf("check fails %s: %s", x.Name, x.Detail)
		}
	}
}

func TestSolveIsDeterministic(t *testing.T) {
	withStrategy(t, mockStrategy())
	js := func() string {
		r, _ := solveMock(t, DefaultMarginPct)
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	first := js()
	for range 20 {
		if r := js(); r != first {
			t.Fatalf("a second solve differs:\n%s\n%s", r, first)
		}
	}
}

func TestEqualLinesSplitEvenly(t *testing.T) {
	// Two identical stocks that both want 10% when only 15% is left for stocks: the stated tie-break
	// (the smallest largest deviation) gives 7.5 each, never 10 and 5.
	withStrategy(t, pack.Strategy{ETFMinPct: p(85), ETFMaxPct: p(90)})
	a := Allocation{Lines: []Line{
		{Ticker: "TSTA", Kind: KindStock, YieldPct: p(5), WithholdingPct: p(0)},
		{Ticker: "TSTB", Kind: KindStock, YieldPct: p(5), WithholdingPct: p(0)},
		{Ticker: "TETA", Kind: KindETFDist, YieldPct: p(3), WithholdingPct: p(0)},
	}}
	r := Solve(a, []Bounds{{TargetPct: p(10)}, {TargetPct: p(10)}, {TargetPct: p(85)}}, SolveOptions{})
	if r.Lines[0].WeightPct != 7.5 || r.Lines[1].WeightPct != 7.5 || r.Lines[2].WeightPct != 85 || *r.DeviationPct != 5 {
		t.Errorf("%+v dev %v", r.Lines, *r.DeviationPct)
	}
}

func TestAnInfeasibleMixNamesItsLimits(t *testing.T) {
	withStrategy(t, pack.Strategy{WeightCapPct: p(40), ETFMinPct: p(20), ETFMaxPct: p(60)})
	a := Allocation{Lines: []Line{
		{Ticker: "TSTA", Kind: KindStock, YieldPct: p(4)}, {Ticker: "TSTB", Kind: KindStock, YieldPct: p(4)}, {Ticker: "TSTC", Kind: KindStock, YieldPct: p(4)},
		{Ticker: "TETA", Kind: KindETFDist, YieldPct: p(3)}, {Ticker: "TETB", Kind: KindETFDist, YieldPct: p(3)},
	}}
	b := []Bounds{{}, {}, {}, {MinPct: p(35)}, {MinPct: p(35)}}
	r := Solve(a, b, SolveOptions{MarginPct: DefaultMarginPct})
	if r.Status != "infeasible" {
		t.Fatalf("%+v", r)
	}
	got := map[string]float64{}
	for _, c := range r.Conflicts {
		if c.Needs == nil {
			t.Errorf("%s: no needed value (%s)", c.Key, c.Note)
			continue
		}
		got[c.Key] = *c.Needs
	}
	want := map[string]float64{"etf_max_pct": 70, "lines.TETA.min_pct": 25, "lines.TETB.min_pct": 25}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("conflicts %v, want %v", got, want)
	}
}

func TestAnInfeasiblePriceGrowthSaysWhatItCanReach(t *testing.T) {
	st := mockStrategy()
	st.PriceGrowthPct = p(8)
	withStrategy(t, st)
	r, _ := solveMock(t, DefaultMarginPct)
	if r.Status != "infeasible" {
		t.Fatalf("%+v", r)
	}
	// The highest weighted price growth the other limits allow, from the independent solve: 7.786.
	i := slices.IndexFunc(r.Conflicts, func(c Conflict) bool { return c.Key == "price_growth_pct" })
	if i < 0 || r.Conflicts[i].Needs == nil || *r.Conflicts[i].Needs != 7.78 {
		t.Fatalf("conflicts %+v", r.Conflicts)
	}
	// The set is minimal: every member is needed for the conflict, and each needed value is enough.
	for _, c := range r.Conflicts {
		if c.Needs == nil {
			continue
		}
		s2 := st
		bounds := make([]Bounds, len(mockLines()))
		o := SolveOptions{Goal: GoalNetYield, MinPct: p(2)}
		switch c.Key {
		case "price_growth_pct":
			s2.PriceGrowthPct = c.Needs
		case "weight_cap_pct":
			s2.WeightCapPct = c.Needs
		case "etf_max_pct":
			s2.ETFMaxPct = c.Needs
		case "etf_min_pct":
			s2.ETFMinPct = c.Needs
		case "min_pct":
			o.MinPct = c.Needs
		default:
			continue
		}
		withStrategy(t, s2)
		if r2 := Solve(Allocation{Lines: mockLines()}, bounds, o); r2.Status != "optimal" {
			t.Errorf("%s at %v still infeasible", c.Key, *c.Needs)
		}
	}
}
