package pbcli

import (
	"path/filepath"
	"strings"
	"testing"
)

// screenYoCDoc is a made-up screen: a grower, a high yielder, a stock without growth figures and a fund.
const screenYoCDoc = `as_of: "2031-01-02"
source: test
stocks:
  - {rank: 1, ticker: TSTG, name: Growco, group: Grower, yield_pct: 1.33, net_yield_pct: 1.2, growth_3y_pct: 15, currency: XTS, reason: r,
     returns: {dividend_growth_pct: {1y: 20, 5y: 14, 10y: 12}, price_cagr_pct: {}, total_return_pct: {}}}
  - {rank: 2, ticker: TSTY, name: Yieldco, group: Yielder, yield_pct: 7.78, net_yield_pct: 7.0, growth_3y_pct: 2, currency: XTS, reason: r,
     returns: {dividend_growth_pct: {5y: 1}, price_cagr_pct: {}, total_return_pct: {}}}
  - {rank: 3, ticker: TSTN, name: Nogrowco, group: Yielder, yield_pct: 5, net_yield_pct: 4.5, currency: XTS, reason: r}
funds:
  - {rank: 1, ticker: TSTF, name: Test Income Fund, isin: XX0000000001, currency: XTS, bucket: income, reason: r}
`

// The one-payment figures pb screen enrich writes: net yield × (1 + g)^(n−1), g from
// rules.ProjectedDividendGrowth (the test strategy: haircut 0.75, cap 9%).
func TestScreenEnrichWritesYoC(t *testing.T) {
	data := t.TempDir()
	write(t, filepath.Join(data, "runs", "2031-01-02", "screen.yaml"), screenYoCDoc)
	run(t, data, "screen", "enrich", "--run", "2031-01-02", "--no-eulerpool")
	var doc ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs", "2031-01-02", "screen.yaml"), &doc)
	want := []struct {
		ticker    string
		y5, y10   float64
		g         float64
		basisPart string
	}{
		// Growco: lowest of 12, 14, 15 is 12; 0.75 × 12 = 9, at the 9% cap.
		{"TSTG", 1.69, 2.61, 9, "10y 12%, 5y 14%, 3y 15%"},
		// Yieldco: lowest of 1 (5y) and 2 (3y) is 1; 0.75 × 1 = 0.75.
		{"TSTY", 7.21, 7.49, 0.75, "5y 1%, 3y 2%"},
	}
	for i, w := range want {
		y := doc.Stocks[i].YoC
		if y == nil || y.Year5Pct == nil || y.Year10Pct == nil || y.GrowthPct == nil {
			t.Fatalf("%s: %+v", w.ticker, y)
		}
		if *y.Year5Pct != w.y5 || *y.Year10Pct != w.y10 || *y.GrowthPct != w.g || !strings.Contains(y.GrowthBasis, w.basisPart) || y.NA != "" {
			t.Errorf("%s: %+v (basis %q)", w.ticker, y, y.GrowthBasis)
		}
		if !strings.Contains(y.Source, "rules.ProjectedDividendGrowth") || !strings.Contains(y.Source, "returns.dividend_growth_pct") {
			t.Errorf("%s: source %q", w.ticker, y.Source)
		}
		// The same rule as derived.yaml yoc_path: years_pct[4] and [9].
		p := nameYoCPath(doc.Stocks[i].NetYieldPct, map[string]*float64{"10y": doc.Stocks[i].Returns.DividendGrowth["10y"], "5y": doc.Stocks[i].Returns.DividendGrowth["5y"], "3y": doc.Stocks[i].Growth3yPct})
		if p.YearsPct[4] != *y.Year5Pct || p.YearsPct[9] != *y.Year10Pct {
			t.Errorf("%s: not yoc_path's rule: %v", w.ticker, p.YearsPct)
		}
	}
	if y := doc.Stocks[2].YoC; y == nil || y.Year5Pct != nil || !strings.Contains(y.NA, "no dividend growth figure") {
		t.Errorf("no growth: %+v", y)
	}
	if y := doc.Funds[0].YoC; y == nil || y.Year5Pct != nil || y.NA != fundYoCNA {
		t.Errorf("fund: %+v", y)
	}
}
