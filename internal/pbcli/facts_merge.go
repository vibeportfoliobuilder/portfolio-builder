package pbcli

// facts_merge.go - pb facts from a connector's statements or the SEC's XBRL rows when they come
// first in the merge order and cover the years asked for; Eulerpool's file is read as before.

import (
	"cmp"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/dossier"
)

// factsGateYears is the fewest fiscal years the gate figures need: a three-year revenue CAGR.
const factsGateYears = 4

// The facts disagreement tolerance on a statement line: 2% of the larger figure.
const factsRel = 0.02

// mergedFacts builds one name's facts from the first source in the statements order that covers
// max(n, 4) fiscal years, when that is not financial_data.yaml. ok is false otherwise.
func (e *env) mergedFacts(t string, n int) (factsDoc, bool) {
	mi, _ := e.mergeInputs(kindStock, t, e.vendorDossier(kindStock, t))
	if mi.OnlyVendor() {
		return factsDoc{}, false
	}
	s, ok := dossier.AnnualStatements(mi, max(n, factsGateYears))
	if !ok || s.Origin.Kind == dossier.Vendor || len(s.Annual) == 0 {
		return factsDoc{}, false
	}
	file := strings.SplitN(s.Origin.Source, " ", 2)[0]
	d := factsDoc{Ticker: t, Kind: kindStock, File: filepath.ToSlash(filepath.Join("stocks", t, file)), Currency: s.Annual[len(s.Annual)-1].Currency,
		Units: cmp.Or(s.Units, "not stated by the connector: compare ratios and margins only")}
	o := s.Origin
	d.MergedFrom = &o
	var pairs []string
	var all []factYear
	for _, r := range s.Annual {
		y := factYear{FY: r.FiscalYear, PeriodEnd: r.PeriodEnd, Revenue: r.Get("revenue"), OpIncome: cmp.Or(r.Get("op_income"), r.Get("ebit")),
			FCF: rowFCF(r), Shares: r.Get("shares"), DPS: r.Get("dps"), Cash: r.Get("cash"), Debt: r.Get("total_debt"), Source: r.Path}
		y.OpMarginPct, y.FCFMarginPc = pctOf(y.OpIncome, y.Revenue), pctOf(y.FCF, y.Revenue)
		if y.DPS != nil {
			y.DPSSource = r.Path + ".dps"
		}
		all = append(all, y)
		fy := strconv.Itoa(r.FiscalYear)
		pairs = append(pairs, "financial_data.yaml years[fiscal_year="+fy+"].statements", r.Path)
	}
	for _, r := range s.Annual {
		pairs = append(pairs, "years[fiscal_year="+strconv.Itoa(r.FiscalYear)+"].statements", r.Path)
	}
	pairs = append(pairs, ".cash_and_st_inv", ".cash", "diluted_shares", "shares")
	rep := strings.NewReplacer(pairs...)
	d.Years = all[max(0, len(all)-n):]
	d.Gates = gates(all, nil)
	for k, g := range d.Gates {
		g.Source, g.Note = rep.Replace(g.Source), rep.Replace(g.Note)
		d.Gates[k] = g
	}
	d.Columns = map[string]string{
		"statement lines": "the row's source (" + s.Origin.Source + ", by period end) + the key (revenue, op_income, fcf, shares, cash, total_debt)",
		"op_margin_pct":   "computed: op_income / revenue × 100",
		"fcf_margin_pct":  "computed: fcf / revenue × 100 (fcf: the row's, else ocf − capex)",
		"dps":             "dps_source (per share; specials are not flagged)",
	}
	d.Disagree = factsDisagree(s, dossier.AllStatements(mi))
	return d, true
}

// rowFCF is a row's fcf, else its ocf less its capex.
func rowFCF(r dossier.Row) *float64 {
	if f := r.Get("fcf"); f != nil {
		return f
	}
	if r.Get("ocf") != nil && r.Get("capex") != nil {
		v := *r.Get("ocf") - abs(*r.Get("capex"))
		return &v
	}
	return nil
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// factsDisagree compares the chosen rows with every other source's, for revenue and fcf in the
// fiscal years both carry in the same currency and scale: beyond 2%, both values are listed.
func factsDisagree(chosen dossier.Statements, all []dossier.Statements) []string {
	if chosen.Units == "" {
		return nil
	}
	var out []string
	for _, o := range all {
		if o.Origin.Kind == chosen.Origin.Kind || o.Units != chosen.Units {
			continue
		}
		byFY := map[int]dossier.Row{}
		for _, r := range o.Annual {
			byFY[r.FiscalYear] = r
		}
		for _, r := range chosen.Annual {
			other, ok := byFY[r.FiscalYear]
			if !ok || !strings.EqualFold(other.Currency, r.Currency) {
				continue
			}
			for _, k := range []string{"revenue", "fcf"} {
				a, b := r.Get(k), other.Get(k)
				if k == "fcf" {
					a, b = rowFCF(r), rowFCF(other)
				}
				if a != nil && b != nil && abs(*a-*b) > factsRel*max(abs(*a), abs(*b)) {
					out = append(out, fmt.Sprintf("sources_disagree: FY%d %s %s (%s) against %s (%s); not averaged", r.FiscalYear, k, fnum(a), r.Path, fnum(b), other.Path))
				}
			}
		}
	}
	return out
}
