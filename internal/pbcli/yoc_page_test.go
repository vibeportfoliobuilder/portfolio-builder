package pbcli

// yoc_page_test.go - the Screen and Watchlist pages' yield on cost per name (nameYoC in the report
// template's <pb-model> block) run in node: one payment shows pb's own figures, DCA equals pb portfolio
// check's year-5 and year-10 yield on all money for the name as a one-line mix. Skipped without node.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
)

type pageYoC struct {
	Y5  *float64 `json:"y5"`
	Y10 *float64 `json:"y10"`
	Why string   `json:"why"`
	Tip string   `json:"tip"`
}

func TestThePageYoCPerName(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	var doc ScreenDoc
	if err := yaml.Unmarshal([]byte(screenYoCDoc), &doc); err != nil {
		t.Fatal(err)
	}
	fillScreenYoC(&doc)
	// The payers are US companies here (Testland keeps 25% of a US dividend), so withholding counts.
	for i := range doc.Stocks {
		doc.Stocks[i].Withholding = &rules.Withholding{Country: "US", RatePct: 25}
	}
	// A Watchlist name whose derived.yaml carries yoc_path, one without, and a fund.
	g5, g10 := 6.0, 8.0
	net := 3.0
	path := nameYoCPath(&net, map[string]*float64{"5y": &g5, "10y": &g10})
	names := []map[string]any{
		{"ticker": "TSTW", "kind": "stock", "currency": "XTS", "derived": map[string]any{"yield_pct": 4.0, "dividend_currency": "XTS",
			"rules": map[string]any{"withholding": map[string]any{"country": "US", "rate_pct": 25.0}}, "yoc_path": path}},
		{"ticker": "TSTX", "kind": "stock", "currency": "XTS", "derived": map[string]any{"yield_pct": 2.0}},
		{"ticker": "TSTF", "kind": "etf", "currency": "XTS"},
	}
	base := map[string]float64{"TSTY": 2.5} // Yieldco's scenario base case; the rest use price_growth_pct
	in, _ := json.Marshal(map[string]any{"stocks": doc.Stocks, "funds": doc.Funds, "names": names, "base": base})
	pk, _ := json.Marshal(pack.Active())
	script := "var D = {pack: " + string(pk) + "};\n" + modelBlock(t) + `
var IN = ` + string(in) + `;
var out = {};
["one", "dca"].forEach(function (m) {
  out[m] = { stocks: IN.stocks.map(function (r) { return nameYoC(screenYoCIn(r, IN.base), m); }),
    funds: IN.funds.map(function (r) { return nameYoC(fundYoCIn(r), m); }),
    names: IN.names.map(function (n) { return nameYoC(wlYoCIn(n, IN.base), m); }) };
});
process.stdout.write(JSON.stringify(out));
`
	f := filepath.Join(t.TempDir(), "yoc.js")
	if err := os.WriteFile(f, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command(node, f).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, b)
	}
	var js map[string]struct{ Stocks, Funds, Names []pageYoC }
	if err := json.Unmarshal(b, &js); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	one, dca := js["one"], js["dca"]
	val := func(p *float64) float64 {
		if p == nil {
			return -1
		}
		return *p
	}
	// One payment: the screen.yaml figures (golden: the grower and the high yielder), and yoc_path.
	for i, w := range [][2]float64{{1.69, 2.61}, {7.21, 7.49}} {
		if got := one.Stocks[i]; val(got.Y5) != w[0] || val(got.Y10) != w[1] || got.Tip == "" {
			t.Errorf("one payment %s: %+v", doc.Stocks[i].Ticker, got)
		}
	}
	if got := one.Names[0]; val(got.Y5) != path.YearsPct[4] || val(got.Y10) != path.YearsPct[9] {
		t.Errorf("Watchlist is not yoc_path: %+v vs %v", got, path.YearsPct)
	}
	for _, m := range []struct {
		name string
		v    struct{ Stocks, Funds, Names []pageYoC }
	}{{"one", one}, {"dca", dca}} {
		if m.v.Stocks[2].Why == "" || m.v.Stocks[2].Y5 != nil {
			t.Errorf("%s: no growth figure shows a number: %+v", m.name, m.v.Stocks[2])
		}
		if m.v.Funds[0].Why != fundYoCNA || m.v.Names[2].Why == "" || m.v.Names[1].Why == "" {
			t.Errorf("%s: fund or underived name: %+v %+v %+v", m.name, m.v.Funds[0], m.v.Names[2], m.v.Names[1])
		}
	}
	// DCA: each name alone as a one-line mix in pb portfolio check.
	st := pack.Active().Strategy
	check := func(yield, growth, pg float64) (float64, float64) {
		a := rules.Allocation{Currency: "XTS", StartAmount: *st.StartAmount, Monthly: *st.Monthly, Years: 10, StartYear: 2031,
			Lines: []rules.Line{{Ticker: "ONE", Kind: rules.KindStock, WeightPct: 100, YieldPct: &yield, DividendGrowthPct: &growth, PriceGrowthPct: &pg,
				Country: "US", DividendCurrency: "XTS", TradingCurrency: "XTS", Group: "Grower"}}}
		r := rules.CheckPortfolio(a, fixedFX)
		if len(r.Path) < 10 || r.Lines[0].WithholdingPct != 25 {
			t.Fatalf("check: %d years, withholding %v", len(r.Path), r.Lines[0].WithholdingPct)
		}
		return r.Path[4].YoCPct, r.Path[9].YoCPct
	}
	cases := []struct {
		got          pageYoC
		yield, g, pg float64
	}{
		{dca.Stocks[0], *doc.Stocks[0].YieldPct, *doc.Stocks[0].YoC.GrowthPct, *st.PriceGrowthPct},
		{dca.Stocks[1], *doc.Stocks[1].YieldPct, *doc.Stocks[1].YoC.GrowthPct, 2.5},
		{dca.Names[0], 4, path.GrowthPct, *st.PriceGrowthPct},
	}
	for i, c := range cases {
		w5, w10 := check(c.yield, c.g, c.pg)
		near(t, "dca year 5", val(c.got.Y5), w5, 0.01)
		near(t, "dca year 10", val(c.got.Y10), w10, 0.01)
		if c.got.Tip == "" {
			t.Errorf("case %d: no assumptions in the tooltip", i)
		}
	}
	// Golden DCA rows (made-up inputs): later money buys at higher prices, so both sit below their
	// one-payment figures (1.69 / 2.61 and 7.21 / 7.49).
	for i, w := range [][2]float64{{1.4476, 2.1142}, {6.6467, 7.4376}} {
		near(t, "dca golden year 5", val(dca.Stocks[i].Y5), w[0], 0.0005)
		near(t, "dca golden year 10", val(dca.Stocks[i].Y10), w[1], 0.0005)
	}
}

