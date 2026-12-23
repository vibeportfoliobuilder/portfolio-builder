package pbcli

// screen_yoc.go - each screen row's net yield on cost after 5 and 10 years on one payment made today
// (no reinvestment), written by pb screen enrich so the Screen page computes nothing: the same rule as
// derived.yaml yoc_path and pb portfolio check (rules.ProjectedDividendGrowth via nameYoCPath).

import (
	"strings"
)

// ScreenYoC is a screen row's yoc block. A row without a net yield or any dividend growth figure has
// no figures and says why in NA.
type ScreenYoC struct {
	Year5Pct    *float64 `yaml:"yoc_5y_pct,omitempty" json:"yoc_5y_pct,omitempty"`
	Year10Pct   *float64 `yaml:"yoc_10y_pct,omitempty" json:"yoc_10y_pct,omitempty"`
	NetYieldPct *float64 `yaml:"net_yield_pct,omitempty" json:"net_yield_pct,omitempty"`
	GrowthPct   *float64 `yaml:"growth_pct,omitempty" json:"growth_pct,omitempty"`
	GrowthBasis string   `yaml:"growth_basis,omitempty" json:"growth_basis,omitempty"`
	Source      string   `yaml:"source" json:"source"`
	NA          string   `yaml:"n_a,omitempty" json:"n_a,omitempty"`
}

// The reason a fund row has no yield on cost: no dividend growth source yet, as in pb portfolio check.
const fundYoCNA = "fund: no dividend growth source yet (pb portfolio check projects funds without one too)"

// fillScreenYoC writes the yoc block of every row.
func fillScreenYoC(doc *ScreenDoc) {
	for i := range doc.Stocks {
		doc.Stocks[i].YoC = stockYoC(doc.Stocks[i])
	}
	for i := range doc.Funds {
		doc.Funds[i].YoC = &ScreenYoC{Source: "pb screen enrich", NA: fundYoCNA}
	}
}

// stockYoC is net_yield_pct × (1 + g)^(n−1) for n = 5 and 10, g from the row's dividend CAGRs: the
// returns block's 10y and 5y (pb ep returns --screen), else the screener's 10y, and the screener's 3y.
func stockYoC(c ScreenCandidate) *ScreenYoC {
	growth := map[string]*float64{}
	var used []string
	if c.Returns != nil {
		for _, h := range []string{"10y", "5y"} {
			if v := c.Returns.DividendGrowth[h]; v != nil {
				growth[h] = v
				used = append(used, "returns.dividend_growth_pct."+h)
			}
		}
	}
	if growth["10y"] == nil && c.Growth10yPct != nil {
		growth["10y"] = c.Growth10yPct
		used = append(used, "growth_10y_pct")
	}
	if c.Growth3yPct != nil {
		growth["3y"] = c.Growth3yPct
		used = append(used, "growth_3y_pct")
	}
	y := &ScreenYoC{NetYieldPct: c.NetYieldPct, Source: "screen.yaml net_yield_pct × (1 + g)^(n−1), g = rules.ProjectedDividendGrowth of " +
		strings.Join(used, ", ") + " (pb screen enrich)"}
	switch {
	case c.NetYieldPct == nil:
		y.Source = "pb screen enrich"
		y.NA = "no net yield (the screener states no yield, or the payer's withholding is unknown)"
		return y
	case *c.NetYieldPct <= 0:
		y.Source = "pb screen enrich"
		y.NA = "no dividend"
		return y
	case len(used) == 0:
		y.Source = "pb screen enrich"
		y.NA = "no dividend growth figure (returns.dividend_growth_pct 10y/5y, growth_10y_pct, growth_3y_pct): run pb ep returns --screen"
		return y
	}
	p := nameYoCPath(c.NetYieldPct, growth)
	if p == nil || len(p.YearsPct) < 10 {
		y.NA = "no projection"
		return y
	}
	y.Year5Pct, y.Year10Pct = ptrF(p.YearsPct[4]), ptrF(p.YearsPct[9])
	y.GrowthPct, y.GrowthBasis = ptrF(p.GrowthPct), p.GrowthBasis
	return y
}
