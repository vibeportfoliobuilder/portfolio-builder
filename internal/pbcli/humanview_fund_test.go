package pbcli

// humanview_fund_test.go - a fund's human view (data/etfs/<T>/human_view.yaml): the fund block
// round-trips, coverage follows covered (a model's rating is never a human view), a stock file is
// untouched by the new block, and pb get reads the fund column across the watchlist.
// Made-up research house, funds and figures.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
)

const modelFundView = `as_of: "2030-03-08"
source: Test Research
covered: false
rating: Silver
commentary:
- title: Process (Test Research's model)
  text: A made-up line.
coverage: quantitative
quantitative:
  rating: Silver
  note: Set by the house's model, not an analyst.
fund:
  medalist: Silver
  medalist_as_of: "2030-02-28"
  people: Above Average
  process: High
  parent: Average
  star_rating: 4
  category: Global Equity Income
  category_index: Test Global High Dividend NR
  sustainability: "3"
`

const analystFundView = `as_of: "2030-03-08"
source: Test Research
covered: true
coverage: analyst
fund:
  medalist: Gold
  medalist_as_of: "2030-01-31"
  people: High
  process: High
  parent: Above Average
`

// stockView is a stock's file as pb writes it (docfmt), with no fund block.
const stockView = `as_of: "2030-03-08"
source: Test Research
covered: true
rating: 4 stars
moat: Wide
moat_trend: Stable
fair_value: 61.5
fair_value_currency: XTS
uncertainty: Medium
bull_case:
- A made-up point.
`

func TestFundViewRoundTripsAndCoverage(t *testing.T) {
	var hv HumanView
	if err := yaml.Unmarshal([]byte(modelFundView), &hv); err != nil {
		t.Fatal(err)
	}
	want := &FundView{Medalist: "Silver", MedalistAsOf: "2030-02-28", People: "Above Average", Process: "High", Parent: "Average",
		StarRating: 4, Category: "Global Equity Income", CategoryIndex: "Test Global High Dividend NR", Sustainability: "3"}
	if !reflect.DeepEqual(hv.Fund, want) {
		t.Fatalf("fund block: %+v", hv.Fund)
	}
	// A model's Medalist: not covered, the rating under quantitative, the fund block filled anyway.
	if hv.IsCovered() || hv.Quantitative == nil || hv.Quantitative.Rating != "Silver" {
		t.Errorf("model rating counted as a human view: covered=%v quantitative=%+v", hv.IsCovered(), hv.Quantitative)
	}
	b, err := docfmt.MarshalYAML(hv)
	if err != nil {
		t.Fatal(err)
	}
	var back HumanView
	if err := yaml.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(hv, back) {
		t.Fatalf("round trip: %v\n%s", err, b)
	}
	var an HumanView
	if err := yaml.Unmarshal([]byte(analystFundView), &an); err != nil {
		t.Fatal(err)
	}
	if !an.IsCovered() || an.Fund == nil || an.Fund.Medalist != "Gold" {
		t.Errorf("analyst Medalist: covered=%v %+v", an.IsCovered(), an.Fund)
	}
	// A fund rating with no covered key is not taken for an analyst's.
	var bare HumanView
	_ = yaml.Unmarshal([]byte("as_of: x\nsource: t\nfund: {medalist: Bronze}\n"), &bare)
	if bare.IsCovered() {
		t.Error("a fund rating without covered: true counted as covered")
	}
}

func TestStockViewUnchangedByTheFundBlock(t *testing.T) {
	var hv HumanView
	if err := yaml.Unmarshal([]byte(stockView), &hv); err != nil {
		t.Fatal(err)
	}
	b, err := docfmt.MarshalYAML(hv)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != stockView || hv.Fund != nil {
		t.Errorf("re-marshalled stock file differs:\n%s", b)
	}
}

// fundViewData is a watchlist of one stock and one ETF, each with a human view.
func fundViewData(t *testing.T) string {
	t.Helper()
	data := getData(t)
	write := func(rel, body string) {
		if err := os.WriteFile(filepath.Join(data, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("watchlist.yaml", "as_of: x\nsource: t\nitems:\n  - {ticker: PLAIN, kind: stock}\n  - {ticker: FUND, kind: etf}\n")
	write("stocks/PLAIN/human_view.yaml", stockView)
	write("etfs/FUND/human_view.yaml", modelFundView)
	return data
}

func TestGetWatchlistReadsTheFundColumn(t *testing.T) {
	data := fundViewData(t)
	md := run(t, data, "get", "--watchlist", "human_view.yaml", "fund.medalist", "--md")
	if !strings.Contains(md, "| PLAIN | – |") || !strings.Contains(md, "| FUND | Silver |") {
		t.Errorf("one row per name, the stock with –:\n%s", md)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(run(t, data, "get", "--watchlist", "human_view.yaml", "fund.medalist", "covered")), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("%v %v", err, rows)
	}
	if v := rows[1]["values"].(map[string]any); v["fund.medalist"] != "Silver" || v["covered"] != false {
		t.Errorf("FUND: %v", v)
	}
}
