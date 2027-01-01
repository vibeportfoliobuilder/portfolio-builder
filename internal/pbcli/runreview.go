package pbcli

// runreview.go - pb run review: a past run's names then against now (price, dividend, safety, the
// human view, the plan's dividend growth, withholding) and the levels and triggers its agents set
// in their pb-levels blocks. No network; the judgement of what it means stays with the agents.

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// reviewBaselineFile is the run's own record of each name as the run saw it, written by pb report
// build: the "then" column of pb run review.
const reviewBaselineFile = "review_baseline.yaml"

// Row statuses the summary counts.
const (
	reviewCrossed    = "crossed"
	reviewMet        = "met"
	reviewNotMet     = "not_met"
	reviewBehindPlan = "behind_plan"
	reviewOnPlan     = "on_plan"
	reviewGap        = "gap"
)

// ReviewRow is one item then against now; Source names both files and fields.
type ReviewRow struct {
	Item   string `yaml:"item" json:"item"`
	Then   string `yaml:"then" json:"then"`
	Now    string `yaml:"now" json:"now"`
	Status string `yaml:"status,omitempty" json:"status,omitempty"`
	Source string `yaml:"source" json:"source"`
}

// ReviewName is one name of the run: in the final mix, judged by the chair, or both.
type ReviewName struct {
	Ticker  string      `yaml:"ticker" json:"ticker"`
	Kind    string      `yaml:"kind" json:"kind"`
	InFinal bool        `yaml:"in_final_mix,omitempty" json:"in_final_mix,omitempty"`
	Verdict string      `yaml:"verdict_then,omitempty" json:"verdict_then,omitempty"`
	Score   *float64    `yaml:"score_then,omitempty" json:"score_then,omitempty"`
	Rows    []ReviewRow `yaml:"rows" json:"rows"`
	Gaps    []string    `yaml:"data_gaps,omitempty" json:"data_gaps,omitempty"`
}

// ReviewSummary counts the rows.
type ReviewSummary struct {
	Names               int `yaml:"names" json:"names"`
	LevelsHit           int `yaml:"levels_hit" json:"levels_hit"`
	TriggersMet         int `yaml:"triggers_met" json:"triggers_met"`
	ExitsMet            int `yaml:"exits_met" json:"exits_met"`
	DividendsBehindPlan int `yaml:"dividends_behind_plan" json:"dividends_behind_plan"`
	Gaps                int `yaml:"gaps" json:"gaps"`
}

// ReviewDoc is pb run review's answer; a review extension adds rows to it.
type ReviewDoc struct {
	Run     string        `yaml:"run" json:"run"`
	AsOf    string        `yaml:"as_of" json:"as_of"`
	Files   []string      `yaml:"files_read" json:"files_read"`
	Summary ReviewSummary `yaml:"summary" json:"summary"`
	Gaps    []string      `yaml:"data_gaps,omitempty" json:"data_gaps,omitempty"`
	Names   []ReviewName  `yaml:"names" json:"names"`
}

// AddRow adds a row to a name, adding the name when the run did not list it.
func (d *ReviewDoc) AddRow(ticker string, r ReviewRow) {
	t := dirName(ticker)
	for i := range d.Names {
		if d.Names[i].Ticker == t {
			d.Names[i].Rows = append(d.Names[i].Rows, r)
			return
		}
	}
	d.Names = append(d.Names, ReviewName{Ticker: t, Rows: []ReviewRow{r}})
}

// ReviewExtension adds rows to a review (an account's received dividends against the plan, say)
// before the summary is counted. Its rows name their own source.
type ReviewExtension func(e *Env, doc *ReviewDoc) error

var reviewExtensions []ReviewExtension

// RegisterReviewExtension adds an extension; a connector calls it from init, as with
// RegisterReportExtension.
func RegisterReviewExtension(f ReviewExtension) { reviewExtensions = append(reviewExtensions, f) }

