package pbcli

// returns_figures_test.go - pb ep returns end to end on a made-up vendor and made-up connector files:
// the unit of a London price, a fund's yield and basis, closes that already reinvest dividends, how far
// back a ledger reaches, the stable groups of a screen row, and the market series beta is read against.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// vendorOf answers each path that ends in a key of body, and 404 for the rest.
func vendorOf(t *testing.T, body map[string]string) {
	t.Helper()
	useFakeEP(t, &fakeEP{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, b := range body {
			if strings.HasSuffix(r.URL.Path, k) {
				_, _ = w.Write([]byte(b))
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	eulerpool.DefaultBase = srv.URL + "/api/1/" // useFakeEP puts the real one back
}

// steps is a price that was 100 until five years ago, 200 until a year ago, 320 until last month
// and is 400 now: 25% over one year, 14.87% a year over five and over ten.
func steps(put func(day time.Time, close float64)) {
	now := time.Now().UTC()
	for k := 130; k >= 0; k-- {
		v := 100.0
		switch {
		case k == 0:
			v = 400
		case k <= 12:
			v = 320
		case k <= 60:
			v = 200
		}
		put(time.Date(now.Year(), now.Month()-time.Month(k), 1, 0, 0, 0, 0, time.UTC), v)
	}
}

func vendorPrices() (candles, quotes string) {
	var ts, cs, qs []string
	steps(func(d time.Time, v float64) {
		ts, cs = append(ts, fmt.Sprint(d.Unix())), append(cs, fmt.Sprint(v))
		qs = append(qs, fmt.Sprintf("[%d,%g]", d.UnixMilli(), v))
	})
	return `{"t":[` + strings.Join(ts, ",") + `],"c":[` + strings.Join(cs, ",") + `]}`, "[" + strings.Join(qs, ",") + "]"
}

func horizons(m map[string]*float64) string {
	return opt(m["1y"]) + " " + opt(m["5y"]) + " " + opt(m["10y"])
}

func TestReturnsFromTheVendor(t *testing.T) {
	candles, quotes := vendorPrices()
	ago := func(days int) string { return time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02") }
	last := time.Now().UTC().Year() - 1
	vendorOf(t, map[string]string{
		"charting/ohlcv/GB0000000001":         candles,
		"equity/dividends/GB0000000001":       fmt.Sprintf(`[{"period":%q,"dividend":0.05},{"period":%q,"dividend":0.05},{"period":%q,"dividend":0.05},{"period":%q,"dividend":0.05}]`, ago(30), ago(120), ago(210), ago(300)),
		"equity/dividends-by-fy/GB0000000001": fmt.Sprintf(`[{"fiscal_year_end":"%d-12-31","total_dividends_per_fy":0.22,"dividend_count":4,"expected_freq":4,"fully_paid":"YES"},{"fiscal_year_end":"%d-12-31","total_dividends_per_fy":0.2,"dividend_count":4,"expected_freq":4,"fully_paid":"YES"}]`, last, last-1),
		"charting/ohlcv/XX0000000009":         candles,
		"etf/profile/XX0000000002":            `{"symbol":"FDST.L","currency":"GBP"}`,
		"etf/quotes/XX0000000002":             quotes,
		"etf/profile/XX0000000003":            `{"symbol":"FACC.L","currency":"GBP"}`,
		"etf/quotes/XX0000000003":             quotes,
		"etf/profile/" + DefaultBenchmark:     `{"symbol":"SPY","currency":"USD"}`,
		"etf/quotes/" + DefaultBenchmark:      quotes,
	})
	data := t.TempDir()
	writeData(t, data, map[string]string{
		"watchlist.yaml":        "items:\n- {ticker: TSTL, kind: stock, isin: GB0000000001, currency: GBP, mic: XLON}\n- {ticker: FDST, kind: etf, isin: XX0000000002}\n- {ticker: FACC, kind: etf, isin: XX0000000003}\n",
		"etfs/FDST/broker.yaml": "fund: {distribution_policy: Distributing, yield_pct: 3}\n",
		"etfs/FACC/broker.yaml": "fund: {distribution_policy: Accumulating, yield_pct: 9}\n",
	})
	run(t, data, "ep", "returns", "--watchlist")
	read := func(rel string) (f returns.Figures) {
		t.Helper()
		readYAMLFile(t, filepath.Join(data, rel), &f)
		return f
	}
	// The vendor's 400 is pence: 0.2 pounds a year on a price of 4 pounds is 5%, not 0.05%.
	f := read("stocks/TSTL/returns.yaml")
	if opt(f.YieldPct) != "5" || horizons(f.PriceCAGR) != "25 14.87 14.87" || f.TotalReturn["1y"] == nil || *f.TotalReturn["1y"] < 29 || *f.TotalReturn["1y"] > 33 || opt(f.DividendGrowth["1y"]) != "10" || f.Streaks["increase"] != 1 {
		t.Errorf("the London stock: yield %s, price %s, total %s, growth %s, streaks %v", opt(f.YieldPct), horizons(f.PriceCAGR), horizons(f.TotalReturn), opt(f.DividendGrowth["1y"]), f.Streaks)
	}
	// Eulerpool has no distributions: the yield is the broker's and the total return says it has no source.
	f = read("etfs/FDST/returns.yaml")
	if opt(f.YieldPct) != "3" || horizons(f.PriceCAGR) != "25 14.87 14.87" || horizons(f.TotalReturn) != "- - -" || f.NA["total_return_pct.5y"] != returns.NoSource || f.Listing != "FDST.L GBP" {
		t.Errorf("the distributing fund: %+v", f)
	}
	f = read("etfs/FACC/returns.yaml")
	if opt(f.YieldPct) != "0" || horizons(f.TotalReturn) != "25 14.87 14.87" || !strings.Contains(strings.Join(f.Notes, " "), "accumulating") {
		t.Errorf("the accumulating fund: %+v", f)
	}
	var b Benchmark
	readYAMLFile(t, filepath.Join(data, "benchmark.yaml"), &b)
	if b.Listing != "SPY USD" || len(b.MonthlyCloses) < 120 || b.MonthlyCloses[time.Now().UTC().Format("2006-01")] != 400 {
		t.Errorf("benchmark %s, %d months", b.Listing, len(b.MonthlyCloses))
	}
	// A benchmark that is a stock is read from the stock's prices, and named by its ISIN.
	run(t, data, "ep", "returns", "TSTL=GB0000000001", "--benchmark", "XX0000000009")
	b = Benchmark{}
	readYAMLFile(t, filepath.Join(data, "benchmark.yaml"), &b)
	if b.Name != "XX0000000009" || b.MonthlyCloses[time.Now().UTC().Format("2006-01")] != 400 {
		t.Errorf("a stock as benchmark: %s %v", b.Name, b.MonthlyCloses)
	}
	// The same names in a screen: the yield of the fund's own listing, the withholding, one series per ISIN.
	writeData(t, data, map[string]string{"runs/2031-03-09/screen.yaml": "stocks:\n- {ticker: TSTL, isin: GB0000000001, currency: GBP, mic: XLON, country: GB, cap_band: Mega}\n- {ticker: TNON, isin: XX0000000008}\n- {ticker: TBLK}\n" +
		"funds:\n- {ticker: FDST, isin: XX0000000002, class: Dist}\n- {ticker: FDS2, isin: XX0000000002, class: Dist}\n- {ticker: FACC, isin: XX0000000003, class: Acc}\n"})
	out := decode(t, run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09"))["screen"].(map[string]any)
	if out["fund_isins"] != 2.0 || fmt.Sprint(out["errors"]) != "[TNON: not covered by Eulerpool]" {
		t.Errorf("screen report %v", out)
	}
	var doc ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs/2031-03-09/screen.yaml"), &doc)
	if s := doc.Stocks[0]; opt(s.Returns.YieldPct) != "5" || s.Withholding == nil {
		t.Errorf("the screen's stock %+v", s)
	}
	if s := doc.Stocks[1]; s.Returns == nil || s.Returns.NA["price_cagr_pct.5y"] != NotCovered || s.Returns.NA["yield_pct"] != NotCovered {
		t.Errorf("a stock the vendor lacks %+v", s.Returns)
	}
	if a, b, c := doc.Funds[0].Returns, doc.Funds[1].Returns, doc.Funds[2].Returns; opt(a.YieldPct) != "3" || b.YieldPct != nil || opt(c.YieldPct) != "0" || horizons(b.PriceCAGR) != "25 14.87 14.87" {
		t.Errorf("the screen's funds: yields %s %s %s", opt(a.YieldPct), opt(b.YieldPct), opt(c.YieldPct))
	}
}

func TestStockScaleIsForLondonPenceOnly(t *testing.T) {
	for _, tc := range []struct {
		ccy, mic, exchange string
		want               float64
	}{{"GBP", "XLON", "", 0.01}, {"gbp", "", "lse", 0.01}, {"USD", "XLON", "LSE", 1}, {"GBP", "XETR", "Xetra", 1}, {"GBP", "", "", 1}} {
		if got := stockScale(tc.ccy, tc.mic, tc.exchange); got != tc.want {
			t.Errorf("%v: %g", tc, got)
		}
	}
}

func TestReturnsFromAConnectorsOwnSeries(t *testing.T) {
	now := time.Now().UTC()
	day := func(d time.Time) string { return d.Format("2006-01-02") }
	prices := func(adjusted string) string {
		var b strings.Builder
		fmt.Fprintf(&b, "price_history:\n  source: Test Connector\n  as_of: %q\n  interval: month\n%s  closes:\n", day(now), adjusted)
		steps(func(d time.Time, v float64) { fmt.Fprintf(&b, "  - {date: %q, close: %g}\n", day(d), v) })
		return b.String()
	}
	// ledger pays 4 every quarter from the given number of years ago.
	ledger := func(years int) string {
		var b strings.Builder
		from := now.AddDate(-years, 0, 0)
		fmt.Fprintf(&b, "dividend_payments:\n  source: Test Connector\n  provider: Test Vendor\n  as_of: %q\n  from: %q\n  to: %q\n  payments:\n", day(now), day(from), day(now))
		for d := from.AddDate(0, 1, 0); d.Before(now); d = d.AddDate(0, 3, 0) {
			fmt.Fprintf(&b, "  - {ex_date: %q, per_share: 4, currency: XTS}\n", day(d))
		}
		return b.String()
	}
	split := "  adjusted: split\n"
	for _, tc := range []struct {
		name, kind, body string
		acc              bool
		yield            *float64
		want             string // yield, price, total
		note             string
	}{
		{"a stock with twelve years of dividends", kindStock, prices(split) + ledger(12), false, nil, "4 | 25 14.87 14.87 | more more more", returns.TotalReturnNote},
		{"a ledger that reaches back seven years", kindStock, prices(split) + ledger(7), false, nil, "4 | 25 14.87 14.87 | more more -", returns.TotalReturnNote},
		{"closes that reinvest dividends are the total return", kindStock, prices("  adjusted: total\n") + ledger(12), false, nil, "- | - - - | 25 14.87 14.87", "the price CAGR is not stated"},
		{"closes of an unknown kind", kindStock, prices("") + ledger(12), false, nil, "4 | 25 14.87 14.87 | more more more", "counts them twice"},
		{"no ledger", kindStock, prices(split), false, nil, "- | 25 14.87 14.87 | - - -", ""},
		{"a fund's yield is the broker's", kindETF, prices(split) + ledger(12), false, ptr(2.5), "2.5 | 25 14.87 14.87 | more more more", "the broker's fund data"},
		{"a stock's is not", kindStock, prices(split) + ledger(12), false, ptr(2.5), "4 | 25 14.87 14.87 | more more more", ""},
		{"an accumulating fund", kindETF, prices(split), true, ptr(2.5), "0 | 25 14.87 14.87 | 25 14.87 14.87", ""},
	} {
		data := t.TempDir()
		dir := map[string]string{kindStock: "stocks", kindETF: "etfs"}[tc.kind]
		writeData(t, data, map[string]string{dir + "/TSTS/broker.yaml": "source: Test Broker\n" + tc.body})
		f, ok := (&env{data: data, now: time.Now}).connectorReturns(tc.kind, "TSTS", tc.acc, tc.yield, now)
		if !ok {
			t.Errorf("%s: not used", tc.name)
			continue
		}
		// A total return with dividends is above the price's own.
		total := make([]string, 0, 3)
		for _, k := range []string{"1y", "5y", "10y"} {
			s := opt(f.TotalReturn[k])
			if p := f.PriceCAGR[k]; p != nil && f.TotalReturn[k] != nil && *f.TotalReturn[k] > *p+0.5 {
				s = "more"
			}
			total = append(total, s)
		}
		if got := opt(f.YieldPct) + " | " + horizons(f.PriceCAGR) + " | " + strings.Join(total, " "); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
		if !strings.Contains(strings.Join(f.Notes, " "), tc.note) {
			t.Errorf("%s: notes %q", tc.name, f.Notes)
		}
		// Every figure that is missing says why, and no figure that is there does.
		for m, v := range map[string]map[string]*float64{"price_cagr_pct": f.PriceCAGR, "total_return_pct": f.TotalReturn} {
			for _, k := range []string{"1y", "5y", "10y"} {
				if (v[k] == nil) != (f.NA[m+"."+k] != "") {
					t.Errorf("%s: %s.%s is %s with the reason %q", tc.name, m, k, opt(v[k]), f.NA[m+"."+k])
				}
			}
		}
		if (f.YieldPct == nil) != (f.NA["yield_pct"] != "") {
			t.Errorf("%s: yield %s, reason %q", tc.name, opt(f.YieldPct), f.NA["yield_pct"])
		}
		if tc.name == "no ledger" && f.NA["yield_pct"] != returns.NoSource {
			t.Errorf("no ledger: %q", f.NA["yield_pct"])
		}
		if strings.HasPrefix(tc.name, "a ledger that") && !strings.HasSuffix(f.NA["total_return_pct.10y"], "years from broker.yaml dividend_payments") {
			t.Errorf("%s: %q", tc.name, f.NA["total_return_pct.10y"])
		}
	}
}

func TestStableGroupsComeFromTheStreaks(t *testing.T) {
	// The test strategy: 12 years of increases, 15 without a cut, mega and large caps only.
	for _, tc := range []struct {
		band, group         string
		increase, noCut     int
		wantGroup, wantList string
	}{
		{rules.Mega, "", 12, 15, "Stable Grower", "[Stable Grower Stable Payer]"},
		{rules.Large, "none", 11, 15, "Stable Payer", "[Stable Payer]"},
		{rules.Large, "Growth", 12, 14, "Stable Grower", "[Stable Grower]"},
		{rules.Large, "GOAT", 12, 14, "GOAT", "[Stable Grower]"},
		{"Mid", "", 40, 40, "", "[]"},
		{rules.Mega, "", 11, 14, "", "[]"},
	} {
		c := ScreenCandidate{CapBand: tc.band, Group: tc.group, Returns: &returns.Figures{Streaks: map[string]int{"increase": tc.increase, "no_cut": tc.noCut}}}
		addStableGroups(&c)
		addStableGroups(&c) // a second run adds nothing
		if c.Group != tc.wantGroup || fmt.Sprint(c.Groups) != tc.wantList {
			t.Errorf("%+v: %q %v", tc, c.Group, c.Groups)
		}
	}
	addStableGroups(&ScreenCandidate{})
}
