package rules

// solve_limits_test.go - every limit the solver holds, alone, on two lines whose answer is worked out by
// hand: the stock pays 6 net and grows its price by 2, the fund pays 3 and grows by 8, so the default
// goal buys the stock up to the one limit in its way. The check must agree with every answer.

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

func twoLines() []Line {
	return []Line{
		{Ticker: "STK", Kind: KindStock, YieldPct: p(8), WithholdingPct: p(25), DividendGrowthPct: p(1), PriceGrowthPct: p(2), DividendCurrency: "gbp", TradingCurrency: "GBP"},
		{Ticker: "FND", Kind: KindETFDist, YieldPct: p(3), WithholdingPct: p(0), DividendGrowthPct: p(6), PriceGrowthPct: p(8), DividendCurrency: "XTS", TradingCurrency: "XTS"},
	}
}

func TestEachSolverLimitAlone(t *testing.T) {
	group := func(ticker string, lo, hi *float64) map[string]pack.IncomeGroup {
		return map[string]pack.IncomeGroup{"Some": {Tickers: []string{ticker}, MinPct: lo, MaxPct: hi}}
	}
	for _, tc := range []struct {
		name      string
		st        pack.Strategy
		stk, fnd  Bounds
		o         SolveOptions
		moonshot  bool
		inflation float64
		want      float64 // the stock's weight
		rule, key string
		value     float64
	}{
		{name: "weight cap", st: pack.Strategy{WeightCapPct: p(30)}, want: 30, rule: "weight_cap", key: "weight_cap_pct", value: 30},
		{name: "weight cap less a margin", st: pack.Strategy{WeightCapPct: p(30)}, o: SolveOptions{MarginPct: 0.5}, want: 29.5, rule: "weight_cap", key: "weight_cap_pct", value: 30},
		{name: "line maximum, never with a margin", stk: Bounds{MaxPct: p(25)}, o: SolveOptions{MarginPct: 0.5}, want: 25, rule: "line_max", key: "lines.STK.max_pct", value: 25},
		{name: "line minimum", fnd: Bounds{MinPct: p(40)}, want: 60, rule: "line_min", key: "lines.FND.min_pct", value: 40},
		{name: "the floor of every line", o: SolveOptions{MinPct: p(10)}, want: 90, rule: "line_min", key: "min_pct", value: 10},
		{name: "a line's own floor wins", fnd: Bounds{MinPct: p(5)}, o: SolveOptions{MinPct: p(10)}, want: 95, rule: "line_min", key: "lines.FND.min_pct", value: 5},
		{name: "least funds", st: pack.Strategy{ETFMinPct: p(35), ETFMaxPct: p(80)}, want: 65, rule: "etf_share", key: "etf_min_pct", value: 35},
		{name: "least funds plus a margin", st: pack.Strategy{ETFMinPct: p(35), ETFMaxPct: p(80)}, o: SolveOptions{MarginPct: 0.5}, want: 64.5, rule: "etf_share", key: "etf_min_pct", value: 35},
		{name: "most funds", st: pack.Strategy{ETFMinPct: p(35), ETFMaxPct: p(80)}, o: SolveOptions{Goal: GoalPriceGrowth}, want: 20, rule: "etf_share", key: "etf_max_pct", value: 80},
		{name: "most funds less a margin", st: pack.Strategy{ETFMinPct: p(35), ETFMaxPct: p(80)}, o: SolveOptions{Goal: GoalPriceGrowth, MarginPct: 0.5}, want: 20.5, rule: "etf_share", key: "etf_max_pct", value: 80},
		// 6s = 50% of 6s + 3f
		{name: "income per stock", st: pack.Strategy{IncomeCapPct: p(50)}, want: 33.33, rule: "income_cap", key: "income_cap_pct", value: 50},
		// 3f = 40% of 6s + 3f
		{name: "income per fund", st: pack.Strategy{ETFIncomeCapPct: p(40)}, o: SolveOptions{Goal: GoalPriceGrowth}, want: 42.86, rule: "income_cap", key: "etf_income_cap_pct", value: 40},
		// 6s = 20% of 6s + 3f; a moonshot has its own cap, not the stocks'
		{name: "income per moonshot", st: pack.Strategy{IncomeCapPct: p(1), MoonshotIncomeCapPct: p(20)}, moonshot: true, want: 11.11, rule: "moonshot_income_cap", key: "moonshot_income_cap_pct", value: 20},
		// 6s = 25% of 6s + 3f
		{name: "income per currency", st: pack.Strategy{CurrencyIncomeCapPct: map[string]float64{"Gbp": 25}}, want: 14.29, rule: "gbp_income", key: "currency_income_cap_pct.Gbp", value: 25},
		{name: "the most from a group", st: pack.Strategy{IncomeGroups: group("STK", nil, p(40))}, want: 25, rule: "income_group_some_max", key: "income_groups.Some.max_pct", value: 40},
		{name: "the least from a group", st: pack.Strategy{IncomeGroups: group("FND", p(60), nil)}, want: 25, rule: "income_group_some_min", key: "income_groups.Some.min_pct", value: 60},
		{name: "the least from a group plus a margin", st: pack.Strategy{IncomeGroups: group("FND", p(59.5), nil)}, o: SolveOptions{MarginPct: 0.5}, want: 25, rule: "income_group_some_min", key: "income_groups.Some.min_pct", value: 59.5},
		{name: "the most from a group less a margin", st: pack.Strategy{IncomeGroups: group("STK", nil, p(40.5))}, o: SolveOptions{MarginPct: 0.5}, want: 25, rule: "income_group_some_max", key: "income_groups.Some.max_pct", value: 40.5},
		// 2s + 8f = 500
		{name: "price growth", st: pack.Strategy{PriceGrowthPct: p(5)}, want: 50, rule: "price_growth", key: "price_growth_pct", value: 5},
		{name: "price growth within its tolerance", st: pack.Strategy{PriceGrowthPct: p(5), PriceGrowthTolerancePct: p(0.6)}, want: 60, rule: "price_growth", key: "price_growth_pct", value: 5},
		// 6s·1 + 3f·6 = 2.01·(6s + 3f)
		{name: "dividend growth above inflation", inflation: 2, want: 66.39, rule: "growth_after_10", key: "inflation_pct", value: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withStrategy(t, tc.st)
			a := Allocation{InflationPct: tc.inflation, Lines: twoLines()}
			if tc.inflation == 0 {
				a.InflationPct = -50 // out of the way
			}
			a.Lines[0].Moonshot = tc.moonshot
			r := Solve(a, []Bounds{tc.stk, tc.fnd}, tc.o)
			if r.Status != "optimal" || r.Lines[0].WeightPct != tc.want || math.Abs(r.Lines[0].WeightPct+r.Lines[1].WeightPct-100) > 1e-9 {
				t.Fatalf("%s %v / %v, want %v", r.Status, r.Lines[0].WeightPct, r.Lines[1].WeightPct, tc.want)
			}
			var binding []string
			for _, l := range r.Limits {
				if l.Binding {
					binding = append(binding, l.Key)
					if l.Rule != tc.rule || l.Value != tc.value {
						t.Errorf("limit %+v, want %s %v", l, tc.rule, tc.value)
					}
				}
			}
			if !slices.Equal(binding, []string{tc.key}) {
				t.Errorf("binding %v, want %s", binding, tc.key)
			}
			if ny, pg := *r.NetYieldPct, *r.PriceGrowthPct; math.Abs(ny-(6*r.Lines[0].WeightPct+3*r.Lines[1].WeightPct)/100) > 1e-4 || math.Abs(pg-(2*r.Lines[0].WeightPct+8*r.Lines[1].WeightPct)/100) > 1e-4 {
				t.Errorf("net yield %v, price growth %v", ny, pg)
			}
			if tc.o.MarginPct == 0 && math.Abs(tc.want-math.Round(tc.want)) > 0 {
				return // rounded to two decimals, an exact limit may be passed by a hair: that is what the margin is for
			}
			for i := range a.Lines {
				a.Lines[i].WeightPct = r.Lines[i].WeightPct
			}
			for _, x := range CheckPortfolio(a, homeFX).Rules {
				if x.Status == Fail && x.Name != "currency_match" {
					t.Errorf("the check fails %s: %s", x.Name, x.Detail)
				}
			}
		})
	}
}

