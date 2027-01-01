package pbcli

// derive_chair.go - two of the committee chair's checks in code: a data-coverage grade (fixed
// data-quality definitions, not an investor's limits) and the strategy's veto flags (veto: [...]).

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// Coverage grades the data behind one name: A when all three criteria hold, B when one fails, C
// when two or more fail or there is no human_view.yaml. Reasons name each failed criterion's file.
type Coverage struct {
	Grade   string   `yaml:"grade" json:"grade"`
	Reasons []string `yaml:"reasons,omitempty" json:"reasons,omitempty"`
}

// VetoHit is one veto flag a name trips. Detail names the file and field it was read from;
// PossibleArtifact says why the hit may be a special payment or an FX move rather than a real cut.
type VetoHit struct {
	Flag             string `yaml:"flag" json:"flag"`
	Detail           string `yaml:"detail" json:"detail"`
	PossibleArtifact string `yaml:"possible_artifact,omitempty" json:"possible_artifact,omitempty"`
}

// VetoUnchecked is a veto flag pb derive could not check for lack of data: a gap, never a pass.
type VetoUnchecked struct {
	Flag string `yaml:"flag" json:"flag"`
	Why  string `yaml:"why" json:"why"`
}

// coverageMinYears and coverageFairValueMonths are the grade's fixed definitions.
const (
	coverageMinYears        = 5
	coverageFairValueMonths = 12
)

// coverageOf grades a name. hv is nil when there is no human_view.yaml.
func coverageOf(hv *HumanView, years int, gaps []string, now time.Time) *Coverage {
	var fails []string
	if hv == nil {
		fails = append(fails, "no human_view.yaml")
	} else if !hv.IsCovered() {
		fails = append(fails, "human_view.yaml: not covered by a human analyst (covered: false, or no moat or fair value)")
	} else if hv.FairValueAsOf == "" {
		fails = append(fails, "human_view.yaml: no fair_value_as_of")
	} else if t, ok := parseDay(hv.FairValueAsOf); !ok {
		fails = append(fails, "human_view.yaml: fair_value_as_of "+hv.FairValueAsOf+" is not a date")
	} else if t.Before(now.AddDate(0, -coverageFairValueMonths, 0)) {
		fails = append(fails, fmt.Sprintf("human_view.yaml: fair_value_as_of %s is more than %d months old", hv.FairValueAsOf, coverageFairValueMonths))
	}
	if years < coverageMinYears {
		fails = append(fails, fmt.Sprintf("financial_data.yaml: %d annual years in years[] (fewer than %d)", years, coverageMinYears))
	}
	var touching []string
	for _, g := range gaps {
		if gapTouchesStatementsOrDividends(g) {
			touching = append(touching, g)
		}
	}
	if len(touching) > 0 {
		first := touching[0]
		if r := []rune(first); len(r) > 90 {
			first = string(r[:90]) + "…"
		}
		fails = append(fails, fmt.Sprintf("derived.yaml data_gaps: %d touch the statements or dividends (first: %s)", len(touching), first))
	}
	c := &Coverage{Reasons: fails}
	switch {
	case hv == nil || len(fails) >= 2:
		c.Grade = "C"
	case len(fails) == 1:
		c.Grade = "B"
	default:
		c.Grade = "A"
	}
	return c
}

