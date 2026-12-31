package eulerpool

// fetch_figures_test.go - a whole made-up London stock, quoted in pence, through the vendor's routes: every
// figure of the file, worked out by hand from the answers below. And the cheap series behind pb ep returns.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// answers serves a body per route; any other route is a 404 (a data gap).
func answers(t *testing.T, body map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := strings.TrimPrefix(r.URL.Path, "/")
		if b, ok := body[route[:strings.LastIndex(route, "/")]]; ok {
			_, _ = w.Write([]byte(b))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	c := NewClientWithKey(fakeKey)
	c.Base, c.Pacer, c.Backoff, c.Reserve = srv.URL+"/", nil, []time.Duration{}, -1
	c.Now = func() time.Time { return calNow }
	return c
}

// candles is a chart of month-end closes, the last on last.
func candles(last time.Time, closes ...float64) string {
	var ts, cs []string
	for i, v := range closes {
		d := time.Date(last.Year(), last.Month()-time.Month(len(closes)-1-i), 1, 0, 0, 0, 0, time.UTC)
		ts, cs = append(ts, fmt.Sprint(d.Unix())), append(cs, fmt.Sprint(v))
	}
	return `{"t":[` + strings.Join(ts, ",") + `],"c":[` + strings.Join(cs, ",") + `]}`
}

func repeat(n int, v float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func londonStock() map[string]string {
	return map[string]string{
		"equity/profile":                      `{"isin":"GB0000000001","name":"Test Works","country":"GB","currency":"GBP","shares":"50","employees":"12"}`,
		"equity/overview":                     `{"ticker":"TST.L","price":400,"week52High":"450","week52Low":300,"marketCap":20000,"pe":999,"ps":999,"aaqs":7}`,
		"equity/metrics":                      `{"valuation":{"pe":888,"pb":888},"profitability":{"roe":0.125,"roa":0.05,"roic":0.08,"grossMargin":41.234,"operatingMargin":21.5,"netMargin":10.1},"leverage":{"debtToEquity":0.756}}`,
		"equity/incomestatement":              `[{"period":"2025-12-31","revenue":"120","grossIncome":60,"ebit":24,"netIncome":10,"diluted_eps":0.2,"shares":50,"depreciationAmortization":6},{"period":"2024-12-31","revenue":100,"diluted_eps":0.19,"dilutedAverageSharesOutstanding":51},{"period":"2026-12-31e","revenue":999}]`,
		"equity/balancesheet":                 `[{"period":"2024-12-31","cashShortTermInvestments":3,"shortTermDebt":1,"currentPortionLongTermDebt":2,"longTermDebt":20,"totalAssets":9999},{"period":"2025-12-31","totalAssets":9999}]`,
		"equity/cashflowstatement":            `[{"period":"2025-12-31","netOperatingCashFlow":18,"capex":-6,"fcf":12,"cashDividendsPaid":-5,"issuanceReductionCapitalStock":-2}]`,
		"equity/income-statement-quarterly":   `[{"period":"2026-06-30","revenue":70,"netIncome":6},{"period":"2025-12-31","revenue":60,"quarterPeriod":"H2"},{"period":"2023-06-30","revenue":1}]`,
		"equity/balance-sheet-quarterly":      `[{"period":"2025-12-31","totalAssets":200,"totalLiabilities":120,"totalEquity":80,"cash":8,"shortTermDebt":4,"longTermDebt":26},{"period":"2026-06-30","totalAssets":210,"totalLiabilities":125,"totalEquity":100,"cashShortTermInvestments":6,"cash":1,"longTermDebt":36}]`,
		"equity/cashflow-statement-quarterly": `[{"period":"2026-06-30","netOperatingCashFlow":9,"fcf":7}]`,
		"equity/financials-ltm":               `{"asOf":"2026-08-08","income":{"revenue":125,"grossProfit":62,"operatingIncome":25,"netIncome":10,"epsDiluted":0.2},"cashflow":{"operatingCashFlow":20,"capitalExpenditure":-8,"freeCashFlow":12,"netDividendsPaid":-5}}`,
		"equity/valuation-history":            `{"valuationData":[{"period":"2025-12-31","kgv":18.123,"kuv":2}]}`,
		"equity/price-target":                 `{"target_high":500,"target_low":380,"target_mean":440,"target_median":450,"num_analysts":5,"last_updated":"2026-07-06T00:00:00Z"}`,
		"equity/estimates":                    `[{"year":2028,"epsEstimate":0.3},{"year":2025,"epsEstimate":9},{"year":2026,"quarter":1,"epsEstimate":9},{"year":2026,"revenueEstimate":130000000,"revenueAnalysts":4,"ebitEstimate":26000000,"epsEstimate":0.21,"epsLow":0.2,"epsHigh":0.22,"epsAnalysts":3},{"year":2027,"epsEstimate":0.242},{"year":2029,"epsEstimate":9}]`,
		"equity/dividends":                    `[{"period":"2026-06-10","payDate":"2026-07-01","dividend":0.06},{"period":"2025-10-10","payDate":"2025-11-01","dividend":0.04},{"period":"2025-06-26","dividend":0.05},{"period":"2023-11-03","dividend":0.03},{"period":"2026-01-01","dividend":0},{"period":"","dividend":5}]`,
		"equity/dividends-by-fy":              `[{"fiscal_year_end":"2025-12-31","total_dividends_per_fy":0.09,"dividend_count":2,"expected_freq":2,"fully_paid":"YES"},{"fiscal_year_end":"2024-12-31","total_dividends_per_fy":0.12,"dividend_count":3,"expected_freq":2,"fully_paid":"YES"},{"fiscal_year_end":"2026-12-31","total_dividends_per_fy":0.06,"dividend_count":1,"expected_freq":2,"fully_paid":"NO"},{"fiscal_year_end":"2023-12-31","total_dividends_per_fy":null}]`,
		"equity/dividend-safety":              `{"safety_score":61,"safety_rating":"Safe","created_at":"2026-02-03T00:00:00Z","fcf_payout_ratio":9}`,
		"equity/ownership":                    `[{"name":"Small","percent":1},{"name":"Big","percent":5.678,"share":2.4,"change":-1.6,"filingDate":"2026-06-30"}]`,
		"equity/insider-trades-eu":            `[{"person_name":"A","position":"CEO","transaction_type":"Acquisition","transaction_date":"2026-09-01","volume":1000,"price":3.5},{"person_name":"B","transaction_type":"Disposal","transaction_date":"2026-02-01","volume":-200,"price":4},{"person_name":"C","transaction_type":"Purchase","transaction_date":"2025-09-01","volume":9,"price":1},{"person_name":"D","transaction_type":"Grant","transaction_date":"2026-03-01","volume":10}]`,
		"charting/ohlcv":                      candles(calNow, append(append(repeat(60, 200), repeat(48, 250)...), append(repeat(12, 320), 410)...)...),
	}
}

func TestEveryFigureOfALondonStock(t *testing.T) {
	d, err := answers(t, londonStock()).Fetch(context.Background(), "TST")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Price.MonthlyCloses) != 121 || d.Price.MonthlyCloses["2026-11"] != 4.1 || d.Price.MonthlyCloses["2026-10"] != 3.2 || d.Price.MonthlyCloses["2016-11"] != 2 {
		t.Errorf("closes %d %v", len(d.Price.MonthlyCloses), d.Price.MonthlyCloses["2026-11"])
	}
	d.Price.MonthlyCloses = nil
	want, err := os.ReadFile("testdata/london_stock.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, text, _ := strings.Cut(string(want), "\n") // its first line says what it is
	if got := yamlOf(t, d); strings.TrimSpace(got) != strings.TrimSpace(text) {
		g, w := strings.Split(got, "\n"), strings.Split(text, "\n")
		for i := range min(len(g), len(w)) {
			if g[i] != w[i] {
				t.Fatalf("line %d: %q, want %q; the whole file:\n%s", i+1, g[i], w[i], got)
			}
		}
		t.Fatalf("%d lines, want %d", len(g), len(w))
	}
}

// The vendor's London ledger mixes pence and pounds, and so do its yearly totals and now and then its prices.
func TestALondonLedgerPartlyInPence(t *testing.T) {
	clean := londonStock()
	clean["equity/dividends"] = `[{"period":"2024-05-10","dividend":0.12},{"period":"2025-06-26","dividend":0.05},{"period":"2025-10-10","dividend":0.04},{"period":"2026-06-10","dividend":0.06}]`
	clean["equity/dividends-by-fy"] = `[{"fiscal_year_end":"2024-12-31","total_dividends_per_fy":0.12,"dividend_count":1,"expected_freq":2,"fully_paid":"YES"},{"fiscal_year_end":"2025-12-31","total_dividends_per_fy":0.09,"dividend_count":2,"expected_freq":2,"fully_paid":"YES"},{"fiscal_year_end":"2026-12-31","total_dividends_per_fy":0.06,"dividend_count":1,"expected_freq":2,"fully_paid":"NO"}]`
	mixed := londonStock()
	mixed["equity/dividends"] = `[{"period":"2024-05-10","dividend":12},{"period":"2025-06-26","dividend":5},{"period":"2025-10-10","dividend":0.04},{"period":"2026-06-10","dividend":6}]`
	mixed["equity/dividends-by-fy"] = `[{"fiscal_year_end":"2024-12-31","total_dividends_per_fy":12,"dividend_count":1,"expected_freq":2,"fully_paid":"YES"},{"fiscal_year_end":"2025-12-31","total_dividends_per_fy":5.04,"dividend_count":2,"expected_freq":2,"fully_paid":"YES"},{"fiscal_year_end":"2026-12-31","total_dividends_per_fy":6,"dividend_count":1,"expected_freq":2,"fully_paid":"NO"}]`
	fetch := func(body map[string]string) *Dossier {
		t.Helper()
		d, err := answers(t, body).Fetch(context.Background(), "TST")
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	want, got := fetch(clean), fetch(mixed)
	if yamlOf(t, got.Dividends) != yamlOf(t, want.Dividends) || yamlOf(t, got.Ratios) != yamlOf(t, want.Ratios) || val(got.Dividends.TTMPerShare) != "0.15" {
		t.Errorf("%s\nwant\n%s", yamlOf(t, got.Dividends), yamlOf(t, want.Dividends))
	}
	gaps := func(d *Dossier) string { return strings.Join(d.DataGaps, "\n") }
	if !strings.Contains(gaps(got), "3 dividend payments were in pence") || strings.Contains(gaps(want), "in pence") {
		t.Errorf("%s", gaps(got))
	}
	// Months of prices left in pounds are put on the unit of the others first, so no right payment is divided.
	mixed["charting/ohlcv"] = candles(calNow, append(append(repeat(100, 200), repeat(20, 3.2)...), 410)...)
	if d := fetch(mixed); yamlOf(t, d.Dividends) != yamlOf(t, want.Dividends) || d.Price.MonthlyCloses["2026-05"] != 3.2 || !strings.Contains(gaps(d), "20 monthly closes") {
		t.Errorf("%v\n%s\n%s", d.Price.MonthlyCloses["2026-05"], yamlOf(t, d.Dividends), gaps(d))
	}
	// A renewal of the dividends alone repairs them against the stored prices, and drops the old note with them.
	old := fetch(mixed)
	d, err := answers(t, mixed).Refresh(context.Background(), old, []string{SectionDividends})
	if err != nil || yamlOf(t, d.Dividends) != yamlOf(t, want.Dividends) || strings.Count(gaps(d), "in pence against") != 1 {
		t.Errorf("%v\n%s\n%s", err, yamlOf(t, d.Dividends), gaps(d))
	}
	// Elsewhere nothing is divided.
	euro := map[string]string{}
	for k, v := range mixed {
		euro[k] = strings.ReplaceAll(strings.ReplaceAll(v, `"GBP"`, `"EUR"`), "TST.L", "TST.DE")
	}
	if d := fetch(euro); d.Dividends.ByFY[0].Total != 12 || strings.Contains(gaps(d), "in pence") {
		t.Errorf("%+v", d.Dividends)
	}
}

func TestPenceAndPoundsInOneSeries(t *testing.T) {
	closes := func(vs ...float64) []Close {
		var out []Close
		for i, v := range vs {
			out = append(out, Close{Month: fmt.Sprintf("2026-%02d", i+1), Close: v})
		}
		return out
	}
	for _, tc := range []struct {
		in, want []float64
		n        int
	}{
		{[]float64{210, 205, 2.1, 2}, []float64{2.1, 2.05, 2.1, 2}, 2}, // the older months follow the one after them
		{[]float64{2.1, 200, 205}, []float64{210, 200, 205}, 1},
		{[]float64{60, 2}, []float64{60, 2}, 0}, {[]float64{61, 2}, []float64{0.61, 2}, 1}, // over 30 times
		{[]float64{58, 2}, []float64{58, 2}, 0}, {[]float64{602, 2}, []float64{602, 2}, 0}, {[]float64{598, 2}, []float64{5.98, 2}, 1},
		{[]float64{0.0066, 2}, []float64{0.0066, 2}, 0}, {[]float64{0.0067, 2}, []float64{0.67, 2}, 1}, {[]float64{0.066, 2}, []float64{6.6, 2}, 1}, {[]float64{0.067, 2}, []float64{0.067, 2}, 0},
		{[]float64{200, 0, 2}, []float64{200, 0, 2}, 0}, {[]float64{5}, []float64{5}, 0}, {nil, nil, 0},
	} {
		cs := closes(tc.in...)
		if n := alignUnits(cs); n != tc.n || fmt.Sprintf("%.6g", closesOf(cs)) != fmt.Sprintf("%.6g", tc.want) {
			t.Errorf("%v: %v (%d), want %v (%d)", tc.in, cs, n, tc.want, tc.n)
		}
	}
	// A payment over a quarter of its month's price, plausible in pence.
	cs := []Close{{"2026-01", 2}, {"2026-02", 0}}
	for _, tc := range []struct {
		ex        string
		dps, want float64
	}{{"2026-01-10", 0.5, 0.5}, {"2026-01-10", 0.51, 0.0051}, {"2026-01-10", 50, 0.5}, {"2026-01-10", 51, 51}, {"2026-02-10", 9, 9}, {"2026-03-10", 9, 9}} {
		ps := []Payment{{ExDate: tc.ex, DPS: tc.dps}}
		if n := repairPence(ps, cs); ps[0].DPS != tc.want || (n == 1) != (tc.dps != tc.want) {
			t.Errorf("%s %v: %v, want %v", tc.ex, tc.dps, ps[0].DPS, tc.want)
		}
	}
}

func closesOf(cs []Close) []float64 {
	var out []float64
	for _, c := range cs {
		out = append(out, c.Close)
	}
	return out
}

func TestTheSeriesBehindReturns(t *testing.T) {
	c := answers(t, londonStock())
	s, err := c.StockSeries(context.Background(), "GB0000000001", 0.01)
	if err != nil {
		t.Fatal(err)
	}
	// Dividends in pounds, the fiscal years as the file above has them.
	if len(s.Closes) != 121 || s.LastClose != 4.1 || s.PriceAsOf != "2026-11-01" || len(s.Payments) != 4 || s.Payments[0] != (Payment{ExDate: "2023-11-03", DPS: 0.03}) || s.Payments[3] != (Payment{ExDate: "2026-06-10", PayDate: "2026-07-01", DPS: 0.06}) {
		t.Errorf("%d closes to %v on %s, payments %+v", len(s.Closes), s.LastClose, s.PriceAsOf, s.Payments)
	}
	if val(s.DividendCAGR["1y"]) != "12.5" || s.DividendCAGR["3y"] != nil || s.NoCutYears != 1 || s.IncreaseYears != 1 || len(s.Gaps) != 0 {
		t.Errorf("%v, %d, %d, %q", s.DividendCAGR, s.NoCutYears, s.IncreaseYears, s.Gaps)
	}
	// The same ledger partly in pence: the calendar years are summed instead, 2026 left out.
	body := londonStock()
	body["equity/dividends"] = `[{"period":"2022-05-10","dividend":4},{"period":"2024-05-10","dividend":0.05},{"period":"2025-05-10","dividend":3},{"period":"2025-10-10","dividend":3},{"period":"2026-05-10","dividend":9}]`
	s, err = answers(t, body).StockSeries(context.Background(), "GB0000000001", 0.01)
	if err != nil || val(s.DividendCAGR["1y"]) != "20" || val(s.DividendCAGR["3y"]) != "14.47" || s.Payments[4].DPS != 0.09 || !strings.Contains(strings.Join(s.Gaps, ""), "4 ledger payments were in pence") {
		t.Errorf("%v %+v %q", err, s, s.Gaps)
	}
	// Quoted in the currency itself (scale 0 is 1) nothing is divided.
	if s, err := answers(t, body).StockSeries(context.Background(), "GB0000000001", 0); err != nil || s.LastClose != 410 || s.Payments[4].DPS != 9 || val(s.DividendCAGR["1y"]) != "12.5" {
		t.Errorf("%v %+v", err, s)
	}
	// What the vendor lacks is a gap, not an empty answer.
	delete(body, "equity/dividends-by-fy")
	if s, err := answers(t, body).StockSeries(context.Background(), "GB0000000001", 0); err != nil || len(s.Payments) != 5 || len(s.Gaps) != 1 || !strings.Contains(s.Gaps[0], "by fiscal year failed") {
		t.Errorf("%v %+v", err, s)
	}
	delete(body, "equity/dividends")
	if s, err := answers(t, body).StockSeries(context.Background(), "GB0000000001", 0); err != nil || len(s.Gaps) != 1 || !strings.Contains(s.Gaps[0], "no dividend ledger") {
		t.Errorf("%v %+v", err, s)
	}
	body["charting/ohlcv"] = `{"t":[],"c":[]}`
	if _, err := answers(t, body).StockSeries(context.Background(), "GB0000000001", 0); err == nil {
		t.Error("a series with no price")
	}
}