// BaselineName is one name as the run saw it (review_baseline.yaml), and as pb run review sees it now.
type BaselineName struct {
	Ticker            string   `yaml:"ticker" json:"ticker"`
	Kind              string   `yaml:"kind" json:"kind"`
	Price             *float64 `yaml:"price,omitempty" json:"price,omitempty"`
	PriceCurrency     string   `yaml:"price_currency,omitempty" json:"price_currency,omitempty"`
	PriceSource       string   `yaml:"price_source,omitempty" json:"price_source,omitempty"`
	TTMDPS            *float64 `yaml:"ttm_dps,omitempty" json:"ttm_dps,omitempty"`
	DividendCurrency  string   `yaml:"dividend_currency,omitempty" json:"dividend_currency,omitempty"`
	YieldPct          *float64 `yaml:"yield_pct,omitempty" json:"yield_pct,omitempty"`
	SafeDividend      string   `yaml:"safe_dividend,omitempty" json:"safe_dividend,omitempty"`
	FairValue         *float64 `yaml:"fair_value,omitempty" json:"fair_value,omitempty"`
	FairValueCurrency string   `yaml:"fair_value_currency,omitempty" json:"fair_value_currency,omitempty"`
	FairValueAsOf     string   `yaml:"fair_value_as_of,omitempty" json:"fair_value_as_of,omitempty"`
	Moat              string   `yaml:"moat,omitempty" json:"moat,omitempty"`
	MoatAsOf          string   `yaml:"moat_as_of,omitempty" json:"moat_as_of,omitempty"`
}

// ReviewBaseline is data/runs/<run>/review_baseline.yaml.
type ReviewBaseline struct {
	AsOf  string         `yaml:"as_of" json:"as_of"`
	Run   string         `yaml:"run" json:"run"`
	Names []BaselineName `yaml:"names" json:"names"`
}

// nameDir is the folder of a name's files: data/etfs/<T> for a fund, else data/stocks/<T>.
func (e *env) nameDir(t, kind string) string {
	if kind == kindETF {
		return "etfs"
	}
	if kind == "" {
		if _, err := os.Stat(e.path("stocks", t)); err != nil {
			if _, err := os.Stat(e.path("etfs", t)); err == nil {
				return "etfs"
			}
		}
	}
	return "stocks"
}

// snapshotName reads one name's figures from its files as they are now.
func (e *env) snapshotName(ticker, kind string) BaselineName {
	t := dirName(ticker)
	dir := e.nameDir(t, kind)
	s := BaselineName{Ticker: t, Kind: kindStock}
	if dir == "etfs" {
		s.Kind = kindETF
	}
	fd, _ := e.readUnder(filepath.Join(dir, t, "financial_data.yaml"))
	if dir == "stocks" {
		fd = e.dividendsByPriceDay(t, fd)
	}
	dv, _ := e.readUnder(filepath.Join(dir, t, "derived.yaml"))
	if p := numAt(fd, "price.current"); p != nil {
		s.Price, s.PriceSource = p, "financial_data.yaml price.current"
		if a, _ := dig(fd, "price.price_as_of").(string); a != "" {
			s.PriceSource += " (price_as_of " + a + ")"
		}
	} else if p := numAt(dv, "price"); p != nil {
		s.Price, s.PriceSource = p, "derived.yaml price"
	}
	s.PriceCurrency, _ = dig(fd, "price_currency").(string)
	if s.PriceCurrency == "" {
		s.PriceCurrency, _ = dig(dv, "price_currency").(string)
	}
	s.TTMDPS = numAt(fd, "dividend_history.ttm_per_share")
	if s.Kind == kindStock {
		s.DividendCurrency = e.ledgerCcy(t)
	}
	s.YieldPct = numAt(dv, "yield_pct")
	s.SafeDividend, _ = dig(dv, "rules.safe_dividend").(string)
	var hv HumanView
	if ok, _ := e.readYAML(&hv, dir, t, "human_view.yaml"); ok && hv.IsCovered() {
		if hv.FairValue > 0 {
			s.FairValue, s.FairValueCurrency, s.FairValueAsOf = ptr(hv.FairValue), hv.FairValueCurrency, hv.FairValueAsOf
		}
		s.Moat, s.MoatAsOf = hv.Moat, cmp.Or(hv.ReportDate, hv.AsOf)
	}
	return s
}

// writeReviewBaseline records every watchlist name as the run sees it, in the run folder (when it
// exists), for a later pb run review.
func (e *env) writeReviewBaseline(run string) (string, error) {
	if _, err := os.Stat(e.path("runs", run)); err != nil {
		return "", nil
	}
	w, err := e.readWatchlist()
	if err != nil || len(w.Items) == 0 {
		return "", err
	}
	b := ReviewBaseline{AsOf: e.today(), Run: run}
	for _, it := range w.Items {
		b.Names = append(b.Names, e.snapshotName(it.Ticker, it.Kind))
	}
	return e.writeYAML(b, "runs", run, reviewBaselineFile)
}

