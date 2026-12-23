package pbcli

// scenario_fund_test.go - pb scenario for a fund (the listed line's price and currency, the trailing
// distributions, the fund withholding), the two-phase path to the fair value, and the home-currency
// columns with the broker pack's FX cost (made-up names TSTF and TSTB).

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fundFinancial = `as_of: "2030-03-01"
source: eulerpool
isin: XX0000000001
symbol: TSTF
name: Test Income Fund
currency: USD
price: {current: 50, price_as_of: "2030-03-01"}
`
	fundBroker = `as_of: "2030-03-05"
source: Test Broker
instrument: {id: i-tstf, symbol: TSTF, name: Test Income Fund, exchange: XTEST, mic: XTST, currency: USD, issue_type: ETF, key: tstf}
fund: {instrument_id: i-tstf, symbol: TSTF, name: Test Income Fund, isin: XX0000000001, distribution_policy: Distributing, ter_pct: 0.2, yield_pct: 3}
dividend_payments:
  source: test-connector
  as_of: "2030-03-05"
  payments:
  - {ex_date: "2027-06-01", per_share: 0.2, currency: USD}
  - {ex_date: "2028-03-01", per_share: 0.4, currency: USD}
  - {ex_date: "2028-09-01", per_share: 0.4, currency: USD}
  - {ex_date: "2029-03-01", per_share: 0.5, currency: USD}
  - {ex_date: "2029-09-01", per_share: 0.5, currency: USD}
  - {ex_date: "2029-09-15", per_share: 0.6, currency: USD}
  - {ex_date: "2030-03-01", per_share: 0.6, currency: USD, estimated: true}
`
)

func fundScenarioEnv(t *testing.T) (*env, func() ScenarioOut) {
	t.Helper()
	e, out := scenarioEnv(t, scenarioDerived, scenarioFinancial)
	dir := filepath.Join(e.data, "etfs", "TSTF")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "financial_data.yaml"), []byte(fundFinancial), 0o644)
	os.WriteFile(filepath.Join(dir, "broker.yaml"), []byte(fundBroker), 0o644)
	os.WriteFile(filepath.Join(e.data, "macro.yaml"), []byte("as_of: \"2030-03-01\"\nfx:\n- {pair: USD/XTS, rate: 4, as_of: \"2030-02-28\"}\n"), 0o644)
	return e, func() ScenarioOut {
		t.Helper()
		var v struct {
			Names []ScenarioOut `json:"names"`
		}
		if err := json.Unmarshal(out.Bytes(), &v); err != nil || len(v.Names) == 0 {
			t.Fatalf("%v\n%s", err, out)
		}
		out.Reset()
		return v.Names[0]
	}
}

func TestScenarioRunsAFund(t *testing.T) {
	e, result := fundScenarioEnv(t)
	if err := runScenarioCmd(t, e, "TSTF", "--case", "base:div_growth=3,price_cagr=2"); err != nil {
		t.Fatal(err)
	}
	o := result()
	if o.Kind != kindETF || o.Price.Value != 50 || o.Price.Currency != "USD" || !strings.Contains(o.Price.Source, "data/etfs/TSTF/financial_data.yaml: price.current") {
		t.Fatalf("price %+v", o.Price)
	}
	// The last 12 months to 2030-03-10: 0.5 + 0.6 paid; 2029-03-01 is older, the estimated row is left out.
	if o.DPS == nil || o.DPS.Value != 1.1 || !strings.Contains(o.DPS.Source, "dividend_payments, 2 paid") {
		t.Fatalf("dps %+v", o.DPS)
	}
	if o.WithholdingPct == nil && !strings.Contains(strings.Join(o.Gaps, ";"), "no fund withholding") {
		t.Errorf("withholding: neither a rate nor a gap: %v", o.Gaps)
	}
	// 2028 0.8 to 2029 1.6 (2027 is a partial first year).
	if !strings.Contains(strings.Join(o.References, ";"), "distribution growth 100% a year (calendar 2028 0.8 to 2029 1.6 USD)") {
		t.Errorf("references %v", o.References)
	}
	if o.Home == nil || o.Home.Currency != "XTS" || o.Home.Rate != 4 || o.Home.FXCostPct != 0.4 || !strings.Contains(o.Home.FXCostSource, "Test Broker") {
		t.Fatalf("home %+v", o.Home)
	}
	y0 := o.Cases[0].Years[0]
	// Year 0: bought at 50 × 4 × 1.004, worth 50 × 4 × 0.996: −0.8%.
	if *y0.PriceHome != 200 || *y0.TotalReturnHomePct != -0.8 {
		t.Errorf("year 0 home %v %v", *y0.PriceHome, *y0.TotalReturnHomePct)
	}
}

func TestScenarioHomeColumnsAndRevert(t *testing.T) {
	derived := strings.Replace(scenarioDerived, "price_currency: XTS", "price_currency: USD", 1) +
		"human_view: {fair_value: 120, currency: USD, fair_value_currency: USD, fair_value_in_price_currency: 120, fair_value_as_of: \"2030-01-01\"}\n"
	fin := strings.ReplaceAll(scenarioFinancial, "XTS", "USD")
	e, out := scenarioEnv(t, derived, fin)
	os.WriteFile(filepath.Join(e.data, "macro.yaml"), []byte("as_of: \"2030-03-01\"\nfx:\n- {pair: USD/XTS, rate: 4, as_of: \"2030-02-28\"}\n"), 0o644)
	e.md = true
	if err := runScenarioCmd(t, e, "TSTB", "--case", "base:div_growth=0,price_cagr=5,revert_years=2"); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{"- fair value 120 USD (derived.yaml: human_view.fair_value_in_price_currency", "- home currency XTS: rate 4",
		"| Price XTS | YoC net XTS % | Cum. net div XTS | Total return XTS % |", "base (g 0%, price 5%, to fair value in 2y)"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	e.md = false
	out.Reset()
	if err := runScenarioCmd(t, e, "TSTB", "--case", "base:div_growth=0,price_cagr=5,revert_years=2"); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Names []ScenarioOut `json:"names"`
	}
	json.Unmarshal(out.Bytes(), &v)
	ys := map[int]ScenarioYear{}
	for _, y := range v.Names[0].Cases[0].Years {
		ys[y.Year] = y
	}
	// 100 → 120 over two years (109.54 at year 1), then 5% a year: year 3 is 126.
	if ys[1].Price != 109.54 || ys[3].Price != 126 {
		t.Errorf("revert path %v %v", ys[1].Price, ys[3].Price)
	}
	// Net yield on cost 4 × 0.85 = 3.4%; in XTS after 0.4% each way: 3.4 × 0.996 / 1.004.
	if y := ys[1]; y.NetYoCHomePct == nil || math.Abs(*y.NetYoCHomePct-roundN(3.4*0.996/1.004, 2)) > 1e-9 || *y.PriceHome != 438.18 {
		t.Errorf("home year 1 %+v", y)
	}
	// A stock without a fair value refuses the two-phase path.
	e2, _ := scenarioEnv(t, scenarioDerived, scenarioFinancial)
	if err := runScenarioCmd(t, e2, "TSTB", "--case", "base:div_growth=0,price_cagr=5,revert_years=2"); err == nil || !strings.Contains(err.Error(), "revert_years needs") {
		t.Errorf("no fair value: %v", err)
	}
}
