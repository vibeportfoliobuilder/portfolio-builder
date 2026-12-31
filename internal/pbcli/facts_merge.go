package pbcli

// facts_merge.go - pb facts from every source of a name's statements: a connector's rows, the SEC's
// XBRL rows and Eulerpool's fiscal years, in the merge order. The first source that covers the
// years asked for gives the rows; a figure it lacks comes from the next one, labelled. Amounts are
// in millions, whatever a source stores.

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/dossier"
)

// factsGateYears is the fewest fiscal years the gate figures need: a three-year revenue CAGR.
const factsGateYears = 4

// The facts disagreement tolerance on a statement line: 2% of the larger figure.
const factsRel = 0.02

// factSource is one source's fiscal years for a name, oldest first, in millions.
type factSource struct {
	kind   string
	origin dossier.Origin
	rows   []factYear
	ttm    *factYear // Eulerpool's only
}

// letters mark a figure filled from another source in the Markdown table.
var letters = map[string]string{dossier.Connector: "C", dossier.SEC: "S", dossier.Vendor: "E"}

// factFields are the figures of a row by their column key. A balance figure comes from the SEC
// last: its cash has no short-term investments, and its debt tag is often the long-term part only.
var factFields = []struct {
	name    string
	balance bool
	at      func(*factYear) **float64
}{
	{"revenue", false, func(y *factYear) **float64 { return &y.Revenue }},
	{"op_income", false, func(y *factYear) **float64 { return &y.OpIncome }},
	{"fcf", false, func(y *factYear) **float64 { return &y.FCF }},
	{"diluted_shares", false, func(y *factYear) **float64 { return &y.Shares }},
	{"dps", false, func(y *factYear) **float64 { return &y.DPS }},
	{"cash_and_st_inv", true, func(y *factYear) **float64 { return &y.Cash }},
	{"total_debt", true, func(y *factYear) **float64 { return &y.Debt }},
}

// factSources are a name's sources in the merge order, Eulerpool's rows (vendor) among them. Rows in
// a scale the connector does not state cannot stand beside another source's: they are used only when
// they are the only ones, and unscaled says so.
func (e *env) factSources(t string, vendor factSource) (srcs []factSource, notes []string, unscaled bool) {
	mi, read := e.mergeInputs(kindStock, t, e.vendorDossier(kindStock, t))
	notes = e.brokenNotes(kindStock, t, read)
	all := dossier.AllStatements(mi)
	for _, s := range all {
		switch {
		case s.Origin.Kind == dossier.Vendor:
			if len(vendor.rows) > 0 {
				srcs = append(srcs, vendor)
			}
			continue
		case len(s.Annual) == 0:
			continue
		case s.Units == "" && len(all) > 1:
			notes = append(notes, s.Origin.Source+" is not used: the connector does not state its units")
			continue
		}
		unscaled = s.Units == ""
		for _, x := range s.Ignored {
			notes = append(notes, "ignored: "+x)
		}
		srcs = append(srcs, factSource{kind: s.Origin.Kind, origin: s.Origin, rows: rowYears(s)})
	}
	return srcs, notes, unscaled
}

// rowYears is a connector's or the SEC's annual rows as facts rows.
func rowYears(s dossier.Statements) []factYear {
	var all []factYear
	for _, r := range s.Annual {
		y := factYear{FY: r.FiscalYear, PeriodEnd: r.PeriodEnd, Revenue: r.Get("revenue"), OpIncome: cmp.Or(r.Get("op_income"), r.Get("ebit")),
			FCF: rowFCF(r), Shares: r.Get("shares"), DPS: r.Get("dps"), Cash: r.Get("cash"), Debt: r.Get("total_debt"), Source: r.Path,
			ccy: strings.ToUpper(r.Currency), dpsCcy: strings.ToUpper(cmp.Or(r.DPSCurrency, r.Currency)), cashKey: "cash", sharesKey: "shares", kind: s.Origin.Kind}
		if s.Origin.Kind == dossier.SEC {
			y.Cash, y.cashOnly = nil, y.Cash
		}
		if y.DPS != nil {
			y.DPSSource = r.Path + ".dps"
		}
		fcf := y.FCF
		if ocf := r.Get("ocf"); r.Get("fcf") == nil && ocf != nil && *ocf != 0 {
			y.FCF = nil // computed: a 0 here is a result, not an empty cell
		}
		y.dropZeros()
		if y.FCF == nil && !slices.Contains(y.zeros, "fcf") {
			y.FCF = fcf
			y.margins()
		}
		all = append(all, y)
	}
	return all
}

