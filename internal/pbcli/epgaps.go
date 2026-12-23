package pbcli

// epgaps.go - pb ep fetch --gaps-only: the merge runs offline first, and Eulerpool is asked only
// for the sections behind the fields the strategy's rules still lack; --only names routes by hand.

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/dossier"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// epDailyCap is the daily request cap in force, as pb ep resolves it (flag --daily-limit, else
// PB_EP_DAILY_LIMIT, else data/config.yaml eulerpool.daily_limit): 0 when none is set.
func epDailyCap(e *env) int {
	if st, err := resolveEP(&e.ep); err == nil && st.DailyLimit != nil {
		return st.DailyLimit.Value
	}
	return 0
}

// gapField is one field a rule needs that no source covers, and the section that would fill it.
type gapField struct {
	Field   string   `json:"field"`
	Rule    string   `json:"rule"`
	Have    string   `json:"have"`
	Need    string   `json:"need"`
	Section string   `json:"section"`
	Routes  []string `json:"routes"`
}

// gapPlan is one name's --gaps-only answer.
type gapPlan struct {
	Ticker   string     `json:"ticker"`
	Missing  []gapField `json:"missing,omitempty"`
	Sections []string   `json:"sections,omitempty"`
	// Full says the name has no financial_data.yaml: its identity, sector and ratios come only
	// from Eulerpool, so the fetch is full.
	Full bool   `json:"full,omitempty"`
	Note string `json:"note,omitempty"`
}

// setKeys names the strategy keys of a rule that are set, "" when none is.
func setKeys(st pack.Strategy, keys ...string) string {
	unset := pack.Strategy.Unset(st)
	var out []string
	for _, k := range keys {
		if !slices.Contains(unset, k) {
			out = append(out, k)
		}
	}
	return strings.Join(out, ", ")
}

// fieldGaps lists what one name's merged data lacks for the strategy's rules, offline. old is
// its financial_data.yaml.
func (e *env) fieldGaps(t target, old *eulerpool.Dossier, statementYears int, now time.Time) []gapField {
	st := pack.Active().Strategy
	mi, _ := e.mergeInputs(kindStock, t.Ticker, old)
	var out []gapField
	add := func(g gapField) {
		g.Routes = eulerpool.SectionRoutes(g.Section)
		out = append(out, g)
	}
	// The dividend history: the Stable streaks, the growth groups and the yield-on-cost path.
	if need := dividendYearsNeeded(st); need > 0 {
		rule := setKeys(st, "stable_payer_years", "stable_grower_years", "goat_growth_pct", "grower_growth_pct", "min_yield_plus_growth_pct", "yoc_year10_pct", "projection_growth_cap_pct", "projection_growth_haircut")
		l, ok := dossier.Dividends(mi, need)
		have := "none"
		if ok {
			have = fmt.Sprintf("%d years from %s", l.Origin.Years, l.Origin.Source)
		}
		// Asking again adds years only when Eulerpool's ledger is absent or a fiscal year has
		// been paid since it was read; a short vendor ledger stays short.
		if (!ok || l.Origin.NeedsLook != "") && (old == nil || old.Dividends == nil || dividendsStale(old, now)) {
			add(gapField{Field: "dividend_history", Rule: rule, Have: have, Need: fmt.Sprintf("%d fully paid years", need), Section: eulerpool.SectionDividends})
		}
	}
	// The trailing cash-flow ratios of the safe-dividend rules.
	if rule := setKeys(st, "max_payout_pct", "max_debt_to_fcf", "min_cover"); rule != "" {
		r := dossier.TrailingRatios(mi)
		for _, f := range []string{dossier.FieldFCFPayout, dossier.FieldDebtToFCF} {
			x, ok := r[f]
			if ok && x.Origin.NeedsLook == "" {
				continue
			}
			have := "none"
			if ok {
				have = x.Origin.NeedsLook
			}
			if old == nil || old.TTM == nil || !ok || x.Origin.Kind == dossier.Vendor || !vendorTTMFresh(old, now) {
				add(gapField{Field: f, Rule: rule, Have: have, Need: "the latest twelve months, ending within two quarters", Section: eulerpool.SectionQuarterly})
				break // one section fills both
			}
		}
	}
	// Annual statements, for the reviews that read N fiscal years (--statement-years).
	if statementYears > 0 {
		s, ok := dossier.AnnualStatements(mi, statementYears)
		have := "none"
		if ok {
			have = fmt.Sprintf("%d years from %s", s.Origin.Years, s.Origin.Source)
		}
		if (!ok || s.Origin.NeedsLook != "") && (old == nil || len(old.Years) < statementYears || fiscalYearEnded(old, now)) {
			add(gapField{Field: "statements", Rule: "--statement-years", Have: have, Need: fmt.Sprintf("%d fiscal years", statementYears), Section: eulerpool.SectionAnnual})
		}
	}
	// The price: the yield of every group, and the ten-year price CAGR of the high-yield flag.
	if rule := setKeys(st, "group_yield_pct", "low_yield_pct", "high_yield_flag_pct"); rule != "" && (old == nil || old.Price.Current == nil) {
		if _, ok := dossier.MonthlyCloses(mi, 0); !ok {
			add(gapField{Field: "price", Rule: rule, Have: "none", Need: "a current price", Section: eulerpool.SectionPrice})
		}
	}
	if rule := setKeys(st, "high_yield_min_price_cagr_pct"); rule != "" && (old == nil || old.Price.CAGR10y == nil) {
		if s, ok := dossier.MonthlyCloses(mi, 10); !ok || s.Origin.NeedsLook != "" {
			have := "none"
			if ok {
				have = s.Origin.NeedsLook
			}
			if !slices.ContainsFunc(out, func(g gapField) bool { return g.Section == eulerpool.SectionPrice }) {
				add(gapField{Field: "price_cagr_pct.10y", Rule: rule, Have: have, Need: "ten years of monthly closes", Section: eulerpool.SectionPrice})
			}
		}
	}
	return out
}

