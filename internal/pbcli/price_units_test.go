package pbcli

// price_units_test.go - a made-up London line of a company that reports in dollars: closes in pence
// beside a price in dollars, through pb derive, pb ep returns, pb run review and pb run prepare.

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// penceFile is a stored file: 2500 pence a year before the last close of 3000, a price of 39 dollars,
// and the growth an older pb read from one to the other.
func penceFile(ticker, ccy string, price float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "as_of: \"2030-03-01\"\nsource: eulerpool\nticker: %s\ncurrency: %s\nprice_currency: %s\nidentity: {name: Test Oil, country: GB}\n", ticker, ccy, ccy)
	fmt.Fprintf(&b, "price:\n  current: %v\n  price_as_of: \"2030-02-28\"\n  cagr_1y: -98.44\n  monthly_closes:\n", price)
	for i := 12; i >= 0; i-- {
		v := 2500
		switch i {
		case 6:
			v = 2000
		case 0:
			v = 3000
		}
		fmt.Fprintf(&b, "    %s: %d\n", time.Date(2030, 2-time.Month(i), 1, 0, 0, 0, 0, time.UTC).Format("2006-01"), v)
	}
	return b.String()
}

func TestDerivePriceGrowthInOneUnit(t *testing.T) {
	data := flagsData(t)
	file := filepath.Join(data, "stocks", "TSTC", "financial_data.yaml")
	seed(t, data, "stocks/TSTC/financial_data.yaml", penceFile("TST.L", "USD", 39))
	raw := readStr(t, file)
	d := deriveFlags(t, data, "TSTC")["TSTC"]
	if v := d.PriceCAGR["1y"]; v == nil || *v != 20 || gapWith(d, "another unit or currency", "1y 20%, was -98.44%") == "" || d.NA["price_cagr_pct.5y"] != returns.NoHistory {
		t.Errorf("%v %v %v", d.PriceCAGR, d.NA, d.DataGaps)
	}
	if d.MaxDrawdownPct == nil || *d.MaxDrawdownPct != -20 {
		t.Errorf("drawdown %v", d.MaxDrawdownPct)
	}
	// The growth of the line in returns.yaml stands first, a window it lacks is the closes' own.
	seed(t, data, "stocks/TSTC/returns.yaml", "as_of: \"2030-02\"\nlisting: TEST XTST EUR\nprice_cagr_pct: {5y: 9}\ntotal_return_pct: {}\ndividend_growth_pct: {}\n")
	d = deriveFlags(t, data, "TSTC")["TSTC"]
	if *d.PriceCAGR["1y"] != 20 || *d.PriceCAGR["5y"] != 9 || gapWith(d, "price_cagr_pct 5y is returns.yaml's (TEST XTST EUR)") == "" {
		t.Errorf("%v %v", d.PriceCAGR, d.DataGaps)
	}
	seed(t, data, "stocks/TSTC/returns.yaml", "as_of: \"2030-02\"\nsource: vendor prices + dividends\nprice_cagr_pct: {1y: 23}\ntotal_return_pct: {}\ndividend_growth_pct: {}\n")
	if d = deriveFlags(t, data, "TSTC")["TSTC"]; *d.PriceCAGR["1y"] != 23 || gapWith(d, "(its closes alone)") == "" {
		t.Errorf("%v", d.PriceCAGR)
	}
	if readStr(t, file) != raw {
		t.Error("pb derive changed financial_data.yaml")
	}
	// In one currency the file's figure stands, a fall included, before returns.yaml's.
	seed(t, data, "stocks/TSTC/financial_data.yaml", strings.Replace(penceFile("TST", "USD", 1300), "-98.44", "-48", 1))
	if d = deriveFlags(t, data, "TSTC")["TSTC"]; *d.PriceCAGR["1y"] != -48 || gapWith(d, "another unit") != "" {
		t.Errorf("%v %v", d.PriceCAGR, d.DataGaps)
	}
}

func TestReturnsInTwoCurrencies(t *testing.T) {
	c, _ := vendorPrices()
	lastYear := time.Now().UTC().AddDate(0, -3, 0).Format("2006-01-02")
	pays := func(ccy string) string {
		return fmt.Sprintf(`[{"period":"%s","dividend":0.2,"currency":"%s"}]`, lastYear, ccy)
	}
	for _, tc := range []struct{ pay, yield, na string }{{"EUR", "<nil>", returns.TwoCurrencies}, {"GBP", "5", ""}} {
		data := t.TempDir()
		vendorOf(t, map[string]string{"charting/ohlcv/XX0000000001": strings.TrimSuffix(c, "}") + `,"currency":"GBX"}`, "equity/dividends/XX0000000001": pays(tc.pay)})
		run(t, data, "ep", "returns", "TSTA=XX0000000001")
		var f returns.Figures
		readYAMLFile(t, filepath.Join(data, "stocks", "TSTA", "returns.yaml"), &f)
		y := "<nil>"
		if f.YieldPct != nil {
			y = fmt.Sprint(*f.YieldPct)
		}
		if *f.PriceCAGR["1y"] != 25 || y != tc.yield || f.NA["yield_pct"] != tc.na || f.NA["total_return_pct.1y"] != tc.na || (f.TotalReturn["1y"] == nil) != (tc.na != "") {
			t.Errorf("%s: %+v", tc.pay, f)
		}
		if strings.Contains(strings.Join(f.Notes, "\n"), "closes are in GBP and the dividends in EUR") != (tc.na != "") {
			t.Errorf("%s: %q", tc.pay, f.Notes)
		}
	}
}

// Without a baseline the run month's close is not set against a price in another unit.
func TestRunReviewDoesNotCompareTwoUnits(t *testing.T) {
	data := t.TempDir()
	e := &env{data: data, out: &bytes.Buffer{}, now: func() time.Time { return time.Date(2030, 3, 10, 0, 0, 0, 0, time.UTC) }}
	seed(t, data, "stocks/TSTC/financial_data.yaml", penceFile("TST.L", "USD", 39))
	if b := e.thenFromHistory("TSTC", "stocks", "2029-08-15"); b.Price != nil || !strings.Contains(b.PriceSource, "another unit or currency") {
		t.Errorf("%v %q", b.Price, b.PriceSource)
	}
	seed(t, data, "stocks/TSTC/financial_data.yaml", penceFile("TST", "USD", 3100))
	if b := e.thenFromHistory("TSTC", "stocks", "2029-08-15"); b.Price == nil || *b.Price != 2000 {
		t.Errorf("%v %q", b.Price, b.PriceSource)
	}
}

func TestPrepareLeavesOutAGrowthAcrossTwoUnits(t *testing.T) {
	data := prepareData(t)
	prepared := func() string {
		run(t, data, "run", "prepare", "--run", "2031-01-02", "--agent", "scenario-analyst", "--tickers", "TSTA")
		return readStr(t, filepath.Join(data, "runs", "2031-01-02", "prepared", "scenario-analyst.md"))
	}
	seed(t, data, "stocks/TSTA/financial_data.yaml", penceFile("TST.L", "USD", 39))
	if s := prepared(); strings.Contains(s, "-98.44") || !strings.Contains(s, "derived.yaml price_cagr_pct`") {
		t.Errorf("%s", s)
	}
	// Fetched again, its growth is the closes' own and is shown.
	seed(t, data, "stocks/TSTA/financial_data.yaml", strings.Replace(penceFile("TST.L", "USD", 39), "-98.44", "20", 1))
	if s := prepared(); !strings.Contains(s, "price.cagr_1y: 20") || strings.Contains(s, "Not shown (price.cagr") {
		t.Errorf("%s", s)
	}
}
