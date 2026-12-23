package pbcli

// runreview_test.go - pb run review over two made-up runs: levels crossed, triggers and exits met,
// the plan's dividend growth, a missing pb-levels block as a gap, and a review extension's rows. Also
// that pb run section and pb run join keep the block out of the prose.

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const reviewLevelsChair = "```yaml pb-levels\n" + `- ticker: TSTC
  verdict: BUY-WORTHY
  score: 80
  trigger: {field: "derived.yaml rules.safe_dividend", equals: pass}
- ticker: TSTD
  verdict: PASS
  score: 41
` + "```\n"

const reviewLevelsStrategist = "```yaml pb-levels\n" + `- ticker: TSTC
  add_below: 48
  trim_above: 90
- ticker: TSTD
  trim_above: 85
  exit_if: [{field: "derived.yaml rules.safe_dividend", equals: fail}, {field: "derived.yaml yield_pct", below: 1}]
` + "```\n"

var reviewFiles = map[string]string{
	"stocks/TSTC/financial_data.yaml": `price_currency: XTS
price: {current: 45, price_as_of: "2031-06-14", monthly_closes: {"2030-06": 50, "2031-03": 47}}
dividend_history:
  currency: XTS
  ttm_per_share: 2.2
  payments:
  - {ex_date: "2029-12-10", dps: 0.45}
  - {ex_date: "2030-06-10", dps: 0.5}
  - {ex_date: "2030-09-10", dps: 0.5}
  - {ex_date: "2030-12-10", dps: 0.5}
  - {ex_date: "2031-02-10", dps: 0.55}
  - {ex_date: "2031-05-10", dps: 0.55}
`,
	"stocks/TSTC/derived.yaml":        "ticker: TSTC\ncountry: US\nisin: US0000000001\nyield_pct: 4.9\nrules: {safe_dividend: pass}\n",
	"stocks/TSTC/human_view.yaml":     "as_of: \"2031-05-01\"\nsource: test\nmoat: Wide\nreport_date: \"2031-05-01\"\nfair_value: 62\nfair_value_currency: XTS\nfair_value_as_of: \"2031-05-01\"\n",
	"stocks/TSTD/financial_data.yaml": "price_currency: XTS\nprice: {current: 90}\ndividend_history: {currency: XTS, ttm_per_share: 1}\n",
	"stocks/TSTD/derived.yaml":        "ticker: TSTD\ncountry: US\nyield_pct: 1.1\nrules: {safe_dividend: fail}\n",

	// Run A: the full set of files.
	"runs/2030-06-15/verdicts.md":           "# Verdicts\n\n## TSTC — Test Co\n- Verdict: **BUY-WORTHY**\n\n## TSTD — Test Two\n- Verdict: **PASS**\n\n" + reviewLevelsChair,
	"runs/2030-06-15/fit.md":                "# Fit\n\n## TSTC — Test Co\nAdd on weakness.\n\n" + reviewLevelsStrategist,
	"runs/2030-06-15/allocation_final.yaml": "lines:\n- {ticker: TSTC, kind: stock, weight_pct: 100}\n",
	"runs/2030-06-15/check_final.yaml":      "lines_filled:\n- {ticker: TSTC, kind: stock, weight_pct: 100, yield_pct: 4, withholding_pct: 15}\n",
	"runs/2030-06-15/scenario_inputs.yaml":  "names:\n- ticker: TSTC\n  cases:\n    base: {div_growth: 12, price_cagr: 4}\n",
	"runs/2030-06-15/review_baseline.yaml": `as_of: "2030-06-15"
run: "2030-06-15"
names:
- {ticker: TSTC, kind: stock, price: 50, price_currency: XTS, ttm_dps: 2, dividend_currency: XTS, yield_pct: 4, safe_dividend: pass, fair_value: 60, fair_value_currency: XTS, fair_value_as_of: "2030-01-10", moat: Wide, moat_as_of: "2030-01-10"}
`,
	// Run B: newer, verdicts without a pb-levels block, no baseline.
	"runs/2031-03-01/verdicts.md": "# Verdicts\n\n## TSTC — Test Co\n- Verdict: **WATCHLIST**\n",
	// Today's run, started: nothing to review yet.
	"runs/2031-06-15/screen_notes.md": "# Screen notes\n",
}

func reviewEnv(t *testing.T) (*env, *bytes.Buffer) {
	t.Helper()
	data := t.TempDir()
	writeData(t, data, reviewFiles)
	var out bytes.Buffer
	return &env{data: data, out: &out, now: func() time.Time { return time.Date(2031, 6, 15, 0, 0, 0, 0, time.UTC) }}, &out
}