// baseSource is the first source that covers need fiscal years, else the longest.
func baseSource(srcs []factSource, need int) int {
	best := 0
	for i, s := range srcs {
		if len(s.rows) >= need {
			return i
		}
		if len(s.rows) > len(srcs[best].rows) {
			best = i
		}
	}
	return best
}

func samePeriod(a, b factYear) bool {
	if a.PeriodEnd == "" || b.PeriodEnd == "" {
		return a.FY == b.FY
	}
	return dossier.SamePeriod(a.PeriodEnd, b.PeriodEnd)
}

// mergeFacts is one row per fiscal year: the first source's (srcs in order), each figure it lacks
// from the next source with one in the same currency, and a year it lacks as the next source's row.
// A margin stays inside the source of its numerator, so no ratio mixes two sources.
func mergeFacts(srcs []factSource, home string) []factYear {
	var gs [][]factYear // the rows of one fiscal year, one per source
	for i, s := range srcs {
		for _, r := range s.rows {
			if i > 0 && r.ccy != home {
				continue
			}
			k := slices.IndexFunc(gs, func(g []factYear) bool { return samePeriod(g[0], r) })
			switch {
			case k >= 0:
				if gs[k][0].ccy == r.ccy && gs[k][len(gs[k])-1].kind != s.kind {
					gs[k] = append(gs[k], r)
				}
			case !slices.ContainsFunc(gs, func(g []factYear) bool { return g[0].FY == r.FY }):
				gs = append(gs, []factYear{r})
			}
		}
	}
	var out []factYear
	for _, g := range gs {
		y := g[0]
		y.Filled, y.filledBy = map[string]string{}, map[string]string{}
		if y.ccy != home {
			y.Currency = y.ccy
		}
		if len(g) > 1 {
			y.OpMarginPct, y.FCFMarginPc = nil, nil
		}
		for _, f := range factFields {
			from := -1
			for i := range g {
				if *f.at(&g[i]) != nil && (from < 0 || f.balance && g[from].kind == dossier.SEC) {
					from = i
				}
			}
			if f.name == "cash_and_st_inv" && from < 0 {
				from = slices.IndexFunc(g, func(r factYear) bool { return r.cashOnly != nil })
				if from >= 0 {
					g[from].Cash = g[from].cashOnly
				}
			}
			if from < 0 {
				continue
			}
			r := g[from]
			*f.at(&y) = *f.at(&r)
			switch f.name {
			case "op_income":
				y.OpMarginPct = r.OpMarginPct
			case "fcf":
				y.FCFMarginPc = r.FCFMarginPc
			case "dps":
				y.DPSSource = r.DPSSource
			}
			if from > 0 || r.cashOnly != nil && r.cashOnly == r.Cash && f.name == "cash_and_st_inv" {
				y.Filled[f.name], y.filledBy[f.name] = r.cite(f.name), letters[g[from].kind]
			}
		}
		out = append(out, y)
	}
	slices.SortStableFunc(out, func(a, b factYear) int {
		return cmp.Or(cmp.Compare(a.FY, b.FY), strings.Compare(a.PeriodEnd, b.PeriodEnd))
	})
	return out
}

// cite is where one figure of a row is read, with its unit.
func (y factYear) cite(field string) string {
	switch field {
	case "dps":
		return y.DPSSource + " (per share, " + cmp.Or(y.dpsCcy, "currency not stated") + ")"
	case "diluted_shares":
		return y.Source + "." + cmp.Or(y.sharesKey, field) + " (millions of shares)"
	case "cash_and_st_inv":
		s := y.Source + "." + cmp.Or(y.cashKey, field) + " (millions of " + cmp.Or(y.ccy, "the statements' currency")
		if y.cashOnly != nil {
			s += "; without short-term investments"
		}
		return s + ")"
	}
	return y.Source + "." + field + " (millions of " + cmp.Or(y.ccy, "the statements' currency") + ")"
}