// dividendsStale reports a vendor ledger read before the last fiscal year was fully paid.
func dividendsStale(d *eulerpool.Dossier, now time.Time) bool {
	h := d.Dividends
	last := 0
	for _, y := range h.ByFY {
		if y.FullyPaid {
			last = max(last, y.FiscalYear)
		}
	}
	return last < now.Year()-1
}

// vendorTTMFresh reports Eulerpool's trailing twelve months ending within two quarters.
func vendorTTMFresh(d *eulerpool.Dossier, now time.Time) bool {
	end, ok := parseDate(d.TTM.PeriodEnd)
	return ok && now.Sub(end) <= 200*24*time.Hour
}

// planGaps is --gaps-only (or --only): each name's sections, a full fetch for a name with no file,
// and the names with nothing to ask skipped.
func (e *env) planGaps(ts []target, gapsOnly bool, only []string, statementYears int) ([]fetchPlan, []skipped, []gapPlan) {
	now := e.now().UTC()
	var plans []fetchPlan
	var skips []skipped
	var gaps []gapPlan
	for _, t := range ts {
		old := e.readDossier(t)
		g := gapPlan{Ticker: t.Ticker}
		if old == nil || old.ISIN == "" {
			if !gapsOnly {
				skips = append(skips, skipped{t.Ticker, "no financial_data.yaml yet: --only renews blocks of a file; fetch it in full first"})
				continue
			}
			g.Full, g.Note = true, "no financial_data.yaml: the identity, sector and ratios come only from Eulerpool, so the fetch is full"
			gaps = append(gaps, g)
			plans = append(plans, fetchPlan{t: t})
			continue
		}
		if gapsOnly {
			g.Missing = e.fieldGaps(t, old, statementYears, now)
			for _, s := range eulerpool.Sections {
				if slices.ContainsFunc(g.Missing, func(f gapField) bool { return f.Section == s }) {
					g.Sections = append(g.Sections, s)
				}
			}
		} else {
			g.Sections = only
		}
		if len(g.Sections) == 0 {
			skips = append(skips, skipped{t.Ticker, "nothing missing for the strategy's rules: every field is covered by a source"})
			continue
		}
		gaps = append(gaps, g)
		plans = append(plans, fetchPlan{t: t, old: old, sections: g.Sections})
	}
	return plans, skips, gaps
}

// gapsEstimate adds the days at the daily cap to an estimate of n requests, when a cap is known
// and the estimate does not already say (the client's resolved cap).
func (e *env) gapsEstimate(out map[string]any, n int) {
	if _, ok := out["days_at_daily_limit"]; ok {
		return
	}
	if c := epDailyCap(e); c > 0 {
		out["days_at_daily_limit"] = int(math.Ceil(float64(n) / float64(c)))
	}
}
