package rules

// solve.go - pb portfolio solve: the weights that hold every linear rule pb portfolio check tests,
// closest to the targets the builder set, as a linear programme (internal/lp). An income share is
// linear in the weights (n_i·w_i <= cap·Σ n_j·w_j), so every cap below is a row. When the limits
// cannot hold together it names a minimal set of them and the value each would need.

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/lp"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

// The goals a solve can rank equally close mixes by.
const (
	GoalNetYield    = "net_yield"
	GoalPriceGrowth = "price_growth"
	GoalNone        = "none"
)

// DefaultMarginPct keeps every checked limit this far (percentage points) inside its bound, so the
// weights rounded to two decimals still pass the check's own rounding.
const DefaultMarginPct = 0.01

// Bounds is one line's place in a solve, in percent of the portfolio: a target, a range, or both.
type Bounds struct {
	TargetPct *float64 `yaml:"target_pct,omitempty" json:"target_pct,omitempty"`
	MinPct    *float64 `yaml:"min_pct,omitempty" json:"min_pct,omitempty"`
	MaxPct    *float64 `yaml:"max_pct,omitempty" json:"max_pct,omitempty"`
}

// SolveOptions are a solve's own inputs besides the lines.
type SolveOptions struct {
	Goal      string   // GoalNetYield (default), GoalPriceGrowth or GoalNone
	MinPct    *float64 // the floor of a line with no min_pct of its own
	MarginPct float64
}

// SolveLimit is one limit the solve holds: the check rule it stands for, the strategy key (or input
// field) it comes from, its value, and whether it binds at the answer.
type SolveLimit struct {
	Rule    string  `yaml:"rule" json:"rule"`
	Key     string  `yaml:"key" json:"key"`
	Value   float64 `yaml:"value" json:"value"`
	Binding bool    `yaml:"binding" json:"binding"`
	// Checked limits get the margin; the input's own line bounds do not (no check rule reads them).
	checked bool
	upper   bool    // a cap: relaxing it means a higher value
	lo, hi  float64 // the range a needed value is searched in
	rows    func(v, margin float64) []lp.Constraint
}

// Conflict is one limit of a set that cannot hold together, and the value it would need for a mix
// to exist with every other limit as it is (nil when moving it alone is not enough).
type Conflict struct {
	Rule  string   `yaml:"rule" json:"rule"`
	Key   string   `yaml:"key" json:"key"`
	Value float64  `yaml:"value" json:"value"`
	Needs *float64 `yaml:"needs,omitempty" json:"needs,omitempty"`
	Note  string   `yaml:"note,omitempty" json:"note,omitempty"`
}