// gapTouchesStatementsOrDividends reports a data gap or repair note about the income statement,
// balance sheet, cash flow, TTM or the dividend ledger. The vendor-wide summary line and the
// vendor's own dividend-safety snapshot are about the vendor, not this name's figures; so is a note on
// which of its routes the ledger came from, or whose mark of a special is right.
func gapTouchesStatementsOrDividends(g string) bool {
	l := strings.ToLower(g)
	if strings.Contains(l, "(vendor-wide") || strings.Contains(l, "dividend-safety snapshot") || eulerpool.RouteNote(g) || strings.Contains(l, specialsDisagree) {
		return false
	}
	for _, w := range []string{"income statement", "balance sheet", "cash-flow statement", "cash flow", "annual statement",
		"trailing-twelve-month", "ttm", "net income", "total debt", "dividend", "ledger", "payout"} {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

// vetoInput is what the veto flags read; a nil pointer is a file that is absent.
type vetoInput struct {
	dossier eulerpool.Dossier
	edgar   *EdgarDoc
	human   *HumanView // covered human view only
	out     *Derived
	now     time.Time
}

// vetoes checks the strategy's flags. hits is never nil, so vetoes_hit: [] is written when the key
// is set and nothing trips.
func vetoes(flags []string, in vetoInput) ([]VetoHit, []VetoUnchecked) {
	hits := []VetoHit{}
	var unchecked []VetoUnchecked
	yearAgo := in.now.AddDate(-1, 0, 0)
	for _, f := range flags {
		var found []VetoHit
		why := ""
		switch f {
		case "edgar_red_flag_12m", "late_filing":
			if in.edgar == nil {
				why = "no edgar.yaml (pb edgar; US filers only)"
				break
			}
			found = edgarVetoes(f, *in.edgar, yearAgo)
		case "dividend_cut_12m":
			found, why = dividendCut(in, yearAgo)
		case "safe_dividend_fail":
			switch s := in.out.Rules.Safe; s {
			case rules.Fail:
				found = []VetoHit{{Flag: f, Detail: "derived.yaml rules.safe_dividend: fail"}}
			case rules.Pass:
			default:
				why = "derived.yaml rules.safe_dividend is " + s
			}
		case "moat_none":
			switch {
			case in.human == nil || in.human.Moat == "":
				why = "no human analyst's moat in human_view.yaml"
			case strings.EqualFold(strings.TrimSpace(in.human.Moat), "none"):
				found = []VetoHit{{Flag: f, Detail: "human_view.yaml moat: " + in.human.Moat + asOfNote(in.human.AsOf)}}
			}
		case "negative_fcf_3y":
			found, why = negativeFCF(in)
		default:
			why = "not a known veto flag (" + strings.Join(pack.VetoFlags, ", ") + ")"
		}
		for i := range found {
			found[i].Flag = f
		}
		hits = append(hits, found...)
		if why != "" {
			unchecked = append(unchecked, VetoUnchecked{Flag: f, Why: why})
		}
	}
	return hits, unchecked
}

func asOfNote(d string) string {
	if d == "" {
		return ""
	}
	return " (as_of " + d + ")"
}

// edgarVetoes reads edgar.yaml: red-flag 8-K items, or the late block and NT filings, of the last 12 months.
func edgarVetoes(flag string, ed EdgarDoc, since time.Time) []VetoHit {
	var out []VetoHit
	if flag == "late_filing" && ed.Late != nil {
		l := ed.Late
		out = append(out, VetoHit{Detail: fmt.Sprintf("edgar.yaml late: %s for the period ending %s was due %s (nt_filed: %t)", l.Form, l.PeriodEnd, l.Due, l.NTFiled)})
	}
	for _, fl := range ed.Filings {
		t, ok := parseDay(fl.Filed)
		if !ok || t.Before(since) {
			continue
		}
		for _, x := range fl.Flags {
			switch {
			case flag == "late_filing" && x == edgar.FlagLateFiling:
				out = append(out, VetoHit{Detail: fmt.Sprintf("edgar.yaml filings[]: %s filed %s (flag late_filing)", fl.Form, fl.Filed)})
			case flag == "edgar_red_flag_12m":
				if m, ok := edgar.RedFlagMeaning(x); ok {
					out = append(out, VetoHit{Detail: fmt.Sprintf("edgar.yaml filings[]: %s filed %s, item %s (%s)", fl.Form, fl.Filed, x, m)})
				}
			}
		}
	}
	return out
}

// dividendCut compares each payment of the last 12 months with the payment nearest one year
// before it (so an interim and a final are compared like with like), and calls a dividend that
// stopped a cut too. A lower payment whose year-ago match was a special, or a ledger paid in another
// currency than the one the company reports or declares in, carries possible_artifact.
func dividendCut(in vetoInput, since time.Time) ([]VetoHit, string) {
	h := in.dossier.Dividends
	if h == nil || len(h.Payments) == 0 {
		return nil, "no dividend ledger in financial_data.yaml (dividend_history.payments)"
	}
	type pay struct {
		t   time.Time
		ex  string
		dps float64
	}
	var ps []pay
	for _, p := range h.Payments {
		if t, ok := parseDay(p.ExDate); ok && p.DPS > 0 {
			ps = append(ps, pay{t, p.ExDate, p.DPS})
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].t.Before(ps[j].t) })
	if len(ps) == 0 {
		return nil, "the dividend ledger has no dated payment"
	}
	specials := map[string]bool{}
	if sp := in.out.SpecialDividends; sp != nil {
		for _, d := range sp.ExDates {
			specials[d] = true
		}
	}
	fx := ""
	ledger, reports := normCcy(h.Currency), normCcy(in.dossier.Currency)
	if ledger != "" && reports != "" && ledger != reports {
		fx = fmt.Sprintf("the ledger is in %s and the company reports in %s: an FX move can look like a cut", ledger, reports)
	} else if dc := in.out.DividendCurrencyDeclared; dc != "" && ledger != "" && normCcy(dc) != ledger {
		fx = fmt.Sprintf("the ledger is in %s and the company declares in %s: an FX move can look like a cut", ledger, dc)
	}
	const src = "financial_data.yaml dividend_history.payments"
	ahead := upcomingCut(h, "financial_data.yaml dividend_history.upcoming")
	last := ps[len(ps)-1]
	if last.t.Before(since) {
		// Paid in the year before and not since: a stopped dividend is a cut.
		if last.t.After(since.AddDate(-1, 0, 0)) {
			return append([]VetoHit{{Detail: fmt.Sprintf("%s: no payment in the 12 months to %s; the last went ex %s", src, in.now.Format("2006-01-02"), last.ex)}}, ahead...), ""
		}
		return ahead, ""
	}
	var out []VetoHit
	for _, p := range ps {
		if p.t.Before(since) {
			continue
		}
		target := p.t.AddDate(-1, 0, 0)
		best := -1
		for j, q := range ps {
			if !q.t.Before(p.t) {
				break
			}
			if d := absDays(q.t, target); d <= 45 && (best < 0 || d < absDays(ps[best].t, target)) {
				best = j
			}
		}
		if best < 0 {
			continue
		}
		q := ps[best]
		if p.dps >= q.dps*0.99 {
			continue
		}
		hit := VetoHit{Detail: fmt.Sprintf("%s: ex %s %g against %g a year earlier (ex %s), %+.1f%%", src, p.ex, p.dps, q.dps, q.ex, (p.dps/q.dps-1)*100)}
		var art []string
		if specials[q.ex] {
			art = append(art, "the year-ago payment (ex "+q.ex+") is a special in derived.yaml special_dividends")
		}
		if fx != "" {
			art = append(art, fx)
		}
		hit.PossibleArtifact = strings.Join(art, "; ")
		out = append(out, hit)
	}
	for _, hit := range ahead {
		hit.PossibleArtifact = strings.Join(slices.DeleteFunc([]string{hit.PossibleArtifact, fx}, func(s string) bool { return s == "" }), "; ")
		out = append(out, hit)
	}
	return out, ""
}

func absDays(a, b time.Time) float64 {
	d := a.Sub(b).Hours() / 24
	if d < 0 {
		return -d
	}
	return d
}

// negativeFCF reads the last three fiscal years' FCF; a bank or insurer has no meaningful FCF.
func negativeFCF(in vetoInput) ([]VetoHit, string) {
	id := in.dossier.Identity
	if rules.IsFinancial(id.Sector, id.Industry) {
		return nil, "bank, insurer or BDC: FCF is not meaningful"
	}
	ys := in.dossier.Years
	if len(ys) < 3 {
		return nil, fmt.Sprintf("financial_data.yaml years[]: %d fiscal years, needs 3", len(ys))
	}
	ys = ys[len(ys)-3:]
	var vals []string
	for _, y := range ys {
		if y.Statements.FCF == nil {
			return nil, fmt.Sprintf("financial_data.yaml years[]: no fcf for FY%d", fiscalYear(y))
		}
		if *y.Statements.FCF >= 0 {
			return nil, ""
		}
		vals = append(vals, fmt.Sprintf("FY%d %g", fiscalYear(y), *y.Statements.FCF))
	}
	return []VetoHit{{Detail: "financial_data.yaml years[-3:].statements.fcf: " + strings.Join(vals, ", ")}}, ""
}

func fiscalYear(p eulerpool.Period) int {
	if p.FiscalYear != 0 {
		return p.FiscalYear
	}
	var fy int
	if len(p.PeriodEnd) >= 4 {
		fmt.Sscanf(p.PeriodEnd[:4], "%d", &fy)
	}
	return fy
}

// parseDay reads YYYY-MM-DD, or YYYY-MM as the first of the month.
func parseDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", "2006-01"} {
		if len(s) >= len(layout) {
			if t, err := time.Parse(layout, s[:len(layout)]); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// chairChecks fills coverage, and vetoes_hit when the strategy sets veto.
func (e *env) chairChecks(out *Derived, d eulerpool.Dossier, hv *HumanView, ed *EdgarDoc) {
	out.Coverage = coverageOf(hv, len(d.Years), out.DataGaps, e.now().UTC())
	flags := pack.Active().Strategy.Veto
	if flags == nil {
		return
	}
	var covered *HumanView
	if hv != nil && hv.IsCovered() {
		covered = hv
	}
	hits, unchecked := vetoes(slices.Clone(flags), vetoInput{dossier: d, edgar: ed, human: covered, out: out, now: e.now().UTC()})
	out.VetoesHit, out.VetoesUnchecked = &hits, unchecked
}

// coverageText is the --md cell: the grade, "–" when absent.
func coverageText(c *Coverage) string {
	if c == nil {
		return "–"
	}
	return c.Grade
}

// vetoText is the --md cell: the flags hit (a "?" marks a possible artifact, "unchecked:" the flags
// the data could not settle), "–" when the strategy sets no veto or nothing trips.
func vetoText(d Derived) string {
	var parts []string
	if d.VetoesHit != nil {
		for _, h := range *d.VetoesHit {
			f := h.Flag
			if h.PossibleArtifact != "" {
				f += "?"
			}
			if !slices.Contains(parts, f) {
				parts = append(parts, f)
			}
		}
	}
	if len(d.VetoesUnchecked) > 0 {
		var u []string
		for _, x := range d.VetoesUnchecked {
			u = append(u, x.Flag)
		}
		parts = append(parts, "unchecked: "+strings.Join(u, " "))
	}
	if len(parts) == 0 {
		return "–"
	}
	return strings.Join(parts, " ")
}