// runDateRe is a run folder's name.
var runDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// lastReviewableRun is the newest run folder holding what a review reads: verdicts, fit or the
// final mix (a run started today has none yet).
func (e *env) lastReviewableRun() (string, error) {
	ents, _ := os.ReadDir(e.path("runs"))
	var ds []string
	for _, d := range ents {
		if d.IsDir() && runDateRe.MatchString(d.Name()) {
			ds = append(ds, d.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ds)))
	for _, d := range ds {
		dir := e.path("runs", d)
		if _, err := os.Stat(filepath.Join(dir, "allocation_final.yaml")); err == nil {
			return d, nil
		}
		for _, g := range []string{"verdicts.md", "fit.md"} {
			if name, _, _ := agentFile(dir, g, nil); name != "" {
				return d, nil
			}
		}
	}
	return "", fmt.Errorf("no run folder under %s has verdicts.md, fit.md or allocation_final.yaml", e.path("runs"))
}

// reviewFile is one agent file of the run: its ticker sections and its pb-levels entries.
type reviewFile struct {
	name     string
	sections map[string]string // ticker → section body
	order    []string
	levels   map[string]LevelsEntry
	hasBlock bool
}

// readReviewFile reads verdicts.md or fit.md (or its joined batch files); a missing file or block is
// a gap in doc.
func (e *env) readReviewFile(doc *ReviewDoc, dir, glob string) reviewFile {
	rf := reviewFile{sections: map[string]string{}}
	name, md, err := agentFile(dir, glob, nil)
	if err != nil || name == "" {
		doc.Gaps = append(doc.Gaps, fmt.Sprintf("no %s in the run: its names, levels and triggers are DATA UNAVAILABLE", glob))
		return rf
	}
	rf.name = name
	doc.Files = append(doc.Files, name)
	rest, blocks := cutLevels(md)
	_, secs := splitOrdered(rest)
	for _, s := range secs {
		if isTickerHead(s.Head, nil) {
			t := headTicker(s.Head)
			if _, dup := rf.sections[t]; !dup {
				rf.order = append(rf.order, t)
			}
			rf.sections[t] = s.Body
		}
	}
	if len(blocks) == 0 {
		doc.Gaps = append(doc.Gaps, fmt.Sprintf("%s has no ```yaml pb-levels block: its levels and triggers are DATA UNAVAILABLE", name))
		return rf
	}
	rf.hasBlock = true
	lv, err := parseLevels(blocks)
	if err != nil {
		doc.Gaps = append(doc.Gaps, fmt.Sprintf("%s: the pb-levels block is unreadable (%v): DATA UNAVAILABLE", name, err))
	}
	rf.levels = lv
	return rf
}

// fmtNum prints a figure, with its currency when there is one; DATA UNAVAILABLE when missing.
func fmtNum(p *float64, ccy string) string {
	if p == nil {
		return unavailable
	}
	s := strconv.FormatFloat(*p, 'f', -1, 64)
	if ccy != "" {
		s += " " + strings.ToUpper(ccy)
	}
	return s
}

func orUnavailable(s string) string { return cmp.Or(s, unavailable) }

// changePct is the move from then to now, "+12.3%"; "" when either is missing.
func changePct(then, now *float64) string {
	if then == nil || now == nil || *then == 0 {
		return reviewGap
	}
	return fmt.Sprintf("%+.1f%%", (*now / *then - 1)*100)
}