// SolvedLine is one line of the answer.
type SolvedLine struct {
	Ticker         string   `yaml:"ticker" json:"ticker"`
	Kind           string   `yaml:"kind" json:"kind"`
	TargetPct      *float64 `yaml:"target_pct,omitempty" json:"target_pct,omitempty"`
	MinPct         *float64 `yaml:"min_pct,omitempty" json:"min_pct,omitempty"`
	MaxPct         *float64 `yaml:"max_pct,omitempty" json:"max_pct,omitempty"`
	WeightPct      float64  `yaml:"weight_pct" json:"weight_pct"`
	NetYieldPct    *float64 `yaml:"net_yield_pct,omitempty" json:"net_yield_pct,omitempty"`
	PriceGrowthPct float64  `yaml:"price_growth_pct" json:"price_growth_pct"`
	// YieldSource names the file and field the yield came from (pb portfolio solve fills it).
	YieldSource string   `yaml:"yield_source,omitempty" json:"yield_source,omitempty"`
	Notes       []string `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// SolveResult is pb portfolio solve's answer.
type SolveResult struct {
	Status    string  `yaml:"status" json:"status"` // optimal or infeasible
	Goal      string  `yaml:"goal" json:"goal"`
	MarginPct float64 `yaml:"margin_pct" json:"margin_pct"`
	// DeviationPct is Σ |weight − target| over the lines with a target, in percentage points.
	DeviationPct   *float64     `yaml:"deviation_pct,omitempty" json:"deviation_pct,omitempty"`
	NetYieldPct    *float64     `yaml:"net_yield_pct,omitempty" json:"net_yield_pct,omitempty"`
	PriceGrowthPct *float64     `yaml:"price_growth_pct,omitempty" json:"price_growth_pct,omitempty"`
	Lines          []SolvedLine `yaml:"lines" json:"lines"`
	Limits         []SolveLimit `yaml:"limits" json:"limits"`
	NotModelled    []string     `yaml:"not_modelled" json:"not_modelled"`
	Conflicts      []Conflict   `yaml:"conflicts,omitempty" json:"conflicts,omitempty"`
	Notes          []string     `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// GoalText says in words what a solve optimises, in order.
func GoalText(goal string) string {
	g := "closest to the targets (least total absolute deviation, percentage points)"
	switch goal {
	case GoalNetYield:
		g += ", then the highest net yield"
	case GoalPriceGrowth:
		g += ", then the highest weighted price growth"
	}
	return g + ", then the smallest largest deviation from a target; any tie left is broken by the simplex's fixed order (Bland's rule, lines in input order)"
}

type solver struct {
	a     Allocation
	n     int
	net   []float64 // net yield per line, percent (0 when unknown or accumulating)
	pg    []float64
	lims  []*SolveLimit
	vals  []float64 // each limit's value in the current problem
	notes []string
}

// Solve finds the weights for a's lines (filled from data/, as the check fills them), bounds[i]
// being line i's target and range.
func Solve(a Allocation, bounds []Bounds, o SolveOptions) SolveResult {
	a = withDefaults(a)
	if o.Goal == "" {
		o.Goal = GoalNetYield
	}
	s := &solver{a: a, n: len(a.Lines)}
	res := SolveResult{Goal: GoalText(o.Goal), MarginPct: o.MarginPct, NotModelled: notModelled()}
	if s.n == 0 {
		res.Status = "infeasible"
		res.Notes = append(res.Notes, "no lines to solve")
		return res
	}
	for i, l := range a.Lines {
		n, ok := LineNetYieldPct(l)
		s.net = append(s.net, n)
		s.pg = append(s.pg, *l.PriceGrowthPct)
		sl := SolvedLine{Ticker: l.Ticker, Kind: l.Kind, TargetPct: bounds[i].TargetPct, MinPct: bounds[i].MinPct, MaxPct: bounds[i].MaxPct, PriceGrowthPct: *l.PriceGrowthPct}
		if ok {
			sl.NetYieldPct = round2(n)
		} else {
			sl.Notes = append(sl.Notes, "yield "+DataUnavailable+": solved as paying nothing")
		}
		if _, known := lineWithholding(l); !known && ok && n > 0 {
			sl.Notes = append(sl.Notes, "withholding unknown: projected gross, as the check does")
		}
		if l.KindBasis != "" {
			sl.Notes = append(sl.Notes, l.KindBasis)
		}
		res.Lines = append(res.Lines, sl)
	}
	s.lims = s.limits(bounds, o)
	for _, l := range s.lims {
		s.vals = append(s.vals, l.Value)
	}
	margin := o.MarginPct
	if !s.feasible(margin, -1) {
		if margin > 0 && s.feasible(0, -1) {
			res.Notes = append(res.Notes, "the limits hold only with no margin: solved at margin 0, so a weight rounded to two decimals may tip a check rule (the check after the solve says)")
			margin, res.MarginPct = 0, 0
		} else {
			res.Status = "infeasible"
			res.Conflicts = s.conflicts()
			for _, l := range s.lims {
				res.Limits = append(res.Limits, *l)
			}
			res.Notes = append(res.Notes, s.notes...)
			return res
		}
	}
	x := s.optimise(bounds, o.Goal, margin)
	w := roundTo100(x[:s.n])
	for i := range res.Lines {
		res.Lines[i].WeightPct = w[i]
	}
	for i, l := range s.lims {
		l.Binding = s.binding(i, x[:s.n], margin)
		res.Limits = append(res.Limits, *l)
	}
	var dev, ny, pg float64
	targeted := false
	for i, b := range bounds {
		if b.TargetPct != nil {
			targeted = true
			dev += math.Abs(w[i] - *b.TargetPct)
		}
		ny += w[i] * s.net[i] / 100
		pg += w[i] * s.pg[i] / 100
	}
	if targeted {
		res.DeviationPct = round2(dev)
	}
	ny, pg = round(ny, 4), round(pg, 4)
	res.NetYieldPct, res.PriceGrowthPct = &ny, &pg
	res.Status = "optimal"
	res.Notes = append(res.Notes, s.notes...)
	return res
}

// DataUnavailable is the gap marker the agents cite.
const DataUnavailable = "DATA UNAVAILABLE"

func notModelled() []string {
	out := []string{
		"fees (fee_max_pct): an order's cost is not linear in its weight; the check after the solve judges it",
		"yoc_year_10 (yoc_year10_pct): the path compounds; the check after the solve judges it",
		"currency_match: depends on which lines are in the mix, not on their weights",
		"withholding, excluded_in_funds and the switch to income: reported by the check, not limits on the weights",
	}
	if len(portfolioChecks) > 0 {
		out = append(out, "the portfolio checks a connector registers (rules.RegisterPortfolioCheck): the check after the solve judges them")
	}
	return out
}

// limits are every limit the check tests that is linear in the weights, plus the input's line bounds.
func (s *solver) limits(bounds []Bounds, o SolveOptions) []*SolveLimit {
	st := pack.Active().Strategy
	n := s.n
	var out []*SolveLimit
	one := func(i int, c float64) []float64 {
		v := make([]float64, n)
		v[i] = c
		return v
	}
	// share builds Σ_members n_i·w_i − cap/100·Σ n_j·w_j (sense against 0).
	share := func(members []int, capPct float64) []float64 {
		v := make([]float64, n)
		for j := range n {
			v[j] = -capPct / 100 * s.net[j]
		}
		for _, i := range members {
			v[i] += s.net[i]
		}
		return v
	}
	add := func(l *SolveLimit) { out = append(out, l) }

	// The input's own line bounds.
	var floorLines []int
	for i, b := range bounds {
		t := s.a.Lines[i].Ticker
		if b.MinPct != nil {
			i := i
			add(&SolveLimit{Rule: "line_min", Key: "lines." + t + ".min_pct", Value: *b.MinPct, lo: 0, hi: *b.MinPct,
				rows: func(v, _ float64) []lp.Constraint { return []lp.Constraint{{Coef: one(i, 1), Sense: lp.GE, RHS: v}} }})
		} else if o.MinPct != nil {
			floorLines = append(floorLines, i)
		}
		if b.MaxPct != nil {
			i := i
			add(&SolveLimit{Rule: "line_max", Key: "lines." + t + ".max_pct", Value: *b.MaxPct, upper: true, lo: *b.MaxPct, hi: 100,
				rows: func(v, _ float64) []lp.Constraint { return []lp.Constraint{{Coef: one(i, 1), Sense: lp.LE, RHS: v}} }})
		}
	}
	if len(floorLines) > 0 {
		add(&SolveLimit{Rule: "line_min", Key: "min_pct", Value: *o.MinPct, lo: 0, hi: *o.MinPct,
			rows: func(v, _ float64) []lp.Constraint {
				var rs []lp.Constraint
				for _, i := range floorLines {
					rs = append(rs, lp.Constraint{Coef: one(i, 1), Sense: lp.GE, RHS: v})
				}
				return rs
			}})
	}

	var stocks, etfs, incomeStocks, incomeETFs, moon []int
	for i, l := range s.a.Lines {
		if l.IsETF() {
			etfs = append(etfs, i)
		} else {
			stocks = append(stocks, i)
		}
		if s.net[i] == 0 {
			continue
		}
		switch {
		case l.Moonshot:
			moon = append(moon, i)
		case l.IsETF():
			incomeETFs = append(incomeETFs, i)
		default:
			incomeStocks = append(incomeStocks, i)
		}
	}
	if st.WeightCapPct != nil && len(stocks) > 0 {
		add(&SolveLimit{Rule: "weight_cap", Key: "weight_cap_pct", Value: *st.WeightCapPct, checked: true, upper: true, lo: *st.WeightCapPct, hi: 100,
			rows: func(v, m float64) []lp.Constraint {
				var rs []lp.Constraint
				for _, i := range stocks {
					rs = append(rs, lp.Constraint{Coef: one(i, 1), Sense: lp.LE, RHS: v - m})
				}
				return rs
			}})
	}
	if st.ETFMinPct != nil && st.ETFMaxPct != nil {
		sum := func() []float64 {
			v := make([]float64, n)
			for _, i := range etfs {
				v[i] = 1
			}
			return v
		}
		add(&SolveLimit{Rule: "etf_share", Key: "etf_min_pct", Value: *st.ETFMinPct, checked: true, lo: 0, hi: *st.ETFMinPct,
			rows: func(v, m float64) []lp.Constraint { return []lp.Constraint{{Coef: sum(), Sense: lp.GE, RHS: v + m}} }})
		add(&SolveLimit{Rule: "etf_share", Key: "etf_max_pct", Value: *st.ETFMaxPct, checked: true, upper: true, lo: *st.ETFMaxPct, hi: 100,
			rows: func(v, m float64) []lp.Constraint { return []lp.Constraint{{Coef: sum(), Sense: lp.LE, RHS: v - m}} }})
	}
	perLine := func(rule, key string, capPct *float64, lines []int) {
		if capPct == nil || len(lines) == 0 {
			return
		}
		add(&SolveLimit{Rule: rule, Key: key, Value: *capPct, checked: true, upper: true, lo: *capPct, hi: 100,
			rows: func(v, m float64) []lp.Constraint {
				var rs []lp.Constraint
				for _, i := range lines {
					rs = append(rs, lp.Constraint{Coef: share([]int{i}, v-m), Sense: lp.LE})
				}
				return rs
			}})
	}
	perLine("income_cap", "income_cap_pct", st.IncomeCapPct, incomeStocks)
	perLine("income_cap", "etf_income_cap_pct", st.ETFIncomeCapPct, incomeETFs)
	perLine("moonshot_income_cap", "moonshot_income_cap_pct", st.MoonshotIncomeCapPct, moon)
	for _, c := range slices.Sorted(maps.Keys(st.CurrencyIncomeCapPct)) {
		var members []int
		for i, l := range s.a.Lines {
			lc := strings.ToUpper(l.DividendCurrency)
			if lc == "" {
				lc = "unknown"
			}
			if lc == strings.ToUpper(c) {
				members = append(members, i)
			}
		}
		add(&SolveLimit{Rule: strings.ToLower(c) + "_income", Key: "currency_income_cap_pct." + c, Value: st.CurrencyIncomeCapPct[c], checked: true, upper: true, lo: st.CurrencyIncomeCapPct[c], hi: 100,
			rows: func(v, m float64) []lp.Constraint { return []lp.Constraint{{Coef: share(members, v-m), Sense: lp.LE}} }})
	}
	for _, name := range IncomeGroupNames() {
		g := st.IncomeGroups[name]
		var members []int
		for i, l := range s.a.Lines {
			if InIncomeGroup(l, g) {
				members = append(members, i)
			}
		}
		rule := "income_group_" + strings.ToLower(name)
		if g.MinPct != nil {
			add(&SolveLimit{Rule: rule + "_min", Key: "income_groups." + name + ".min_pct", Value: *g.MinPct, checked: true, lo: 0, hi: *g.MinPct,
				rows: func(v, m float64) []lp.Constraint { return []lp.Constraint{{Coef: share(members, v+m), Sense: lp.GE}} }})
		}
		if g.MaxPct != nil {
			add(&SolveLimit{Rule: rule + "_max", Key: "income_groups." + name + ".max_pct", Value: *g.MaxPct, checked: true, upper: true, lo: *g.MaxPct, hi: 100,
				rows: func(v, m float64) []lp.Constraint { return []lp.Constraint{{Coef: share(members, v-m), Sense: lp.LE}} }})
		}
	}
	if st.PriceGrowthPct != nil {
		tol := 0.0
		if st.PriceGrowthTolerancePct != nil {
			tol = *st.PriceGrowthTolerancePct
		}
		add(&SolveLimit{Rule: "price_growth", Key: "price_growth_pct", Value: *st.PriceGrowthPct, checked: true, lo: -100, hi: *st.PriceGrowthPct,
			rows: func(v, m float64) []lp.Constraint {
				return []lp.Constraint{{Coef: slices.Clone(s.pg), Sense: lp.GE, RHS: 100 * (v - tol + m)}}
			}})
	}
	// growth_after_10: the income-weighted dividend growth of the lines with a growth rate above the
	// mix's inflation, at the check's two decimals (hence the 0.01).
	var grow []int
	for i, l := range s.a.Lines {
		if _, ok := LineNetYieldPct(l); ok && l.DividendGrowthPct != nil && s.net[i] > 0 {
			grow = append(grow, i)
		}
	}
	if len(grow) > 0 {
		add(&SolveLimit{Rule: "growth_after_10", Key: "inflation_pct", Value: s.a.InflationPct, checked: true, lo: -100, hi: s.a.InflationPct,
			rows: func(v, m float64) []lp.Constraint {
				c := make([]float64, n)
				for _, i := range grow {
					c[i] = s.net[i] * (*s.a.Lines[i].DividendGrowthPct - v - 0.01 - m)
				}
				return []lp.Constraint{{Coef: c, Sense: lp.GE}}
			}})
	}
	return out
}

// base is Σ w = 100 and every limit's rows at its current value; skip leaves one limit out (-1: none).
func (s *solver) base(margin float64, skip int) []lp.Constraint {
	sum := make([]float64, s.n)
	for i := range sum {
		sum[i] = 1
	}
	rs := []lp.Constraint{{Coef: sum, Sense: lp.EQ, RHS: 100}}
	for k, l := range s.lims {
		if k == skip {
			continue
		}
		m := 0.0
		if l.checked {
			m = margin
		}
		rs = append(rs, l.rows(s.vals[k], m)...)
	}
	return rs
}

func (s *solver) feasible(margin float64, skip int) bool {
	return lp.Minimize(lp.Problem{Vars: s.n, Constraints: s.base(margin, skip)}).Status == lp.Optimal
}

// optimise runs the three stages: least total deviation, then the goal, then the smallest largest
// deviation. Variables: the weights, a (plus, minus) deviation pair per targeted line, the largest
// deviation.
func (s *solver) optimise(bounds []Bounds, goal string, margin float64) []float64 {
	n := s.n
	var tgt []int
	for i, b := range bounds {
		if b.TargetPct != nil {
			tgt = append(tgt, i)
		}
	}
	nv := n + 2*len(tgt) + 1
	z := nv - 1
	rs := s.base(margin, -1)
	for k, i := range tgt {
		c := make([]float64, nv)
		c[i], c[n+2*k], c[n+2*k+1] = 1, -1, 1
		rs = append(rs, lp.Constraint{Coef: c, Sense: lp.EQ, RHS: *bounds[i].TargetPct})
	}
	devSum := make([]float64, nv)
	for k := range tgt {
		devSum[n+2*k], devSum[n+2*k+1] = 1, 1
	}
	solve := func(obj []float64) lp.Result {
		return lp.Minimize(lp.Problem{Vars: nv, Objective: obj, Constraints: rs})
	}
	keep := func(coef []float64, sense lp.Sense, v float64) {
		tol := 1e-6 * math.Max(1, math.Abs(v))
		if sense == lp.LE {
			v += tol
		} else {
			v -= tol
		}
		rs = append(rs, lp.Constraint{Coef: coef, Sense: sense, RHS: v})
	}
	last := lp.Result{}
	if len(tgt) > 0 {
		last = solve(devSum)
		if last.Status == lp.Optimal {
			keep(devSum, lp.LE, last.Value)
		}
	}
	var g []float64
	switch goal {
	case GoalNetYield:
		g = s.net
	case GoalPriceGrowth:
		g = s.pg
	}
	if g != nil {
		obj, coef := make([]float64, nv), make([]float64, nv)
		for i := range n {
			obj[i], coef[i] = -g[i]/100, g[i]/100
		}
		if r := solve(obj); r.Status == lp.Optimal {
			last = r
			keep(coef, lp.GE, -r.Value)
		}
	}
	if len(tgt) > 0 {
		for k := range tgt {
			c := make([]float64, nv)
			c[z], c[n+2*k], c[n+2*k+1] = 1, -1, -1
			rs = append(rs, lp.Constraint{Coef: c, Sense: lp.GE})
		}
		obj := make([]float64, nv)
		obj[z] = 1
		if r := solve(obj); r.Status == lp.Optimal {
			last = r
		}
	}
	if last.Status != lp.Optimal || last.X == nil {
		last = solve(make([]float64, nv))
	}
	return last.X
}

// binding reports whether any of limit k's rows is tight at x.
func (s *solver) binding(k int, x []float64, margin float64) bool {
	l := s.lims[k]
	m := 0.0
	if l.checked {
		m = margin
	}
	for _, r := range l.rows(s.vals[k], m) {
		var lhs float64
		for j, c := range r.Coef {
			lhs += c * x[j]
		}
		if math.Abs(lhs-r.RHS) <= 1e-6*math.Max(1, math.Abs(r.RHS)) {
			return true
		}
	}
	return false
}

// conflicts is a minimal set of limits that cannot hold together (a deletion filter: a limit whose
// removal leaves the rest infeasible is not needed for the conflict), each with the value it would
// need, every other limit as stated.
func (s *solver) conflicts() []Conflict {
	in := make([]bool, len(s.lims))
	for k := range in {
		in[k] = true
	}
	feasibleWith := func() bool {
		saved := s.lims
		var sub []*SolveLimit
		var vals []float64
		for k, l := range saved {
			if in[k] {
				sub = append(sub, l)
				vals = append(vals, s.vals[k])
			}
		}
		allVals := s.vals
		s.lims, s.vals = sub, vals
		ok := s.feasible(0, -1)
		s.lims, s.vals = saved, allVals
		return ok
	}
	for k := range s.lims {
		in[k] = false
		if feasibleWith() {
			in[k] = true
		}
	}
	var out []Conflict
	for k, l := range s.lims {
		if !in[k] {
			continue
		}
		c := Conflict{Rule: l.Rule, Key: l.Key, Value: l.Value}
		if v, ok := s.needs(k); ok {
			c.Needs = &v
		} else {
			c.Note = "moving it alone is not enough: another limit conflicts too"
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		s.notes = append(s.notes, "no mix exists even with every limit removed: check the lines")
	}
	return out
}

// needs searches the value limit k would need (to two decimals, rounded towards feasible) with every
// other limit as stated; ok is false when even the end of its range is not enough.
func (s *solver) needs(k int) (float64, bool) {
	l := s.lims[k]
	orig := s.vals[k]
	defer func() { s.vals[k] = orig }()
	at := func(v float64) bool { s.vals[k] = v; return s.feasible(0, -1) }
	far := l.lo
	if l.upper {
		far = l.hi
	}
	if !at(far) {
		return 0, false
	}
	bad, good := orig, far
	for range 60 {
		if math.Abs(good-bad) < 1e-6 {
			break
		}
		mid := (bad + good) / 2
		if at(mid) {
			good = mid
		} else {
			bad = mid
		}
	}
	// Round to two decimals, towards the side that holds.
	if l.upper {
		if v := math.Floor(good*100) / 100; v > bad && at(v) {
			return v, true
		}
		return math.Ceil(good*100) / 100, true
	}
	if v := math.Ceil(good*100) / 100; v < bad && at(v) {
		return v, true
	}
	return math.Floor(good*100) / 100, true
}

// roundTo100 rounds weights to two decimals so they add to exactly 100 (largest remainder; ties
// to the earlier line).
func roundTo100(x []float64) []float64 {
	out := make([]float64, len(x))
	cents := make([]int, len(x))
	type rem struct {
		i int
		r float64
	}
	var rems []rem
	total := 0
	for i, v := range x {
		c := v * 100
		f := math.Floor(c + 1e-9)
		cents[i] = int(f)
		total += cents[i]
		rems = append(rems, rem{i, c - f})
	}
	slices.SortStableFunc(rems, func(a, b rem) int {
		switch {
		case a.r > b.r+1e-12:
			return -1
		case b.r > a.r+1e-12:
			return 1
		}
		return a.i - b.i
	})
	for k := 0; total < 10000 && k < len(rems); k++ {
		cents[rems[k].i]++
		total++
	}
	for i, c := range cents {
		out[i] = float64(c) / 100
	}
	return out
}