func runReview(t *testing.T, e *env, out *bytes.Buffer, args ...string) ReviewDoc {
	t.Helper()
	out.Reset()
	c := runCmd(e)
	c.SetArgs(append([]string{"review"}, args...))
	c.SetOut(&bytes.Buffer{})
	c.SetErr(&bytes.Buffer{})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	var d ReviewDoc
	if e.md {
		return d
	}
	if err := json.Unmarshal(out.Bytes(), &d); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return d
}

func reviewRow(t *testing.T, d ReviewDoc, ticker, item string) ReviewRow {
	t.Helper()
	for _, n := range d.Names {
		if n.Ticker != ticker {
			continue
		}
		for _, r := range n.Rows {
			if r.Item == item {
				return r
			}
		}
	}
	t.Fatalf("no %s row for %s in %+v", item, ticker, d.Names)
	return ReviewRow{}
}

func TestRunReviewLevelsAndTriggers(t *testing.T) {
	e, out := reviewEnv(t)
	d := runReview(t, e, out, "--run", "2030-06-15")
	if len(d.Names) != 2 || d.Names[0].Ticker != "TSTC" || !d.Names[0].InFinal || d.Names[0].Verdict != "BUY-WORTHY" || *d.Names[0].Score != 80 {
		t.Fatalf("names %+v", d.Names)
	}
	if r := reviewRow(t, d, "TSTC", "price"); r.Then != "50 XTS" || r.Now != "45 XTS" || r.Status != "-10.0%" || !strings.Contains(r.Source, "review_baseline.yaml") {
		t.Errorf("price %+v", r)
	}
	if r := reviewRow(t, d, "TSTC", "add_below"); r.Status != reviewCrossed {
		t.Errorf("add_below 48 at 45: %+v", r)
	}
	if r := reviewRow(t, d, "TSTC", "trim_above"); r.Status != "not_crossed" {
		t.Errorf("trim_above 90 at 45: %+v", r)
	}
	if r := reviewRow(t, d, "TSTD", "trim_above"); r.Status != reviewCrossed {
		t.Errorf("trim_above 85 at 90: %+v", r)
	}
	if r := reviewRow(t, d, "TSTC", "trigger"); r.Status != reviewMet || r.Now != "pass" {
		t.Errorf("trigger %+v", r)
	}
	if r := reviewRow(t, d, "TSTD", "exit_if[0]"); r.Status != reviewMet {
		t.Errorf("exit 0 %+v", r)
	}
	if r := reviewRow(t, d, "TSTD", "exit_if[1]"); r.Status != reviewNotMet {
		t.Errorf("exit 1 (yield 1.1 not below 1) %+v", r)
	}
	// 2 → 2.2 in a year is 10% a year, under the base case's 12%.
	if r := reviewRow(t, d, "TSTC", "div_growth"); r.Status != reviewBehindPlan || r.Then != "12" || !strings.HasPrefix(r.Now, "10.0") {
		t.Errorf("div_growth %+v", r)
	}
	if r := reviewRow(t, d, "TSTC", "fair_value"); r.Status != "changed" || r.Now != "62 XTS (2031-05-01)" {
		t.Errorf("fair value %+v", r)
	}
	if r := reviewRow(t, d, "TSTC", "moat"); r.Status != "re_dated" {
		t.Errorf("moat %+v", r)
	}
	if r := reviewRow(t, d, "TSTC", "withholding_pct"); r.Then != "15" || r.Now != "25" || r.Status != "changed" {
		t.Errorf("withholding %+v", r)
	}
	s := d.Summary
	if s.Names != 2 || s.LevelsHit != 2 || s.TriggersMet != 1 || s.ExitsMet != 1 || s.DividendsBehindPlan != 1 {
		t.Errorf("summary %+v", s)
	}
	e.md = true
	runReview(t, e, out, "--run", "2030-06-15")
	for _, want := range []string{"# Since the run of 2030-06-15", "levels hit 2; triggers met 1; exits met 1; dividends behind plan 1", "## TSTC (verdict then BUY-WORTHY, score 80; in the final mix)", "| add_below | 48 XTS | 45 XTS | crossed |"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestRunReviewLastAndAMissingBlock(t *testing.T) {
	e, out := reviewEnv(t)
	d := runReview(t, e, out, "--last")
	if d.Run != "2031-03-01" {
		t.Fatalf("--last picked %s", d.Run)
	}
	gaps := strings.Join(d.Gaps, "\n")
	for _, want := range []string{"verdicts.md has no ```yaml pb-levels block", "no fit.md in the run", "no review_baseline.yaml"} {
		if !strings.Contains(gaps, want) {
			t.Errorf("missing gap %q in\n%s", want, gaps)
		}
	}
	if len(d.Names) != 1 || d.Names[0].Verdict != "WATCHLIST" {
		t.Fatalf("names %+v", d.Names)
	}
	// Without a baseline: the run month's close and the ledger's year to the run.
	if r := reviewRow(t, d, "TSTC", "price"); r.Then != "47 XTS" || !strings.Contains(r.Source, "monthly_closes.2031-03") {
		t.Errorf("price %+v", r)
	}
	if r := reviewRow(t, d, "TSTC", "ttm_dps"); r.Then != "2.05 XTS" {
		t.Errorf("ttm_dps %+v", r)
	}
	if r := reviewRow(t, d, "TSTC", "safe_dividend"); r.Status != reviewGap || !strings.Contains(r.Then, "not recorded") {
		t.Errorf("safe_dividend %+v", r)
	}
	for _, n := range d.Names {
		for _, r := range n.Rows {
			if r.Item == "trigger" || r.Item == "add_below" {
				t.Errorf("a level without a block: %+v", r)
			}
		}
	}
	if d.Summary.Gaps == 0 {
		t.Errorf("summary %+v", d.Summary)
	}
}

func TestRunReviewExtensionRows(t *testing.T) {
	saved := reviewExtensions
	t.Cleanup(func() { reviewExtensions = saved })
	RegisterReviewExtension(func(e *Env, doc *ReviewDoc) error {
		doc.AddRow("TSTC", ReviewRow{Item: "received_dividends", Then: "3 planned", Now: "2 received", Status: reviewBehindPlan, Source: "portfolio/activity.yaml (test)"})
		return nil
	})
	e, out := reviewEnv(t)
	d := runReview(t, e, out, "--run", "2030-06-15")
	if r := reviewRow(t, d, "TSTC", "received_dividends"); r.Now != "2 received" {
		t.Fatalf("extension row %+v", r)
	}
	if d.Summary.DividendsBehindPlan != 2 {
		t.Errorf("summary counts the extension's row: %+v", d.Summary)
	}
}

func TestLevelsBlockStaysOutOfTheProse(t *testing.T) {
	e, _ := reviewEnv(t)
	out := run(t, e.data, "run", "section", "runs/2030-06-15/verdicts.md", "TSTD")
	if strings.Contains(out, "pb-levels") || strings.Contains(out, "score: 41") || !strings.Contains(out, "**PASS**") {
		t.Errorf("section:\n%s", out)
	}
	// Batch files: each part's block goes to the end of the joined file, as one block.
	p1 := "# Verdicts\n\n## TSTC — Test Co\n- Verdict: **BUY-WORTHY**\n\n```yaml pb-levels\n- ticker: TSTC\n  score: 80\n```\n"
	p2 := "# Verdicts\n\n## TSTD — Test Two\n- Verdict: **PASS**\n\n```yaml pb-levels\n- ticker: TSTD\n  score: 41\n```\n"
	j := joinParts([]string{"verdicts_part1.md", "verdicts_part2.md"}, []string{p1, p2}, nil)
	if strings.Count(j, "```yaml pb-levels") != 1 || !strings.HasSuffix(j, "- ticker: TSTC\n  score: 80\n- ticker: TSTD\n  score: 41\n```\n") {
		t.Errorf("joined:\n%s", j)
	}
	if _, blocks := cutLevels(j); len(blocks) != 1 {
		t.Errorf("blocks %v", blocks)
	}
	lv, err := parseLevels([]string{"- ticker: tstc\n  add_belw: 4\n"})
	if err == nil {
		t.Errorf("a misspelled key was accepted: %+v", lv)
	}
}

func TestReportBuildRecordsTheReviewBaseline(t *testing.T) {
	e, _ := reviewEnv(t)
	writeData(t, e.data, map[string]string{"watchlist.yaml": "items:\n- {ticker: TSTC, kind: stock}\n- {ticker: TSTD, kind: stock}\n"})
	p, err := e.writeReviewBaseline("2031-06-15")
	if err != nil || filepath.Base(p) != reviewBaselineFile {
		t.Fatalf("%s %v", p, err)
	}
	var b ReviewBaseline
	readYAMLFile(t, p, &b)
	if len(b.Names) != 2 || *b.Names[0].Price != 45 || b.Names[0].SafeDividend != "pass" || b.Names[0].Moat != "Wide" || *b.Names[0].TTMDPS != 2.2 {
		t.Fatalf("baseline %+v", b.Names)
	}
	if p, err := e.writeReviewBaseline("2020-01-01"); p != "" || err != nil {
		t.Fatalf("no run folder: %s %v", p, err)
	}
}
