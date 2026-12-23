package rules

// incomegroups.go - the strategy's income_groups: a named group's share of the mix's net income
// against its min_pct and max_pct. pb portfolio solve holds the same bounds (solve.go).

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

// LineNetYieldPct is the yield a line keeps after withholding at source, as the check projects it
// (an unknown rate counts as none); ok is false when the line's yield is unknown.
func LineNetYieldPct(l Line) (float64, bool) {
	y := lineYield(l)
	if y == nil {
		return 0, false
	}
	wh, _ := lineWithholding(l)
	return *y * (1 - wh/100), true
}

// IncomeCountry is the country a line's income is taxed from: a fund's domicile, a stock's country.
func IncomeCountry(l Line) string {
	if l.IsETF() {
		return FundDomicile(l.ISIN)
	}
	return strings.ToUpper(strings.TrimSpace(l.Country))
}

// InIncomeGroup reports whether a line matches any of the group's selectors.
func InIncomeGroup(l Line, g pack.IncomeGroup) bool {
	has := func(xs []string, v string) bool {
		return v != "" && slices.ContainsFunc(xs, func(x string) bool { return strings.EqualFold(strings.TrimSpace(x), v) })
	}
	if has(g.Tickers, strings.TrimSpace(l.Ticker)) || has(g.Countries, IncomeCountry(l)) || has(g.Currencies, strings.ToUpper(l.DividendCurrency)) {
		return true
	}
	if g.MinWithholdingPct != nil {
		if wh, known := lineWithholding(l); known && wh >= *g.MinWithholdingPct {
			return true
		}
	}
	return false
}

// IncomeGroupNames are the strategy's groups in a fixed order.
func IncomeGroupNames() []string {
	return slices.Sorted(maps.Keys(pack.Active().Strategy.IncomeGroups))
}

// incomeGroups adds one rule per bound of each income group: income_group_<name>_min / _max.
func (r *Report) incomeGroups(a Allocation) {
	groups := pack.Active().Strategy.IncomeGroups
	if len(groups) == 0 {
		r.add("income_groups", Skipped, "the income groups are "+pack.UnsetNote)
		return
	}
	var total, net float64
	for _, l := range a.Lines {
		total += l.WeightPct
	}
	inc := make([]float64, len(a.Lines))
	for i, l := range a.Lines {
		if n, ok := LineNetYieldPct(l); ok && total > 0 {
			inc[i] = l.WeightPct / total * 100 * n / 100
			net += inc[i]
		}
	}
	for _, name := range IncomeGroupNames() {
		g := groups[name]
		key := "income_group_" + strings.ToLower(name)
		if g.MinPct == nil && g.MaxPct == nil {
			r.add(key, Skipped, "income_groups."+name+" sets no min_pct or max_pct")
			continue
		}
		var sum float64
		var members []string
		for i, l := range a.Lines {
			if InIncomeGroup(l, g) {
				members = append(members, l.Ticker)
				sum += inc[i]
			}
		}
		who := "members " + strings.Join(members, ", ")
		if len(members) == 0 {
			who = "no line matches"
		}
		for _, b := range []struct {
			suffix string
			limit  *float64
			ok     func(s, v float64) bool
			sign   string
		}{{"_min", g.MinPct, func(s, v float64) bool { return s >= v }, ">="}, {"_max", g.MaxPct, func(s, v float64) bool { return s <= v }, "<="}} {
			if b.limit == nil {
				continue
			}
			if net <= 0 {
				r.add(key+b.suffix, NeedsLook, fmt.Sprintf("%s: no net income known, so its share cannot be judged (%s %g%%; %s)", name, b.sign, *b.limit, who))
				continue
			}
			share := round(sum/net*100, 2)
			st := Pass
			if !b.ok(share, *b.limit) {
				st = Fail
			}
			r.add(key+b.suffix, st, fmt.Sprintf("%s income %.2f%% of the net income (%s %g%%; %s)", name, share, b.sign, *b.limit, who))
		}
	}
}
