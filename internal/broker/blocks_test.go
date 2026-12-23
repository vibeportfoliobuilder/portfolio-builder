package broker

// blocks_test.go - the optional dossier blocks survive a round trip in YAML and JSON, and an
// older broker.yaml decodes with every block absent.

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
)

func testBlocksStock() Stock {
	meta := func(from, to string) Meta {
		return Meta{Source: "Test Connector", Provider: "Test Vendor", AsOf: "2030-03-08", From: from, To: to}
	}
	return Stock{AsOf: "2030-03-08", Source: "Test Broker",
		PriceHistory: &PriceHistory{Meta: meta("2025-01-31", "2030-02-28"), Interval: "month", Adjusted: AdjustedSplit,
			Line:   &Line{Exchange: "TEST", MIC: "XTST", Currency: "XTS"},
			Closes: []DatedClose{{Date: "2025-01-31", Close: 10.5}, {Date: "2030-02-28", Close: 0}}},
		DividendPayments: &DividendPayments{Meta: meta("2029-03-14", "2030-03-14"), Payments: []DividendPayment{
			{ExDate: "2029-03-14", PayDate: "2029-04-01", PerShare: 0.5, Currency: "XTS", Frequency: "quarterly"},
			{ExDate: "2030-03-14", PerShare: 0.52, Currency: "XTS", Estimated: true},
		}},
		Statements: &Statements{Meta: meta("2025-12-31", "2029-12-31"),
			Annual:  []StatementRow{{PeriodEnd: "2029-12-31", FiscalYear: 2029, Currency: "XTS", Revenue: fp(1000), FCF: fp(0), DPS: fp(2)}},
			Interim: []StatementRow{{PeriodEnd: "2029-12-31", FiscalYear: 2029, FiscalQuarter: 4, NetIncome: fp(-3)}}},
		Ratios: &Ratios{Meta: meta("", ""), TTM: map[string]float64{"operating_margin_pct": 21.5},
			Average5Y:   map[string]float64{"operating_margin_pct": 20},
			Trend:       map[string][]YearValue{"roe_pct": {{Year: 2028, Value: 14}, {Year: 2029, Value: 15}}},
			IndustryAvg: map[string]float64{"operating_margin_pct": 12}},
		Estimates: &Estimates{Meta: meta("", ""), Rows: []Estimate{{Metric: "eps", Period: "FY2030", Estimate: fp(2.7), High: fp(3), Low: fp(2.4), N: 12}}},
	}
}

func TestDossierBlocksRoundTrip(t *testing.T) {
	in := testBlocksStock()
	b, err := docfmt.MarshalYAML(in)
	if err != nil {
		t.Fatal(err)
	}
	var out Stock
	if err := yaml.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip changed the file:\n%s", b)
	}
	// The block's meta sits flat beside its rows, and a stated 0 (a close, an FCF) is written.
	for _, want := range []string{"close: 0", "fcf: 0", "adjusted: split"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %q in:\n%s", want, b)
		}
	}
	j, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var back Stock
	if err := json.Unmarshal(j, &back); err != nil || !reflect.DeepEqual(in, back) {
		t.Fatalf("json round trip: %v\n%s", err, j)
	}
	if !strings.Contains(string(j), `"price_history":{"source":"Test Connector"`) {
		t.Errorf("json meta not flat: %s", j)
	}
}

func TestFundBlocksRoundTrip(t *testing.T) {
	in := ETF{AsOf: "2030-03-08", Source: "Test Broker", Fund: &Fund{ISIN: "XX0000000001", DistributionPolicy: "distributing",
		Return5YPct: 31.2, ReturnBasis: ReturnUnknown,
		HoldingsAll: &Holdings{Meta: Meta{Source: "Test Connector", AsOf: "2030-03-08"}, Rows: []Holding{
			{Name: "Alpha Co", Symbol: "ALP", ISIN: "XX0000000002", WeightPct: 4.25}, {Name: "Beta Co", WeightPct: 0.5}}}},
		DividendPayments: &DividendPayments{Meta: Meta{Source: "Test Connector", AsOf: "2030-03-08"},
			Payments: []DividendPayment{{ExDate: "2029-12-12", PayDate: "2029-12-27", PerShare: 0.31, Currency: "XTS"}}},
	}
	b, err := docfmt.MarshalYAML(in)
	if err != nil {
		t.Fatal(err)
	}
	var out ETF
	if err := yaml.Unmarshal(b, &out); err != nil || !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip: %v\n%s", err, b)
	}
}

// An older file has none of the blocks.
func TestOldBrokerFileHasNoBlocks(t *testing.T) {
	b, err := os.ReadFile("testdata/old_broker.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var s Stock
	if err := yaml.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if s.PriceHistory != nil || s.DividendPayments != nil || s.Statements != nil || s.Ratios != nil || s.Estimates != nil {
		t.Fatalf("%+v", s)
	}
}
