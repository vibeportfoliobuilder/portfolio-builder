package pbcli

// facts_judge_test.go - the gate tests over several sources: one source and one currency per test, the
// newest year only, DISPUTED when another source would change the result, NOT APPLICABLE for a bank,
// and a 0 that a source stores for a figure it lacks is missing data.

import (
	"fmt"
	"strings"
	"testing"
)

const profitable, cashDebt, cagr3, rule40 = "gate1_profitable", "gate1_cash_vs_debt", "gate1_revenue_cagr_3y_pct", "gate2_rule_of_40"

func resultOf(d factsDoc, k string) string { return d.Gates[k].Result }

func grow(extra string) func(int) string {
	return func(i int) string { return fmt.Sprintf("revenue: %d, %s", 100+10*i, extra) }
}

func TestATestTakesTheFirstSourceThatHasAllItsLines(t *testing.T) {
	// The connector has the revenue and a cash flow but no operating income: the SEC's own lines decide.
	d, md := mergedFactsOf(t, map[string]string{
		"broker.yaml":         connectorFile("millions", "XTS", years4(grow("fcf: 20"))...),
		"edgar_facts.yaml":    secFile("XTS", years4(grow("op_income: 25, fcf: 21, cash: 1, total_debt: 60"))...),
		"financial_data.yaml": vendorFile("XTS", years4(grow("cash_and_st_inv: 90, total_debt: 62"))...),
	})
	p := d.Gates[profitable]
	if p.Result != resultPass || p.Passed == nil || !*p.Passed || !strings.HasPrefix(p.Source, "edgar_facts.yaml annual[period_end=2029-12-31]") || p.Currency != "XTS" {
		t.Errorf("profitable %+v", p)
	}
	// Cash with its short-term investments, against the same source's debt.
	if c := d.Gates[cashDebt]; c.Result != resultPass || !strings.HasPrefix(c.Source, "financial_data.yaml years[fiscal_year=2029]") {
		t.Errorf("cash %+v", c)
	}
	if g := d.Gates["gate1_tests"]; *g.Value != 3 || g.Parts["known"] != 3 {
		t.Errorf("tests %+v", g)
	}
	if !strings.Contains(md, "- gate1_tests: 3 passed of 3 known") {
		t.Errorf("md\n%s", md)
	}
}

func TestAnotherSourceThatChangesTheResultIsADispute(t *testing.T) {
	files := map[string]string{
		"edgar_facts.yaml":    secFile("XTS", years4(grow("op_income: 25, fcf: -8, total_debt: 95"))...),
		"financial_data.yaml": vendorFile("XTS", years4(grow("op_income: 26, fcf: 30, cash_and_st_inv: 90, total_debt: 62"))...),
	}
	d, md := mergedFactsOf(t, files)
	for _, k := range []string{profitable, cashDebt} {
		g := d.Gates[k]
		if g.Result != resultDisputed || g.Passed != nil || !strings.Contains(g.Note, "another source changes the result") {
			t.Errorf("%s %+v", k, g)
		}
	}
	if n := d.Gates[cashDebt].Note; !strings.Contains(n, "edgar_facts.yaml annual[period_end=2029-12-31]") || !strings.Contains(n, "total_debt: 95") {
		t.Errorf("the other figure is not named: %q", n)
	}
	if g := d.Gates["gate1_tests"]; *g.Value != 1 || g.Parts["known"] != 1 || g.Parts["disputed"] != 2 {
		t.Errorf("tests %+v", g)
	}
	if !strings.Contains(md, "- gate1_profitable: DISPUTED [fcf > 0 and op_margin_pct > 0]") || !strings.Contains(md, "1 passed of 1 known") || !strings.Contains(md, "2 disputed") {
		t.Errorf("md\n%s", md)
	}
	// The connector's cash flow alone (no operating income there) is enough to dispute.
	files["edgar_facts.yaml"] = secFile("XTS", years4(grow("op_income: 25, fcf: 28"))...)
	files["broker.yaml"] = connectorFile("millions", "XTS", years4(grow("fcf: -3"))...)
	if d, _ := mergedFactsOf(t, files); resultOf(d, profitable) != resultDisputed || resultOf(d, cashDebt) != resultPass {
		t.Errorf("%+v", d.Gates)
	}
	// A different figure that gives the same result is no dispute.
	files["broker.yaml"] = connectorFile("millions", "XTS", years4(grow("fcf: 3"))...)
	if d, _ := mergedFactsOf(t, files); resultOf(d, profitable) != resultPass {
		t.Errorf("%+v", d.Gates[profitable])
	}
}

func TestAnotherCurrencyDisputesNothing(t *testing.T) {
	d, _ := mergedFactsOf(t, map[string]string{
		"edgar_facts.yaml":    secFile("USD", years4(grow("op_income: 25, fcf: -8"))...),
		"financial_data.yaml": vendorFile("XTS", years4(grow("op_income: 26, fcf: 30"))...),
	})
	if g := d.Gates[profitable]; g.Result != resultFail || g.Currency != "USD" {
		t.Errorf("%+v", g)
	}
}