// thenFromHistory fills a name's then price and TTM dividend from the files' own history when the
// run kept no baseline: the run month's close and the ledger's payments in the year to the run.
func (e *env) thenFromHistory(t, dir, run string) BaselineName {
	b := BaselineName{Ticker: t}
	fd, _ := e.readUnder(filepath.Join(dir, t, "financial_data.yaml"))
	if p := numAt(fd, "price.monthly_closes."+run[:7]); p != nil {
		b.Price, b.PriceSource = p, "financial_data.yaml price.monthly_closes."+run[:7]+" (the run month's close)"
		var d eulerpool.Dossier
		if ok, _ := e.readYAML(&d, dir, t, "financial_data.yaml"); ok && dir == "stocks" && d.ClosesApart() {
			b.Price = nil
			b.PriceSource += ", not read: the closes are in another unit or currency than price.current"
		}
	}
	b.PriceCurrency, _ = dig(fd, "price_currency").(string)
	runDay, err := time.Parse("2006-01-02", run)
	if err != nil {
		return b
	}
	from := runDay.AddDate(-1, 0, 0).Format("2006-01-02")
	pays, _ := dig(fd, "dividend_history.payments").([]any)
	oldest := ""
	sum, n := 0.0, 0
	for _, p := range pays {
		ex, _ := dig(p, "ex_date").(string)
		if oldest == "" || ex < oldest {
			oldest = ex
		}
		if v := numAt(p, "dps"); v != nil && ex > from && ex <= run {
			sum += *v
			n++
		}
	}
	// The ledger keeps three years: a run older than its first payment has no TTM here.
	if n > 0 && oldest != "" && oldest <= from {
		b.TTMDPS = ptr(roundN(sum, 6))
	}
	if dir == "stocks" {
		b.DividendCurrency = e.ledgerCcy(t)
	}
	return b
}

// reviewName builds one name's rows.
func (e *env) reviewName(n *ReviewName, run string, base map[string]BaselineName, chair, strat LevelsEntry, hasChair, hasStrat bool,
	scen *ScenarioFile, check map[string]rules.Line, now time.Time) {
	dir := e.nameDir(n.Ticker, n.Kind)
	cur := e.snapshotName(n.Ticker, n.Kind)
	n.Kind = cur.Kind
	then, okBase := base[n.Ticker]
	thenSrc := "review_baseline.yaml"
	if !okBase {
		then = e.thenFromHistory(n.Ticker, dir, run)
		thenSrc = "history in today's files (no review_baseline.yaml entry)"
	}
	add := func(r ReviewRow) { n.Rows = append(n.Rows, r) }
	ps := func(b BaselineName) string { return cmp.Or(b.PriceSource, "price") }

	add(ReviewRow{Item: "price", Then: fmtNum(then.Price, then.PriceCurrency), Now: fmtNum(cur.Price, cur.PriceCurrency), Status: changePct(then.Price, cur.Price),
		Source: "then: " + thenSrc + " " + ps(then) + "; now: " + ps(cur)})
	dpsThenSrc := thenSrc + " ttm_dps"
	if !okBase {
		dpsThenSrc = "financial_data.yaml dividend_history.payments, ex-dates in the year to " + run
	}
	add(ReviewRow{Item: "ttm_dps", Then: fmtNum(then.TTMDPS, then.DividendCurrency), Now: fmtNum(cur.TTMDPS, cur.DividendCurrency), Status: changePct(then.TTMDPS, cur.TTMDPS),
		Source: "then: " + dpsThenSrc + "; now: financial_data.yaml dividend_history.ttm_per_share"})
	yThen, ySrc := then.YieldPct, thenSrc+" yield_pct"
	if l, ok := check[n.Ticker]; ok && l.YieldPct != nil && !okBase {
		yThen, ySrc = l.YieldPct, "check_final.yaml lines_filled[ticker="+n.Ticker+"].yield_pct"
	}
	add(ReviewRow{Item: "yield_pct", Then: fmtNum(yThen, ""), Now: fmtNum(cur.YieldPct, ""), Status: changeOrGap(yThen, cur.YieldPct),
		Source: "then: " + ySrc + "; now: derived.yaml yield_pct"})
	add(sameRow("safe_dividend", then.SafeDividend, cur.SafeDividend, okBase, "then: "+thenSrc+" safe_dividend; now: derived.yaml rules.safe_dividend"))
	fvText := func(b BaselineName) string {
		if b.FairValue == nil {
			return ""
		}
		return fmtNum(b.FairValue, b.FairValueCurrency)
	}
	add(datedRow("fair_value", fvText(then), then.FairValueAsOf, fvText(cur), cur.FairValueAsOf, okBase,
		"then: "+thenSrc+" fair_value, fair_value_as_of; now: human_view.yaml fair_value, fair_value_as_of"))
	add(datedRow("moat", then.Moat, then.MoatAsOf, cur.Moat, cur.MoatAsOf, okBase,
		"then: "+thenSrc+" moat, moat_as_of; now: human_view.yaml moat, report_date"))

	// The plan's dividend growth against the dividend's growth since.
	if scen != nil && n.Kind == kindStock {
		var base *float64
		for _, sn := range scen.Names {
			if dirName(sn.Ticker) == n.Ticker {
				if c, ok := sn.Cases["base"]; ok {
					base = c.DivGrowth
				}
			}
		}
		r := ReviewRow{Item: "div_growth", Then: fmtNum(base, ""), Source: "then: scenario_inputs.yaml names[ticker=" + n.Ticker + "].cases.base.div_growth; now: ttm_dps now against then, a year"}
		runDay, _ := time.Parse("2006-01-02", run)
		years := now.Sub(runDay).Hours() / 24 / 365.25
		switch {
		case base == nil || then.TTMDPS == nil || cur.TTMDPS == nil || *then.TTMDPS <= 0:
			r.Now, r.Status = unavailable, reviewGap
		case years < 0.5:
			g := (*cur.TTMDPS / *then.TTMDPS - 1) * 100
			r.Now, r.Status = fmt.Sprintf("%+.2f%% in %.2f years (too soon to annualise)", g, years), "too_soon"
		default:
			g := (math.Pow(*cur.TTMDPS / *then.TTMDPS, 1/years) - 1) * 100
			r.Now, r.Status = fmt.Sprintf("%.2f%% a year over %.1f years", g, years), reviewOnPlan
			if g < *base {
				r.Status = reviewBehindPlan
			}
		}
		add(r)
	}

	// The withholding the run's check assumed against the packs' rate now (final-mix lines).
	if n.InFinal {
		r := ReviewRow{Item: "withholding_pct", Source: "then: check_final.yaml lines_filled[ticker=" + n.Ticker + "].withholding_pct; now: the active packs (rules)"}
		l, ok := check[n.Ticker]
		var thenW *float64
		if ok {
			thenW = l.WithholdingPct
		}
		r.Then = fmtNum(thenW, "")
		var w *rules.Withholding
		if n.Kind == kindETF {
			w = rules.FundWithholding(l.ISIN)
		} else {
			var d Derived
			if okD, _ := e.readYAML(&d, "stocks", n.Ticker, "derived.yaml"); okD {
				w = rules.WithholdingFor(d.Country, d.ISIN, e.isREIT(n.Ticker))
			}
		}
		var nowW *float64
		if w != nil {
			nowW = ptr(w.RatePct)
			r.Source += fmt.Sprintf(" for %s, tier %s", w.Country, w.Tier)
		}
		r.Now = fmtNum(nowW, "")
		r.Status = sameStatus(r.Then, r.Now)
		add(r)
	}

	// The levels and triggers of the pb-levels blocks.
	if hasChair {
		n.Verdict, n.Score = cmp.Or(chair.Verdict, n.Verdict), chair.Score
		if chair.Trigger != nil {
			add(e.condRow("trigger", *chair.Trigger, n.Ticker, dir))
		}
	}
	if hasStrat {
		price := cur.Price
		if strat.AddBelow != nil {
			add(levelRow("add_below", *strat.AddBelow, price, cur.PriceCurrency, func(p, l float64) bool { return p <= l }))
		}
		if strat.TrimAbove != nil {
			add(levelRow("trim_above", *strat.TrimAbove, price, cur.PriceCurrency, func(p, l float64) bool { return p >= l }))
		}
		for i, c := range strat.ExitIf {
			add(e.condRow(fmt.Sprintf("exit_if[%d]", i), c, n.Ticker, dir))
		}
		if chair.Trigger == nil && strat.Trigger != nil {
			add(e.condRow("trigger", *strat.Trigger, n.Ticker, dir))
		}
	}
}

