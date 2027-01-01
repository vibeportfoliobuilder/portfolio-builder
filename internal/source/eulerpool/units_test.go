package eulerpool

// units_test.go - a price in the reporting currency beside closes in the listing's unit, on made-up
// companies: the growth is never read from one to the other, in a fetch, a stored file or a series.

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
)

// growthText is the 1, 5 and 10-year price growth.
func growthText(p Price) string { return val(p.CAGR1y) + " " + val(p.CAGR5y) + " " + val(p.CAGR10y) }

// dollarReporter is a company that reports in dollars, listed at ticker: closes 1000 ten years ago, 2000
// five years ago, 2500 a year ago and 3000 now, in the listing's unit; the quote is in dollars.
func dollarReporter(ticker, unit, quote string) map[string]string {
	b := londonStock()
	for k, v := range b {
		b[k] = strings.ReplaceAll(strings.ReplaceAll(v, `"GBP"`, `"USD"`), "TST.L", ticker)
	}
	b["equity/overview"] = `{"ticker":"` + ticker + `","price":` + quote + `,"week52High":50,"week52Low":30,"marketCap":2000}`
	c := candles(calNow, append(append(repeat(60, 1000), repeat(48, 2000)...), append(repeat(12, 2500), 3000)...)...)
	if unit != "" {
		c = strings.TrimSuffix(c, "}") + `,"currency":"` + unit + `"}`
	}
	b["charting/ohlcv"] = c
	return b
}

func TestPriceGrowthStaysInOneUnit(t *testing.T) {
	const own = "20 8.45 11.61" // 3000 against 2500, 2000 and 1000
	for _, tc := range []struct {
		name, ticker, unit, quote string
		growth, ccy               string
		last                      float64
		gap                       bool
	}{
		{"pence, stated", "TST.L", "GBX", "39", own, "GBP", 30, true},
		{"pence, not stated", "TST.L", "", "39", own, "", 3000, true},
		{"euro against a dollar price, stated", "TST.PA", "EUR", "3180", own, "EUR", 3000, true},
		{"euro against a dollar price, not stated", "TST.PA", "", "3180", own, "", 3000, true},
		{"South African cents", "TST.JO", "ZAc", "1.7", own, "ZAR", 30, true},
		{"Israeli agorot", "TST.TA", "ILA", "8", own, "ILS", 30, true},
		{"the vendor converted the closes", "TST.L", "USD", "3000", own, "USD", 3000, false},
		{"the same, not stated", "TST.L", "", "3000", own, "", 3000, false},
		// One currency: the growth runs to the quote, whatever it did since the last close.
		{"a US line", "TST", "USD", "3600", "44 12.47 13.67", "USD", 3000, false},
		{"a US line that halved", "TST", "USD", "1250", "-50 -8.97 2.26", "USD", 3000, false},
		{"a share class", "TST.B", "", "3600", "44 12.47 13.67", "", 3000, false},
	} {
		d, err := answers(t, dollarReporter(tc.ticker, tc.unit, tc.quote)).Fetch(context.Background(), "TST")
		if err != nil {
			t.Fatal(err)
		}
		gap := strings.Contains(strings.Join(d.DataGaps, "\n"), "read from the monthly closes alone")
		if g := growthText(d.Price); g != tc.growth || d.Price.ClosesCurrency != tc.ccy || d.Price.MonthlyCloses["2026-11"] != tc.last || gap != tc.gap {
			t.Errorf("%s: growth %s in %q, last %v, gap %v; want %s", tc.name, g, d.Price.ClosesCurrency, d.Price.MonthlyCloses["2026-11"], gap, tc.growth)
		}
		// pb derive changes nothing in a file fetched right.
		if notes := repairPriceUnits(d); len(notes) != 0 || growthText(d.Price) != tc.growth || d.GrowthAcrossUnits() {
			t.Errorf("%s: %q", tc.name, notes)
		}
	}
	// A reporter in pounds: the closes the vendor states in pounds are not divided by 100.
	b := londonStock()
	b["charting/ohlcv"] = strings.TrimSuffix(candles(calNow, append(repeat(12, 3.2), 4.1)...), "}") + `,"currency":"GBP"}`
	if d, err := answers(t, b).Fetch(context.Background(), "TST"); err != nil || d.Price.MonthlyCloses["2026-11"] != 4.1 || growthText(d.Price) != "25 - -" {
		t.Errorf("%v %+v", err, d.Price)
	}
	// With no quote, a close in another currency does not stand in for the price.
	b = dollarReporter("TST.PA", "EUR", "null")
	if d, err := answers(t, b).Fetch(context.Background(), "TST"); err != nil || d.Price.Current != nil || growthText(d.Price) != own || !strings.Contains(strings.Join(d.DataGaps, "\n"), "the price is missing") {
		t.Errorf("%v %v %s", err, val(d.Price.Current), growthText(d.Price))
	}
	// A renewal of the price alone writes the note once.
	c := answers(t, dollarReporter("TST.L", "GBX", "39"))
	d, err := c.Fetch(context.Background(), "TST")
	if err == nil {
		d, err = c.Refresh(context.Background(), d, []string{SectionPrice})
	}
	if err != nil || growthText(d.Price) != own || strings.Count(strings.Join(d.DataGaps, "\n"), "read from the monthly closes alone") != 1 {
		t.Errorf("%v %q", err, d.DataGaps)
	}
}

