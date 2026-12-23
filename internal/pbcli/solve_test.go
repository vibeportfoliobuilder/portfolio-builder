package pbcli

// solve_test.go - pb portfolio solve end to end: inputs with targets, the solved allocation that
// pb portfolio check reads and passes, a line's yield source and gap, and an infeasible mix's
// conflicting limits in Markdown.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
)

const solveStrategy = `weight_cap_pct: 10
etf_min_pct: 20
etf_max_pct: 60
income_cap_pct: 15
etf_income_cap_pct: 30
price_growth_pct: 5
income_groups:
  high_tax: {min_withholding_pct: 30, max_pct: 30}
`

const solveInputsYAML = `goal: net_yield
min_pct: 2
lines:
  - {ticker: TSTA, kind: stock, target_pct: 10, yield_pct: 6, withholding_pct: 30, price_growth_pct: 3, dividend_currency: XTS}
  - {ticker: TSTB, kind: stock, target_pct: 10, yield_pct: 5, withholding_pct: 15, price_growth_pct: 4, dividend_currency: XTS}
  - {ticker: TSTC, kind: stock, weight_pct: 12, yield_pct: 4, withholding_pct: 0, price_growth_pct: 6, dividend_currency: XTS}
  - {ticker: TSTD, kind: stock, target_pct: 8, withholding_pct: 0, price_growth_pct: 8, dividend_currency: XTS}
  - {ticker: TSTE, kind: stock, min_pct: 3, max_pct: 6, withholding_pct: 0, price_growth_pct: 9, dividend_currency: XTS}
  - {ticker: TETA, kind: etf_dist, target_pct: 30, yield_pct: 8, withholding_pct: 0, price_growth_pct: 2, dividend_currency: XTS, trading_currency: XTS}
  - {ticker: TETB, kind: etf_dist, target_pct: 25, yield_pct: 3, withholding_pct: 0, price_growth_pct: 7, dividend_currency: XTS, trading_currency: XTS}
`

func TestPortfolioSolveWritesAnAllocationTheCheckPasses(t *testing.T) {
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	writeFile(t, filepath.Join(data, "profile", "strategy.yaml"), solveStrategy)
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "derived.yaml"), "ticker: TSTD\nyield_pct: 3.5\ncountry: ZZ\n")
	in := filepath.Join(data, "solve_mix.yaml")
	writeFile(t, in, solveInputsYAML)
	alloc := filepath.Join(data, "allocation_mix.yaml")
	var doc struct {
		Solve rules.SolveResult `json:"solve"`
		Check []rules.Rule      `json:"check"`
	}
	if err := json.Unmarshal([]byte(run(t, data, "portfolio", "solve", in, "--out", alloc)), &doc); err != nil {
		t.Fatal(err)
	}
	r := doc.Solve
	if r.Status != "optimal" || r.DeviationPct == nil {
		t.Fatalf("%+v", r)
	}
	src := map[string]string{}
	var sum float64
	for _, l := range r.Lines {
		src[l.Ticker] = l.YieldSource
		sum += l.WeightPct
		if l.Kind == rules.KindStock && l.WeightPct > 10 {
			t.Errorf("%s %v over the weight cap", l.Ticker, l.WeightPct)
		}
	}
	if sum < 99.999 || sum > 100.001 {
		t.Errorf("weights add to %v", sum)
	}
	if src["TSTD"] != "data/stocks/TSTD/derived.yaml: yield_pct" || src["TSTE"] != unavailable || src["TSTA"] != "the inputs: yield_pct" {
		t.Errorf("sources %v", src)
	}
	for _, x := range doc.Check {
		if x.Status == rules.Fail {
			t.Errorf("check on the answer fails %s: %s", x.Name, x.Detail)
		}
	}
	// The written allocation is what pb portfolio check reads; it passes the same rules.
	var c rules.Report
	if err := json.Unmarshal([]byte(run(t, data, "portfolio", "check", alloc, "--out", filepath.Join(data, "check.yaml"))), &c); err != nil {
		t.Fatal(err)
	}
	for _, x := range c.Rules {
		if x.Status == rules.Fail {
			t.Errorf("pb portfolio check fails %s: %s", x.Name, x.Detail)
		}
	}
	md := run(t, data, "portfolio", "solve", in, "--md")
	for _, want := range []string{"## Portfolio solve: optimal", "Limits held:", "weight_cap_pct", "binding", "pb portfolio check on the answer:", "Not held by the solve:", unavailable} {
		if !strings.Contains(md, want) {
			t.Errorf("--md lacks %q:\n%s", want, md)
		}
	}
}

func TestPortfolioSolveNamesTheConflictingLimits(t *testing.T) {
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	writeFile(t, filepath.Join(data, "profile", "strategy.yaml"), "etf_min_pct: 20\netf_max_pct: 60\n")
	in := filepath.Join(data, "solve_mix.yaml")
	writeFile(t, in, "lines:\n  - {ticker: TSTA, kind: stock, yield_pct: 4}\n  - {ticker: TETA, kind: etf_dist, min_pct: 35, yield_pct: 3}\n  - {ticker: TETB, kind: etf_dist, min_pct: 35, yield_pct: 3}\n")
	md := run(t, data, "portfolio", "solve", in, "--md", "--out", filepath.Join(data, "allocation_mix.yaml"))
	for _, want := range []string{"## Portfolio solve: infeasible", "cannot all hold", "| etf_share | etf_max_pct | 60 | 70.00 |", "lines.TETA.min_pct | 35 | 25.00"} {
		if !strings.Contains(md, want) {
			t.Errorf("--md lacks %q:\n%s", want, md)
		}
	}
	if _, err := os.Stat(filepath.Join(data, "allocation_mix.yaml")); err == nil || strings.Contains(md, "Wrote") {
		t.Error("an infeasible solve wrote an allocation")
	}
}

func TestPortfolioSolveWritesOnlyTheStatedFields(t *testing.T) {
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	writeFile(t, filepath.Join(data, "profile", "strategy.yaml"), "etf_min_pct: 20\netf_max_pct: 60\n")
	writeFile(t, filepath.Join(data, "stocks", "TSTA", "derived.yaml"), "ticker: TSTA\nyield_pct: 3.5\ncountry: ZZ\ndividend_currency: XTS\n")
	in := filepath.Join(data, "solve_mix.yaml")
	writeFile(t, in, "lines:\n  - {ticker: TSTA, kind: stock, target_pct: 70}\n  - {ticker: TETA, kind: etf_dist, target_pct: 30, yield_pct: 3}\n")
	alloc := filepath.Join(data, "allocation_mix.yaml")
	run(t, data, "portfolio", "solve", in, "--out", alloc)
	var a rules.Allocation
	readYAMLFile(t, alloc, &a)
	if len(a.Lines) != 2 || a.Lines[0].WeightPct != 70 || a.Lines[0].YieldPct != nil || a.Lines[0].DividendCurrency != "" || a.Lines[1].WeightPct != 30 {
		t.Errorf("%+v", a.Lines)
	}
}