// changeOrGap is changePct in points for yields.
func changeOrGap(then, now *float64) string {
	if then == nil || now == nil {
		return reviewGap
	}
	return fmt.Sprintf("%+.2f pts", *now-*then)
}

// sameRow compares two texts; a missing then without a baseline is a gap, never "changed".
func sameRow(item, then, now string, okBase bool, src string) ReviewRow {
	r := ReviewRow{Item: item, Then: orUnavailable(then), Now: orUnavailable(now), Source: src}
	if !okBase && then == "" {
		r.Then = unavailable + " (not recorded by the run)"
	}
	r.Status = sameStatus(r.Then, r.Now)
	return r
}

// datedRow compares a human view's figure and its date: changed (the figure moved), re_dated (the
// same figure, newly dated) or unchanged.
func datedRow(item, thenV, thenD, nowV, nowD string, okBase bool, src string) ReviewRow {
	text := func(v, d string) string {
		if v == "" {
			return ""
		}
		return v + " (" + orUnavailable(d) + ")"
	}
	r := sameRow(item, text(thenV, thenD), text(nowV, nowD), okBase, src)
	if r.Status == "changed" && thenV == nowV {
		r.Status = "re_dated"
	}
	return r
}

func sameStatus(then, now string) string {
	switch {
	case strings.HasPrefix(then, unavailable) || strings.HasPrefix(now, unavailable):
		return reviewGap
	case then == now:
		return "unchanged"
	}
	return "changed"
}