func TestABankHasNoFreeCashFlowTest(t *testing.T) {
	files := map[string]string{
		"financial_data.yaml": vendorFile("XTS", years4(grow("op_income: 26, fcf: -300, cash_and_st_inv: 90, total_debt: 62"))...),
		"derived.yaml":        "ticker: TSTX\nrules: {financial: true}\n",
	}
	d, md := mergedFactsOf(t, files)
	for _, k := range []string{profitable, cashDebt, rule40} {
		if g := d.Gates[k]; g.Result != resultNA || g.Passed != nil || g.Value != nil {
			t.Errorf("%s %+v", k, g)
		}
	}
	if resultOf(d, cagr3) != resultPass {
		t.Errorf("revenue growth still counts: %+v", d.Gates[cagr3])
	}
	if g := d.Gates["gate1_tests"]; *g.Value != 1 || g.Parts["known"] != 1 || g.Parts["not_applicable"] != 2 {
		t.Errorf("tests %+v", g)
	}
	if !strings.Contains(md, "- gate1_cash_vs_debt: NOT APPLICABLE") {
		t.Errorf("md\n%s", md)
	}
	// A card network or an exchange is no bank: its rules say financial: false.
	files["derived.yaml"] = "ticker: TSTX\nrules: {financial: false}\n"
	if d, _ := mergedFactsOf(t, files); resultOf(d, profitable) != resultFail || resultOf(d, cashDebt) != resultPass {
		t.Errorf("%+v", d.Gates)
	}
}

func TestAStoredZeroIsMissing(t *testing.T) {
	d, md := mergedFactsOf(t, map[string]string{
		"financial_data.yaml": vendorFile("XTS", years4(grow("op_income: 26, fcf: 0, cash_and_st_inv: 90, total_debt: 0"))...),
	})
	if y := d.Years[3]; y.Debt != nil || y.FCF != nil || y.FCFMarginPc != nil {
		t.Errorf("%+v", y)
	}
	for _, k := range []string{profitable, cashDebt, rule40} {
		if g := d.Gates[k]; g.Result != unavailable || g.Passed != nil {
			t.Errorf("%s %+v", k, g)
		}
	}
	if !strings.Contains(md, "FY2029 total_debt is stored as 0 in financial_data.yaml years[fiscal_year=2029].statements: treated as missing") {
		t.Errorf("md\n%s", md)
	}
	// Another source with the figure answers.
	d, _ = mergedFactsOf(t, map[string]string{
		"financial_data.yaml": vendorFile("XTS", years4(grow("op_income: 26, fcf: 0, cash_and_st_inv: 90, total_debt: 0"))...),
		"broker.yaml":         connectorFile("millions", "XTS", years4(grow("op_income: 26, fcf: 12, cash: 91, total_debt: 200"))...),
	})
	if resultOf(d, profitable) != resultPass || resultOf(d, cashDebt) != resultFail {
		t.Errorf("%+v", d.Gates)
	}
}

// Figures of an older year never stand for the newest one.
func TestAnOlderYearIsNoPass(t *testing.T) {
	d, _ := mergedFactsOf(t, map[string]string{
		"broker.yaml": connectorFile("millions", "XTS", append(years4(grow("fcf: 20")), yearRow{fy: 2030, fields: "revenue: 150, fcf: 30"})...),
		"financial_data.yaml": vendorFile("XTS", append([]yearRow{{fy: 2025, fields: "revenue: 90"}},
			years4(grow("op_income: 26, fcf: 20, cash_and_st_inv: 90, total_debt: 62"))...)...),
	}, "--years", "4")
	for _, k := range []string{profitable, cashDebt} {
		if g := d.Gates[k]; g.Result != unavailable || !strings.Contains(g.Note, "FY2030") {
			t.Errorf("%s %+v", k, g)
		}
	}
	if g := d.Gates[cagr3]; g.Result != resultPass || g.Parts["revenue_fy2030"] != 150 {
		t.Errorf("%+v", g)
	}
}

// Three years where four are needed is a data gap that merged_from names, unless another source has the fourth.
func TestTooFewYearsStillNeedsALook(t *testing.T) {
	ys := years4(grow("fcf: 10"))
	short, _ := mergedFactsOf(t, map[string]string{"edgar_facts.yaml": secFile("XTS", ys[1:]...)})
	if want := "only 3 years from edgar_facts.yaml"; short.MergedFrom == nil || !strings.HasPrefix(short.MergedFrom.NeedsLook, want) {
		t.Fatalf("merged_from = %+v, want needs_look %q", short.MergedFrom, want)
	}
	full, _ := mergedFactsOf(t, map[string]string{"edgar_facts.yaml": secFile("XTS", ys[1:]...), "financial_data.yaml": vendorFile("XTS", ys[0])}, "--years", "4")
	if full.MergedFrom == nil || full.MergedFrom.NeedsLook != "" {
		t.Fatalf("four years from two sources: merged_from = %+v", full.MergedFrom)
	}
}

func TestTheSECsCashAloneSaysWhyItIsNotTested(t *testing.T) {
	d, _ := mergedFactsOf(t, map[string]string{"edgar_facts.yaml": secFile("XTS", years4(grow("fcf: 10, cash: 5, total_debt: 9"))...)})
	g := d.Gates["gate1_cash_vs_debt"]
	if g.Result != unavailable || !strings.Contains(g.Note, "without short-term investments") {
		t.Fatalf("gate = %+v", g)
	}
}

// Operating cash flow less capex that comes to exactly 0 is a figure; only a stored 0 is a gap.
func TestAFreeCashFlowComputedAsZeroCounts(t *testing.T) {
	d, _ := mergedFactsOf(t, map[string]string{"edgar_facts.yaml": secFile("XTS", years4(grow("op_income: 5, ocf: 10, capex: 10"))...)})
	if y := d.Years[len(d.Years)-1]; y.FCF == nil || *y.FCF != 0 || y.FCFMarginPc == nil {
		t.Fatalf("fcf = %v, margin %v; notes %v", y.FCF, y.FCFMarginPc, d.Notes)
	}
	if got := resultOf(d, "gate1_profitable"); got != resultFail {
		t.Fatalf("profitable = %s, want FAIL: 0 is not above 0", got)
	}
}
