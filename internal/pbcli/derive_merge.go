package pbcli

// derive_merge.go - pb derive over the merged sources: the dividend history and the trailing
// cash-flow ratios from a connector or the SEC when they come first in the order and cover the
// window, each named in derived.yaml sources:. Eulerpool-only data is left exactly as it was.

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/dossier"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// The merged fields derived.yaml sources: names.
const (
	srcDividendHistory = "dividend_history"
)

// dividendYearsNeeded is how many fully paid years the strategy's dividend rules need: a Stable
// group's streak plus the year it is counted from, five years of growth for the growth groups
// and the yield-plus-growth flag, ten for the yield-on-cost projection. 0 when none is set.
func dividendYearsNeeded(st pack.Strategy) int {
	need := 0
	for _, y := range []*int{st.StablePayerYears, st.StableGrowerYears} {
		if y != nil {
			need = max(need, *y+1)
		}
	}
	if st.GOATGrowthPct != nil || st.GrowerGrowthPct != nil || st.MinYieldPlusGrowthPct != nil {
		need = max(need, 6)
	}
	if st.YoCYear10Pct != nil || st.ProjectionGrowthCapPct != nil || st.ProjectionGrowthHaircut != nil {
		need = max(need, 11)
	}
	return need
}

// streakGap is the data gap line of a streak the source cannot close.
func streakGap(kind string, years int, why string) string {
	return fmt.Sprintf("pb derive: the %s streak of %d years %s: read it as at least %d", strings.ReplaceAll(kind, "_", "-"), years, why, years)
}

// mergeDerive applies the merge to one name's figures before the rules run. With nothing but
// financial_data.yaml it changes nothing.
func (e *env) mergeDerive(t target, d *eulerpool.Dossier, out *Derived, in *rules.Input) {
	mi, notes := e.mergeInputs(kindStock, t.Ticker, d)
	if mi.OnlyVendor() {
		for _, n := range notes {
			if strings.Contains(n, brokenMark) {
				out.DataGaps = append(out.DataGaps, "pb derive: "+n)
			}
		}
		return
	}
	out.Sources = map[string]dossier.Origin{}
	for _, n := range notes {
		out.DataGaps = append(out.DataGaps, "pb derive: "+n)
	}
	need := dividendYearsNeeded(pack.Active().Strategy)
	if l, ok := dossier.Dividends(mi, need); ok {
		out.Sources[srcDividendHistory] = l.Origin
		if l.Origin.Kind != dossier.Vendor {
			e.useLedger(l, out, in)
		}
		if l.Origin.NeedsLook != "" {
			out.DataGaps = append(out.DataGaps, fmt.Sprintf("pb derive: %s: %s (the strategy's dividend rules need %d fully paid years): a data gap, not a fail", srcDividendHistory, l.Origin.NeedsLook, need))
		}
		out.DataGaps = append(out.DataGaps, disagreeGaps(srcDividendHistory, l.Origin)...)
	}
	ratios := dossier.TrailingRatios(mi)
	for _, f := range dossier.RatioFields {
		r, ok := ratios[f]
		if !ok {
			continue
		}
		out.Sources[f] = r.Origin
		if r.Origin.Kind != dossier.Vendor {
			switch f {
			case dossier.FieldFCFPayout:
				out.FCFPayoutPct, in.FCFPayoutPct = r.Value, r.Value
			case dossier.FieldOCFPayout:
				out.OCFPayoutPct, in.OCFPayoutPct = r.Value, r.Value
			case dossier.FieldDebtToFCF:
				out.DebtToFCF, in.DebtToFCF = r.Value, r.Value
			}
		}
		if r.Origin.NeedsLook != "" {
			out.DataGaps = append(out.DataGaps, "pb derive: "+f+": "+r.Origin.NeedsLook)
		}
		out.DataGaps = append(out.DataGaps, disagreeGaps(f, r.Origin)...)
	}
}

// useLedger replaces the vendor's dividend growth and streaks with a connector's or the SEC's.
func (e *env) useLedger(l dossier.Ledger, out *Derived, in *rules.Input) {
	h := l.History
	in.Growth1y, in.Growth3y, in.Growth5y, in.Growth10y = h.CAGR1y, h.CAGR3y, h.CAGR5y, h.CAGR10y
	in.PaymentYears, in.NoCutYears, in.IncreaseYears = h.PaymentYears, h.NoCutYears, h.IncreaseStreakYears
	in.HasDividendHistory = true
	out.DividendGrowth = map[string]*float64{"1y": h.CAGR1y, "3y": h.CAGR3y, "5y": h.CAGR5y, "10y": h.CAGR10y}
	out.Streaks = map[string]int{"payment": h.PaymentYears, "no_cut": h.NoCutYears, "increase": h.IncreaseStreakYears}
	if out.DividendCurrency == "" {
		out.DividendCurrency = l.Currency
	}
	// The vendor's streak lines described the vendor's ledger, which is no longer the one used.
	out.DataGaps = slices.DeleteFunc(out.DataGaps, func(g string) bool {
		for _, k := range []string{"payment", "no-cut", "increase"} {
			if strings.HasPrefix(g, "pb derive: the "+k+" streak of ") {
				return true
			}
		}
		return false
	})
	out.StreakAtLeast, in.NoCutAtLeast, in.IncreaseAtLeast = nil, false, false
	if len(l.Floors) > 0 {
		out.StreakAtLeast = l.Floors
		in.NoCutAtLeast, in.IncreaseAtLeast = l.Floors["no_cut"] != "", l.Floors["increase"] != ""
		for _, k := range []string{"payment", "no_cut", "increase"} {
			if l.Floors[k] != "" {
				out.DataGaps = append(out.DataGaps, streakGap(k, out.Streaks[k], l.Floors[k]))
			}
		}
	}
}

// disagreeGaps are a field's sources_disagree lines: both values kept, never averaged.
func disagreeGaps(field string, o dossier.Origin) []string {
	var out []string
	for _, d := range o.SourcesDisagree {
		out = append(out, fmt.Sprintf("pb derive: sources_disagree: %s: %s, used %s; not averaged", field, d, o.Source))
	}
	return out
}

// sourcesCell is a derive --md row's Source column: each merged field and the kind it came from.
func sourcesCell(s map[string]dossier.Origin) string {
	if len(s) == 0 {
		return "–"
	}
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		o := s[k]
		p := k + ": " + o.Source
		if o.NeedsLook != "" {
			p += " (needs_look)"
		}
		if len(o.SourcesDisagree) > 0 {
			p += " (sources_disagree)"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "; ")
}