// levelRow says whether today's price has crossed a level the strategist set.
func levelRow(item string, level float64, price *float64, ccy string, crossed func(p, l float64) bool) ReviewRow {
	r := ReviewRow{Item: item, Then: fmtNum(&level, ccy), Now: fmtNum(price, ccy), Source: "then: fit.md pb-levels " + item + "; now: price (financial_data.yaml price.current)"}
	switch {
	case price == nil:
		r.Status = reviewGap
	case crossed(*price, level):
		r.Status = reviewCrossed
	default:
		r.Status = "not_crossed"
	}
	return r
}

// condRow evaluates one condition on a field of the name's files now.
func (e *env) condRow(item string, c LevelsCond, t, dir string) ReviewRow {
	r := ReviewRow{Item: item, Then: condText(c), Source: "then: pb-levels " + item + "; now: " + c.Field}
	file, path, ok := strings.Cut(strings.TrimSpace(c.Field), " ")
	if !ok || !strings.HasSuffix(file, ".yaml") || strings.ContainsAny(file, `/\`) {
		r.Now, r.Status = unavailable+": field must be \"<file>.yaml <path>\"", reviewGap
		return r
	}
	v, err := e.readUnder(filepath.Join(dir, t, file))
	if err != nil {
		r.Now, r.Status = unavailable+": no "+filepath.ToSlash(filepath.Join(dir, t, file)), reviewGap
		return r
	}
	got := dig(v, strings.TrimSpace(path))
	if l, isList := got.([]any); isList && len(l) == 1 {
		got = l[0]
	}
	if got == nil {
		r.Now, r.Status = unavailable+": "+c.Field+" not found", reviewGap
		return r
	}
	r.Now = cell(got)
	met := false
	switch {
	case c.Equals != nil:
		met = strings.EqualFold(cell(got), cell(c.Equals))
		if a, b := numAt(map[string]any{"v": got}, "v"), numAt(map[string]any{"v": c.Equals}, "v"); a != nil && b != nil {
			met = *a == *b
		}
	case c.Below != nil || c.Above != nil:
		x := numAt(map[string]any{"v": got}, "v")
		if x == nil {
			r.Status = reviewGap
			return r
		}
		met = (c.Below == nil || *x < *c.Below) && (c.Above == nil || *x > *c.Above)
	default:
		r.Now, r.Status = unavailable+": the condition has no equals, below or above", reviewGap
		return r
	}
	r.Status = reviewNotMet
	if met {
		r.Status = reviewMet
	}
	return r
}

// condText prints a condition as the agent set it.
func condText(c LevelsCond) string {
	var parts []string
	if c.Equals != nil {
		parts = append(parts, "equals "+cell(c.Equals))
	}
	if c.Below != nil {
		parts = append(parts, "below "+strconv.FormatFloat(*c.Below, 'f', -1, 64))
	}
	if c.Above != nil {
		parts = append(parts, "above "+strconv.FormatFloat(*c.Above, 'f', -1, 64))
	}
	return c.Field + " " + strings.Join(parts, " and ")
}

// review builds the whole review of one run.
func (e *env) review(run string) (*ReviewDoc, error) {
	dir := e.path("runs", run)
	if _, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("no run folder %s", dir)
	}
	doc := &ReviewDoc{Run: run, AsOf: e.today()}
	var final rules.Allocation
	okFinal, err := e.readYAML(&final, "runs", run, "allocation_final.yaml")
	if err != nil {
		return nil, err
	}
	if okFinal {
		doc.Files = append(doc.Files, "allocation_final.yaml")
	} else {
		doc.Gaps = append(doc.Gaps, "no allocation_final.yaml in the run: the final mix's withholding rows are DATA UNAVAILABLE")
	}
	verdicts := e.readReviewFile(doc, dir, "verdicts.md")
	fit := e.readReviewFile(doc, dir, "fit.md")
	var bl ReviewBaseline
	base := map[string]BaselineName{}
	if ok, _ := e.readYAML(&bl, "runs", run, reviewBaselineFile); ok {
		doc.Files = append(doc.Files, reviewBaselineFile)
		for _, b := range bl.Names {
			base[dirName(b.Ticker)] = b
		}
	} else {
		doc.Gaps = append(doc.Gaps, "no "+reviewBaselineFile+" (pb report build writes it): then-values come from today's files' history; safe_dividend, fair value and moat then are DATA UNAVAILABLE")
	}
	var scen *ScenarioFile
	var sf ScenarioFile
	if ok, _ := e.readYAML(&sf, "runs", run, "scenario_inputs.yaml"); ok {
		scen = &sf
		doc.Files = append(doc.Files, "scenario_inputs.yaml")
	} else {
		doc.Gaps = append(doc.Gaps, "no scenario_inputs.yaml in the run: the plan's dividend growth is DATA UNAVAILABLE")
	}
	check := map[string]rules.Line{}
	var chk struct {
		Lines []rules.Line `yaml:"lines_filled"`
	}
	if ok, _ := e.readYAML(&chk, "runs", run, "check_final.yaml"); ok {
		doc.Files = append(doc.Files, "check_final.yaml")
		for _, l := range chk.Lines {
			check[dirName(l.Ticker)] = l
		}
	} else if okFinal {
		doc.Gaps = append(doc.Gaps, "no check_final.yaml in the run: the withholding then is DATA UNAVAILABLE")
	}

	// The names: the final mix first, then the chair's, then the strategist's.
	idx := map[string]int{}
	addName := func(t, kind string) *ReviewName {
		t = dirName(t)
		if i, ok := idx[t]; ok {
			return &doc.Names[i]
		}
		idx[t] = len(doc.Names)
		doc.Names = append(doc.Names, ReviewName{Ticker: t, Kind: kind})
		return &doc.Names[len(doc.Names)-1]
	}
	for _, l := range final.Lines {
		kind := ""
		if l.IsETF() {
			kind = kindETF
		}
		addName(l.Ticker, kind).InFinal = true
	}
	for _, rf := range []reviewFile{verdicts, fit} {
		for _, t := range rf.order {
			addName(t, "")
		}
		var extra []string
		for t := range rf.levels {
			extra = append(extra, t)
		}
		sort.Strings(extra)
		for _, t := range extra {
			addName(t, "")
		}
	}
	for i := range doc.Names {
		n := &doc.Names[i]
		if s, ok := verdicts.sections[n.Ticker]; ok {
			n.Verdict = verdictOf(s)
		}
		chair, hasChair := verdicts.levels[n.Ticker]
		strat, hasStrat := fit.levels[n.Ticker]
		if verdicts.hasBlock && !hasChair {
			n.Gaps = append(n.Gaps, verdicts.name+": no pb-levels entry: the verdict's trigger is DATA UNAVAILABLE")
		}
		if fit.hasBlock && !hasStrat {
			n.Gaps = append(n.Gaps, fit.name+": no pb-levels entry: add, trim and exit levels are DATA UNAVAILABLE")
		}
		e.reviewName(n, run, base, chair, strat, hasChair, hasStrat, scen, check, e.now().UTC())
	}
	for _, x := range reviewExtensions {
		if err := x(e, doc); err != nil {
			return doc, err
		}
	}
	doc.count()
	return doc, nil
}

// count fills the summary from the rows (extension rows included).
func (d *ReviewDoc) count() {
	s := ReviewSummary{Names: len(d.Names), Gaps: len(d.Gaps)}
	for _, n := range d.Names {
		s.Gaps += len(n.Gaps)
		for _, r := range n.Rows {
			switch {
			case r.Status == reviewCrossed:
				s.LevelsHit++
			case r.Status == reviewMet && strings.HasPrefix(r.Item, "exit_if"):
				s.ExitsMet++
			case r.Status == reviewMet:
				s.TriggersMet++
			case r.Status == reviewBehindPlan:
				s.DividendsBehindPlan++
			case r.Status == reviewGap:
				s.Gaps++
			}
		}
	}
	d.Summary = s
}

func reviewCmd(e *env) *cobra.Command {
	var run string
	var last bool
	c := &cobra.Command{
		Use:   "review [--run <date> | --last] [--md]",
		Short: "A past run's names then against now: price, dividend, safety, human view, plan, levels and triggers",
		Long: `For every name in the run's allocation_final.yaml and in its verdicts.md and fit.md, then against now:
  price, ttm_dps, yield_pct   then: the run's review_baseline.yaml (pb report build writes it), else the
                              run month's close (price.monthly_closes) and the ledger's payments in the
                              year to the run; now: financial_data.yaml and derived.yaml
  safe_dividend               derived.yaml rules.safe_dividend (then: the baseline)
  fair_value, moat            human_view.yaml with their dates, changed or unchanged (then: the baseline)
  div_growth                  the run's scenario_inputs.yaml base div_growth against the TTM dividend's
                              growth a year since (behind_plan or on_plan; too_soon under half a year)
  withholding_pct             final-mix lines: check_final.yaml lines_filled against the packs' rate now
  add_below, trim_above       fit.md's pb-levels levels against today's price (crossed or not_crossed)
  trigger, exit_if[i]         the pb-levels conditions ({field: "<file>.yaml <pb get path>", equals |
                              below | above}) on the name's files now (met or not_met)
The levels come from the fenced block each file ends with:
  ` + "```yaml pb-levels" + `
  - ticker: AAA
    verdict: WATCHLIST
    score: 78
    trigger: {field: "derived.yaml rules.safe_dividend", equals: pass}
    add_below: 41.0
    trim_above: 88.0
    exit_if: [{field: "derived.yaml rules.safe_dividend", equals: fail}]
  ` + "```" + `
A missing file, block or entry is a gap (DATA UNAVAILABLE), never a pass. Summary: levels hit, triggers
met, exits met, dividends behind plan, gaps. A connector may add rows (RegisterReviewExtension).
--last (the default) is the newest run folder with verdicts, fit or a final mix. No network; writes nothing.
Examples:
  pb run review --last --md
  pb run review --run <date>`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if run != "" && last {
				return fmt.Errorf("give --run <date> or --last, not both")
			}
			if run == "" {
				r, err := e.lastReviewableRun()
				if err != nil {
					return err
				}
				run = r
			}
			if !runDateRe.MatchString(run) {
				return fmt.Errorf("--run %q is not a YYYY-MM-DD run folder", run)
			}
			doc, err := e.review(run)
			if err != nil {
				return err
			}
			if e.md {
				_, err := fmt.Fprint(e.out, reviewMarkdown(doc))
				return err
			}
			return e.printJSON(doc)
		},
	}
	c.Flags().StringVar(&run, "run", "", "the run date to review")
	c.Flags().BoolVar(&last, "last", false, "the newest run with verdicts, fit or a final mix (the default)")
	return c
}

// reviewMarkdown is the --md form: the summary and gaps, then a table per name.
func reviewMarkdown(d *ReviewDoc) string {
	var b strings.Builder
	s := d.Summary
	fmt.Fprintf(&b, "# Since the run of %s (now %s)\n\n", d.Run, d.AsOf)
	fmt.Fprintf(&b, "Summary: %d names; levels hit %d; triggers met %d; exits met %d; dividends behind plan %d; gaps %d.\n",
		s.Names, s.LevelsHit, s.TriggersMet, s.ExitsMet, s.DividendsBehindPlan, s.Gaps)
	fmt.Fprintf(&b, "Files read: %s.\n", strings.Join(d.Files, ", "))
	for _, g := range d.Gaps {
		fmt.Fprintf(&b, "- %s: %s\n", unavailable, g)
	}
	b.WriteString("\n")
	for _, n := range d.Names {
		head := n.Ticker
		var tags []string
		if n.Verdict != "" {
			v := "verdict then " + n.Verdict
			if n.Score != nil {
				v += fmt.Sprintf(", score %g", *n.Score)
			}
			tags = append(tags, v)
		}
		if n.InFinal {
			tags = append(tags, "in the final mix")
		}
		if len(tags) > 0 {
			head += " (" + strings.Join(tags, "; ") + ")"
		}
		fmt.Fprintf(&b, "## %s\n\n", head)
		for _, g := range n.Gaps {
			fmt.Fprintf(&b, "- %s: %s\n", unavailable, g)
		}
		var rows [][]string
		for _, r := range n.Rows {
			rows = append(rows, []string{r.Item, r.Then, r.Now, r.Status, r.Source})
		}
		b.WriteString(mdTable([]string{"Item", "Then", "Now", "Status", "Source"}, rows))
		b.WriteString("\n")
	}
	return b.String()
}