// stored is a file as an older pb wrote it: no unit for the closes, the growth read up to the price.
func stored(ticker, priceCcy string, price float64, closes ...float64) *Dossier {
	d := &Dossier{Ticker: ticker, Currency: priceCcy, PriceCurrency: priceCcy}
	d.Price.Current = f(price)
	var months []Close
	for i, v := range closes {
		months = append(months, Close{Month: calNow.AddDate(0, i-len(closes)+1, 0).Format("2006-01"), Close: v})
	}
	d.Price.fromCloses(months)
	return d
}

func TestAStoredGrowthAcrossTwoUnitsIsCorrected(t *testing.T) {
	series := append(append(repeat(60, 1000), repeat(48, 2000)...), append(repeat(12, 2500), 3000)...)
	d := stored("TST.L", "USD", 39, series...)
	if growthText(d.Price) != "-98.44 -54.5 -27.71" || !d.GrowthAcrossUnits() {
		t.Fatalf("the old file: %s", growthText(d.Price))
	}
	before := maps.Clone(d.Price.MonthlyCloses)
	notes := Repair(d)
	if growthText(d.Price) != "20 8.45 11.61" || len(notes) != 1 || !strings.Contains(notes[0], "1y 20%, was -98.44%") || !maps.Equal(before, d.Price.MonthlyCloses) {
		t.Errorf("%s %q", growthText(d.Price), notes)
	}
	// Two currencies of about the same size: only the venue tells them apart.
	d = stored("TST.PA", "USD", 3180, series...)
	if Repair(d); growthText(d.Price) != "20 8.45 11.61" {
		t.Errorf("euro closes, dollar price: %s", growthText(d.Price))
	}
	// Pence and pounds in one series: on the latest unit, the growth to the price, and no fall of 99%.
	mixed := slices.Clone(series)
	for i := 100; i < len(mixed); i++ {
		mixed[i] /= 100
	}
	d = stored("TST.L", "GBP", 30, mixed...)
	if notes = Repair(d); growthText(d.Price) != "20 8.45 11.61" || len(notes) != 1 || !strings.Contains(notes[0], "two units mixed") || d.Price.MonthlyCloses["2016-11"] != 10 {
		t.Errorf("%s %q", growthText(d.Price), notes)
	}
	// Real moves, one currency, an unknown venue and an empty file stay as they are.
	for _, d := range []*Dossier{
		stored("TST", "USD", 6650, series...), stored("TST", "USD", 1300, series...), stored("TST", "USD", 101, series...),
		stored("TST.PA", "EUR", 1300, series...), stored("TST.L", "USD", 3000, series...), stored("TST.B", "USD", 2900, series...),
		{Ticker: "TST.L", PriceCurrency: "USD"}, {Ticker: "TST.L", PriceCurrency: "USD", Price: Price{Current: f(3)}},
	} {
		was := growthText(d.Price)
		if notes := Repair(d); len(notes) != 0 || growthText(d.Price) != was || d.ClosesApart() {
			t.Errorf("%s %v: %s, was %s %q", d.Ticker, val(d.Price.Current), growthText(d.Price), was, notes)
		}
	}
}

// pb ep returns: the closes in the unit the vendor states, and payments in another currency named.
func TestASeriesInTheUnitTheVendorStates(t *testing.T) {
	b := dollarReporter("TST.L", "GBX", "39")
	b["equity/dividends"] = `[{"period":"1999-06-10","dividend":1,"currency":"USD"},{"period":"2026-01-10","dividend":1.2,"currency":"EUR"}]`
	s, err := answers(t, b).StockSeries(context.Background(), "GB0000000001", 1)
	if err != nil || s.LastClose != 30 || s.Currency != "GBP" || s.PaymentsCurrency != "EUR" {
		t.Errorf("%v %+v", err, s)
	}
	b["equity/dividends"] = `[{"period":"1999-06-10","dividend":1,"currency":"USD"},{"period":"2026-01-10","dividend":1.2,"currency":"GBX"}]`
	if s, err = answers(t, b).StockSeries(context.Background(), "GB0000000001", 1); err != nil || s.PaymentsCurrency != "" {
		t.Errorf("%v %+v", err, s)
	}
}