// The DCA price growth of a name is its scenario's base price_cagr: scenario_inputs.yaml, else its batch files.
func TestReportScenarioBase(t *testing.T) {
	data := t.TempDir()
	e := &env{data: data}
	if got := e.scenarioBase("2031-01-02"); got != nil {
		t.Errorf("no file: %v", got)
	}
	dir := filepath.Join(data, "runs", "2031-01-02")
	write(t, filepath.Join(dir, "scenario_inputs_part1.yaml"), "names:\n  - ticker: tsta\n    cases:\n      base: {div_growth: 4, price_cagr: 5.5}\n      bear: {div_growth: 0, price_cagr: -2}\n")
	write(t, filepath.Join(dir, "scenario_inputs_part2.yaml"), "names:\n  - ticker: TSTB\n    cases:\n      bull: {div_growth: 4, price_cagr: 9}\n")
	if got := e.scenarioBase("2031-01-02"); len(got) != 1 || got["TSTA"] != 5.5 {
		t.Errorf("parts: %v", got)
	}
	write(t, filepath.Join(dir, "scenario_inputs.yaml"), "names:\n  - ticker: TSTB\n    cases:\n      base: {div_growth: 4, price_cagr: 3}\n")
	if got := e.scenarioBase("2031-01-02"); len(got) != 1 || got["TSTB"] != 3 {
		t.Errorf("joined file: %v", got)
	}
}