// Two limits that cannot hold together: both are named, each with the value that would be enough.
func TestEachConflictSaysWhatItNeeds(t *testing.T) {
	for _, tc := range []struct {
		name     string
		st       pack.Strategy
		stk, fnd Bounds
		o        SolveOptions
		want     map[string]float64
	}{
		{"cap and maximum", pack.Strategy{WeightCapPct: p(30)}, Bounds{}, Bounds{MaxPct: p(50)}, SolveOptions{}, map[string]float64{"weight_cap_pct": 50, "lines.FND.max_pct": 70}},
		{"minimum and most funds", pack.Strategy{ETFMinPct: p(0), ETFMaxPct: p(40)}, Bounds{}, Bounds{MinPct: p(50)}, SolveOptions{}, map[string]float64{"lines.FND.min_pct": 40, "etf_max_pct": 50}},
		{"floor and least funds", pack.Strategy{ETFMinPct: p(80), ETFMaxPct: p(100)}, Bounds{}, Bounds{}, SolveOptions{MinPct: p(30)}, map[string]float64{"etf_min_pct": 70, "min_pct": 20}},
		// 20% stock: 1.2 of its 3.6 income is 33.3%
		{"income and minimum", pack.Strategy{IncomeCapPct: p(20)}, Bounds{MinPct: p(20)}, Bounds{}, SolveOptions{}, map[string]float64{"income_cap_pct": 33.34, "lines.STK.min_pct": 11.11}},
		// 40% stock: growth of 2·0.4 + 8·0.6 = 5.6
		{"price growth and minimum", pack.Strategy{PriceGrowthPct: p(7)}, Bounds{MinPct: p(40)}, Bounds{}, SolveOptions{}, map[string]float64{"price_growth_pct": 5.6, "lines.STK.min_pct": 16.66}},
	} {
		withStrategy(t, tc.st)
		r := Solve(Allocation{InflationPct: -50, Lines: twoLines()}, []Bounds{tc.stk, tc.fnd}, tc.o)
		if r.Status != "infeasible" || len(r.Conflicts) != len(tc.want) {
			t.Errorf("%s: %s %+v", tc.name, r.Status, r.Conflicts)
			continue
		}
		for _, c := range r.Conflicts {
			if c.Needs == nil || math.Abs(*c.Needs-tc.want[c.Key]) > 1e-9 || c.Rule == "" {
				t.Errorf("%s: %+v, want %v", tc.name, c, tc.want[c.Key])
			}
		}
		if len(r.Limits) < len(tc.want) {
			t.Errorf("%s: limits %+v", tc.name, r.Limits)
		}
	}
}