// mergedFacts fills a name's facts from more than one source; srcs is in the merge order.
func (e *env) mergedFacts(d factsDoc, srcs []factSource, n int) factsDoc {
	i := baseSource(srcs, max(n, factsGateYears))
	base := srcs[i]
	srcs = append([]factSource{base}, slices.Delete(slices.Clone(srcs), i, i+1)...)
	home := base.rows[len(base.rows)-1].ccy
	all := mergeFacts(srcs, home)
	d.Years, d.Currency = all[max(0, len(all)-n):], home
	d.Gates = judge(srcs, all, e.isFinancial(d.Ticker))
	d.Notes = append(d.Notes, zeroNotes(d.Years, srcs)...)
	for _, s := range srcs {
		if s.ttm != nil && s.rows[len(s.rows)-1].ccy == home {
			d.TTM = s.ttm
		}
		if !slices.ContainsFunc(s.rows, func(r factYear) bool { return r.ccy == home }) {
			d.Notes = append(d.Notes, fmt.Sprintf("%s is in %s: no figure is filled from it", s.origin.Source, s.rows[len(s.rows)-1].ccy))
		}
	}
	d.Columns = map[string]string{
		"statement lines": "the row's source (by period end) + the key (a connector's or the SEC's rows: revenue, op_income, fcf, shares, cash, total_debt), unless the row's filled names another source",
		"op_margin_pct":   "computed: op_income / revenue × 100, both of the source op_income comes from",
		"fcf_margin_pct":  "computed: fcf / revenue × 100, both of the source fcf comes from (fcf: the row's, else ocf − capex)",
		"dps":             "dps_source (per share; specials are not flagged)",
	}
	if base.kind != dossier.Vendor {
		file := strings.SplitN(base.origin.Source, " ", 2)[0]
		d.File = filepath.ToSlash(filepath.Join("stocks", d.Ticker, file))
		o := base.origin
		if need := max(n, factsGateYears); len(all) < need {
			o.NeedsLook = dossier.ShortNote(len(base.rows), o.Source)
		}
		d.MergedFrom = &o
	}
	d.Disagree = factsDisagree(srcs, d.Years)
	return d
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

// factsDisagree compares the first source's rows with every other source's, for revenue and fcf in the
// printed fiscal years both carry in the same currency: beyond 2%, both values are listed.
func factsDisagree(srcs []factSource, printed []factYear) []string {
	var out []string
	for _, o := range srcs[1:] {
		for _, r := range srcs[0].rows {
			k := slices.IndexFunc(o.rows, func(x factYear) bool { return samePeriod(x, r) })
			if k < 0 || o.rows[k].ccy != r.ccy || !slices.ContainsFunc(printed, func(y factYear) bool { return y.FY == r.FY }) {
				continue
			}
			x := o.rows[k]
			for _, f := range []struct {
				name string
				a, b *float64
			}{{"revenue", r.Revenue, x.Revenue}, {"fcf", r.FCF, x.FCF}} {
				if f.a != nil && f.b != nil && abs(*f.a-*f.b) > factsRel*max(abs(*f.a), abs(*f.b)) {
					out = append(out, fmt.Sprintf("sources_disagree: FY%d %s %s (%s) against %s (%s); not averaged", r.FY, f.name, fnum(f.a), r.Source, fnum(f.b), x.Source))
				}
			}
		}
	}
	return out
}

// filledLegend says what the letters after the table's figures mean; pb facts without --md has the
// exact path of each under filled.
func filledLegend(d factsDoc) string {
	used, secCash := map[string]bool{}, false
	for _, y := range d.Years {
		for f, l := range y.filledBy {
			used[l] = true
			secCash = secCash || f == "cash_and_st_inv" && l == letters[dossier.SEC]
		}
	}
	if len(used) == 0 {
		return ""
	}
	var parts []string
	for _, x := range [][2]string{{"C", "the connector's statements.annual, the row of that year end"}, {"S", "edgar_facts.yaml annual, the row of that year end"},
		{"E", "financial_data.yaml years[fiscal_year=FY].statements (dps: dividend_history.by_fy[fiscal_year=FY].total)"}} {
		if used[x[0]] {
			parts = append(parts, x[0]+" = "+x[1])
		}
	}
	s := "Filled: a figure with a letter comes from another source than its row, converted to the same unit (millions of " + d.Currency + "): " + strings.Join(parts, "; ") +
		". The exact field of each: `pb facts " + d.Ticker + "` under filled. A margin takes both its lines from one source.\n"
	if secCash {
		s += "The SEC's cash (S) has no short-term investments.\n"
	}
	return s
}
