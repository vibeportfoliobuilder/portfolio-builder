package pbcli

// implied_test.go - pb implied on made-up names (TSTC and friends, in XTS): the closed form, the FX
// conversion of the market cap, the gaps (negative FCF, a bank, a REIT without AFFO, a fund), the
// unset strategy keys and the scenario columns.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
)

// withHurdle activates the test packs with the two implied-growth keys (nil leaves one unset).
func withHurdle(t *testing.T, hurdle, terminal *float64) {
	t.Helper()
	s := packtest.Set()
	s.Strategy.HurdleReturnPct, s.Strategy.TerminalGrowthPct = hurdle, terminal
	pack.Use(s)
	t.Cleanup(packtest.Activate)
}

func writeData(t *testing.T, data string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(data, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const impliedFinancial = `currency: XTS
price_currency: XTS
identity: {name: Test Co, country: TL, sector: Consumer Staples, industry: Beverages}
price: {current: 50, market_cap: 1000}
ttm: {period: TTM, period_end: "2030-12-31", statements: {fcf: 60, net_debt: 200}}
years:
- {period: FY, fiscal_year: 2025, period_end: "2025-12-31", statements: {fcf: 30, net_debt: 250}}
- {period: FY, fiscal_year: 2026, period_end: "2026-12-31", statements: {fcf: 40, net_debt: 240}}
- {period: FY, fiscal_year: 2027, period_end: "2027-12-31", statements: {fcf: 45, net_debt: 230}}
- {period: FY, fiscal_year: 2028, period_end: "2028-12-31", statements: {fcf: 48, net_debt: 220}}
- {period: FY, fiscal_year: 2029, period_end: "2029-12-31", statements: {fcf: 51, net_debt: 210}}
- {period: FY, fiscal_year: 2030, period_end: "2030-12-31", statements: {fcf: 54, net_debt: 200}}
dividend_history: {currency: XTS, ttm_per_share: 2, yield: 4, cagr_5y: 6, cagr_10y: 5.5}
`

const impliedDerived = `as_of: "2031-01-10"
ticker: TSTC
price: 50
price_currency: XTS
yield_pct: 4
rules: {net_yield_pct: 3, safe_dividend: pass}
`

func impliedRun(t *testing.T, data string, args ...string) impliedDoc {
	t.Helper()
	var doc impliedDoc
	out := run(t, data, append([]string{"implied"}, args...)...)
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return doc
}

func rowOf(t *testing.T, o ImpliedOut, view, basis string) ImpliedRow {
	t.Helper()
	for _, r := range o.Rows {
		if r.View == view && r.Basis == basis {
			return r
		}
	}
	t.Fatalf("%s: no %s/%s row in %+v", o.Ticker, view, basis, o.Rows)
	return ImpliedRow{}
}

func closeTo(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestImpliedClosedForm(t *testing.T) {
	if g := impliedGrowth(10, 4); !closeTo(g, 5.769, 0.0005) {
		t.Fatalf("r=10, y=4: g %g, want 5.769", g)
	}
	// A yield above the hurdle implies shrinking: an answer, not a gap.
	if g := impliedGrowth(6, 8); g >= 0 {
		t.Fatalf("r=6, y=8: g %g, want negative", g)
	}
	// Two-stage: an EV worth exactly a perpetuity at the terminal rate implies that rate for years 1-10.
	ev := 100 * 1.03 / (0.09 - 0.03)
	g, gap := twoStageGrowth(100, ev, 3, 9)
	if g == nil || !closeTo(*g, 3, 0.01) || gap != "" {
		t.Fatalf("two-stage %v %q", g, gap)
	}
	if g, gap := twoStageGrowth(100, ev, 9, 9); g != nil || !strings.Contains(gap, "not above terminal_growth_pct") {
		t.Fatalf("r = gT: %v %q", g, gap)
	}
}

func TestImpliedDividendAndFCFViews(t *testing.T) {
	withHurdle(t, ptr(10), ptr(2))
	data := t.TempDir()
	writeData(t, data, map[string]string{"stocks/TSTC/financial_data.yaml": impliedFinancial, "stocks/TSTC/derived.yaml": impliedDerived})
	doc := impliedRun(t, data, "TSTC")
	if len(doc.Grid) != 3 || doc.Grid[0] != 8 || doc.Grid[2] != 12 || len(doc.Unset) != 0 {
		t.Fatalf("grid %v unset %v", doc.Grid, doc.Unset)
	}
	o := doc.Names[0]
	gross := rowOf(t, o, "dividend", "gross_yield")
	if gross.Source != "derived.yaml yield_pct" || gross.At[1].HurdlePct != 10 || *gross.At[1].GrowthPct != 5.77 {
		t.Fatalf("gross %+v", gross)
	}
	if net := rowOf(t, o, "dividend", "net_yield"); *net.At[1].GrowthPct != 6.8 { // (10-3)/1.03
		t.Fatalf("net %+v", net)
	}
	// EV = 1000 + 200; TTM FCF 60 → y = 5%, g = 5 / 1.05.
	if o.Inputs["ev"].Value != 1200 || o.Inputs["net_debt"].Source != "financial_data.yaml ttm.statements.net_debt" {
		t.Fatalf("inputs %+v %+v", o.Inputs["ev"], o.Inputs["net_debt"])
	}
	ttm := rowOf(t, o, "fcf", "fcf_ttm")
	if *ttm.YieldPct != 5 || *ttm.At[1].GrowthPct != 4.76 {
		t.Fatalf("fcf ttm %+v", ttm)
	}
	// The mean of the last three years: (48 + 51 + 54) / 3 = 51.
	avg := rowOf(t, o, "fcf", "fcf_avg_3y")
	if o.Inputs["fcf_avg_3y"].Value != 51 || !strings.Contains(avg.Source, "fiscal_year=2028,2029,2030") {
		t.Fatalf("fcf avg %+v %+v", avg, o.Inputs["fcf_avg_3y"])
	}
	ts := rowOf(t, o, "two_stage", "fcf_ttm")
	if *ts.TerminalGrowthPct != 2 || len(ts.At) != 3 || ts.At[1].GrowthPct == nil {
		t.Fatalf("two-stage %+v", ts)
	}
	// History: the dividend CAGRs and the FCF CAGR from years[] (FY2025 → FY2030).
	if o.History["dividend_cagr_5y_pct"].Value != 6 || !strings.Contains(o.History["fcf_cagr_pct"].Source, "fcf FY2030 / fcf FY2025") {
		t.Fatalf("history %+v", o.History)
	}
	md := run(t, data, "implied", "TSTC", "--md")
	for _, want := range []string{"not a fair value", "| dividend | gross_yield | 4.00 | 3.85 | 5.77 | 7.69 | derived.yaml yield_pct |", "g at 12%"} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in\n%s", want, md)
		}
	}
}

func TestImpliedConvertsTheMarketCap(t *testing.T) {
	withHurdle(t, ptr(10), nil)
	data := t.TempDir()
	fin := strings.Replace(strings.Replace(impliedFinancial, "currency: XTS\nprice_currency: XTS", "currency: EUR\nprice_currency: USD", 1), "dividend_history: {currency: XTS", "dividend_history: {currency: USD", 1)
	writeData(t, data, map[string]string{
		"stocks/TSTC/financial_data.yaml": fin, "stocks/TSTC/derived.yaml": impliedDerived,
		"macro.yaml": "fx:\n- {pair: USD/XTS, rate: 2}\n- {pair: EUR/XTS, rate: 4}\n",
	})
	o := impliedRun(t, data, "TSTC").Names[0]
	// 1000 USD = 500 EUR; EV = 500 + 200.
	if c := o.Inputs["market_cap_converted"]; c == nil || c.Value != 500 || c.Currency != "EUR" || !strings.Contains(c.Source, "USD/XTS 2 and EUR/XTS 4") {
		t.Fatalf("converted %+v", c)
	}
	if o.Inputs["ev"].Value != 700 {
		t.Fatalf("ev %+v", o.Inputs["ev"])
	}
	// Without the rate the FCF view is a gap and the dividend view stands.
	writeData(t, data, map[string]string{"macro.yaml": "fx:\n- {pair: USD/XTS, rate: 2}\n"})
	o = impliedRun(t, data, "TSTC").Names[0]
	if r := rowOf(t, o, "fcf", "fcf"); !strings.Contains(r.Gap, "or EUR/XTS rate") {
		t.Fatalf("no rate %+v", r)
	}
	if r := rowOf(t, o, "dividend", "gross_yield"); r.Gap != "" {
		t.Fatalf("dividend %+v", r)
	}
}

func TestImpliedGaps(t *testing.T) {
	withHurdle(t, ptr(9), ptr(2))
	data := t.TempDir()
	neg := strings.Replace(impliedFinancial, "statements: {fcf: 60, net_debt: 200}", "statements: {fcf: -20, net_debt: 200}", 1)
	bank := strings.Replace(impliedFinancial, "sector: Consumer Staples, industry: Beverages", "sector: Financials, industry: Banks - Regional", 1)
	reit := strings.Replace(impliedFinancial, "sector: Consumer Staples, industry: Beverages", "sector: Real Estate, industry: REIT - Retail", 1)
	writeData(t, data, map[string]string{
		"stocks/TSTN/financial_data.yaml": neg,
		"stocks/TSTK/financial_data.yaml": bank,
		"stocks/TSTR/financial_data.yaml": reit,
		"stocks/TSTA/financial_data.yaml": strings.Replace(reit, "currency: XTS\nprice_currency: XTS", "currency: USD\nprice_currency: USD", 1),
		"stocks/TSTA/edgar.yaml":          "ffo:\n- {period_end: \"2030-12-31\", ffo_millions: 70, affo_millions: 66}\n- {period_end: \"2029-12-31\", ffo_millions: 64, affo_millions: 60}\n- {period_end: \"2028-12-31\", ffo_millions: 60, affo_millions: 54}\n",
		"etfs/TSTF/financial_data.yaml":   "price: {current: 20}\n",
	})
	doc := impliedRun(t, data, "TSTN", "TSTK", "TSTR", "TSTA", "TSTF")
	by := map[string]ImpliedOut{}
	for _, o := range doc.Names {
		by[o.Ticker] = o
	}
	if r := rowOf(t, by["TSTN"], "fcf", "fcf_ttm"); !strings.Contains(r.Gap, "not positive") || len(r.At) != 0 {
		t.Fatalf("negative FCF %+v", r)
	}
	if r := rowOf(t, by["TSTN"], "two_stage", "fcf_ttm"); r.Gap == "" {
		t.Fatalf("negative FCF two-stage %+v", r)
	}
	if r := rowOf(t, by["TSTN"], "fcf", "fcf_avg_3y"); r.Gap != "" {
		t.Fatalf("the 3-year basis is still positive: %+v", r)
	}
	if r := rowOf(t, by["TSTK"], "fcf", "fcf"); !strings.Contains(r.Gap, "bank, insurer or BDC") {
		t.Fatalf("bank %+v", r)
	}
	if r := rowOf(t, by["TSTK"], "dividend", "gross_yield"); r.Gap != "" || r.Source != "financial_data.yaml dividend_history.yield" {
		t.Fatalf("bank dividend %+v", r)
	}
	if r := rowOf(t, by["TSTR"], "fcf", "affo"); !strings.Contains(r.Gap, "needs AFFO") {
		t.Fatalf("REIT without AFFO %+v", r)
	}
	a := rowOf(t, by["TSTA"], "fcf", "affo_latest")
	if a.Source != "edgar.yaml ffo[period_end=2030-12-31].affo_millions / EV" || *a.YieldPct != 5.5 { // 66 / 1200
		t.Fatalf("REIT AFFO %+v", a)
	}
	if by["TSTA"].Inputs["affo_avg_3y"].Value != 60 {
		t.Fatalf("REIT AFFO mean %+v", by["TSTA"].Inputs)
	}
	if f := by["TSTF"]; f.Kind != kindETF || !strings.Contains(f.Note, "not applicable (fund)") || len(f.Rows) != 0 {
		t.Fatalf("fund %+v", f)
	}
}

func TestImpliedUnsetKeysAndScenarios(t *testing.T) {
	withHurdle(t, nil, nil)
	data := t.TempDir()
	writeData(t, data, map[string]string{
		"stocks/TSTC/financial_data.yaml": impliedFinancial, "stocks/TSTC/derived.yaml": impliedDerived,
		"scenario_inputs.yaml": "names:\n- ticker: TSTC\n  cases:\n    bull: {div_growth: 7, price_cagr: 6}\n    base: {div_growth: 5, price_cagr: 4}\n    bear: {div_growth: 1, price_cagr: -1}\n",
	})
	sc := filepath.Join(data, "scenario_inputs.yaml")
	doc := impliedRun(t, data, "TSTC", "--scenarios", sc)
	o := doc.Names[0]
	if len(o.Rows) != 0 || len(doc.Grid) != 0 || strings.Join(doc.Unset, ",") != "hurdle_return_pct,terminal_growth_pct" {
		t.Fatalf("unset: rows %+v grid %v unset %v", o.Rows, doc.Grid, doc.Unset)
	}
	if o.Inputs["gross_yield_pct"] == nil || o.History["dividend_cagr_10y_pct"] == nil {
		t.Fatalf("inputs and history still print: %+v %+v", o.Inputs, o.History)
	}
	if v := o.History["scenario_base_div_growth_pct"]; v == nil || v.Value != 5 || v.Source != "scenario_inputs.yaml names[ticker=TSTC].cases.base.div_growth" {
		t.Fatalf("base %+v", v)
	}
	if o.History["scenario_bull_div_growth_pct"].Value != 7 || o.History["scenario_bear_div_growth_pct"].Value != 1 {
		t.Fatalf("bull/bear %+v", o.History)
	}
	md := run(t, data, "implied", "TSTC", "--scenarios", sc, "--md")
	for _, want := range []string{"hurdle_return_pct: not set in your strategy", "no implied rows", "scenario_base_div_growth_pct: 5"} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in\n%s", want, md)
		}
	}
	// Only the terminal key unset: the perpetual rows, no two-stage.
	withHurdle(t, ptr(10), nil)
	doc = impliedRun(t, data, "TSTC")
	for _, r := range doc.Names[0].Rows {
		if r.View == "two_stage" {
			t.Fatalf("two-stage row with terminal_growth_pct unset: %+v", r)
		}
	}
	if strings.Join(doc.Unset, ",") != "terminal_growth_pct" {
		t.Fatalf("unset %v", doc.Unset)
	}
}

func TestPacksListsTheImpliedGrowthKeysUnset(t *testing.T) {
	withHurdle(t, nil, ptr(2))
	out := run(t, t.TempDir(), "packs", "--brief")
	var v struct {
		Unset []string `json:"strategy_unset"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(v.Unset, ","), "hurdle_return_pct") || strings.Contains(strings.Join(v.Unset, ","), "terminal_growth_pct") {
		t.Errorf("strategy_unset %v", v.Unset)
	}
}