func TestWhatASolveSaysAboutItsLines(t *testing.T) {
	withStrategy(t, pack.Strategy{WeightCapPct: p(50), ETFMinPct: p(50), ETFMaxPct: p(95)})
	a := Allocation{InflationPct: -50, Lines: twoLines()}
	a.Lines[0].WithholdingPct, a.Lines[0].Country, a.Lines[0].KindBasis = nil, "KR", "kind from data/stocks"
	a.Lines[1].YieldPct = nil
	r := Solve(a, []Bounds{{TargetPct: p(10), MinPct: p(1), MaxPct: p(60)}, {}}, SolveOptions{MarginPct: 0.5})
	if n := strings.Join(r.Lines[0].Notes, "; "); n != "withholding unknown: projected gross, as the check does; kind from data/stocks" {
		t.Errorf("%q", n)
	}
	if n := strings.Join(r.Lines[1].Notes, "; "); n != "yield DATA UNAVAILABLE: solved as paying nothing" || r.Lines[1].NetYieldPct != nil {
		t.Errorf("%q", n)
	}
	if l := r.Lines[0]; *l.TargetPct != 10 || *l.MinPct != 1 || *l.MaxPct != 60 || *l.NetYieldPct != 8 || l.PriceGrowthPct != 2 || l.Kind != KindStock || l.WeightPct != 10 || *r.DeviationPct != 0 {
		t.Errorf("%+v", l)
	}
	if r.MarginPct != 0.5 || !strings.HasSuffix(r.Goal, "(Bland's rule, lines in input order)") || !strings.Contains(r.Goal, "then the highest net yield") || len(r.NotModelled) != 4 {
		t.Errorf("%+v", r)
	}
	// A target of 50 leaves no room for the margin: solved without it, and said.
	r = Solve(a, []Bounds{{MinPct: p(50)}, {}}, SolveOptions{MarginPct: 0.5})
	if r.Status != "optimal" || r.MarginPct != 0 || r.Lines[0].WeightPct != 50 || !strings.Contains(strings.Join(r.Notes, " "), "the limits hold only with no margin") {
		t.Errorf("%+v", r)
	}
	if r := Solve(Allocation{}, nil, SolveOptions{}); r.Status != "infeasible" || len(r.Notes) != 1 {
		t.Errorf("no lines: %+v", r)
	}
	// Without a target the goal alone decides, and with no goal any mix within the limits will do.
	for goal, want := range map[string]float64{GoalPriceGrowth: 5, GoalNetYield: 50} {
		if r := Solve(Allocation{InflationPct: -50, Lines: twoLines()}, []Bounds{{}, {}}, SolveOptions{Goal: goal}); r.Lines[0].WeightPct != want || r.DeviationPct != nil {
			t.Errorf("%s: %+v", goal, r.Lines)
		}
	}
}

// Rounding to two decimals keeps the sum at 100: the largest remainders go up, the earlier line on a tie.
func TestWeightsRoundToAHundred(t *testing.T) {
	for _, tc := range []struct{ in, want []float64 }{
		{[]float64{100. / 3, 100. / 3, 100. / 3}, []float64{33.34, 33.33, 33.33}},
		{[]float64{16.666, 16.669, 66.665}, []float64{16.67, 16.67, 66.66}},
		{[]float64{25, 75}, []float64{25, 75}},
		{[]float64{0.004, 49.998, 49.998}, []float64{0, 50, 50}},
		{[]float64{12.29, 87.71}, []float64{12.29, 87.71}}, // 12.29 × 100 is a hair under 1229
	} {
		if got := roundTo100(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("%v: %v, want %v", tc.in, got, tc.want)
		}
	}
}
