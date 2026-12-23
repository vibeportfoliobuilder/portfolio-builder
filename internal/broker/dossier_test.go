package broker

// dossier_test.go - the blocks a dossier source hands over: an unknown adjusted value is read as
// unknown and said so, weights are converted to percent (and fractions refused), and an older
// broker.yaml, stock or fund, still loads with no block.

import (
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestAnUnknownAdjustedValueIsReadAsUnknown(t *testing.T) {
	for v, want := range map[string]string{"split": AdjustedSplit, " Total ": AdjustedTotal, "unknown": AdjustedUnknown} {
		if got, ok := (PriceHistory{Adjusted: v}).Adjustment(); !ok || got != want {
			t.Errorf("%q: %s %v", v, got, ok)
		}
	}
	p := &PriceHistory{Meta: Meta{Source: "Test Connector", AsOf: "2030-03-08"}, Interval: "month", Adjusted: "dividends-backadjusted"}
	if got, ok := p.Adjustment(); ok || got != AdjustedUnknown {
		t.Errorf("%s %v", got, ok)
	}
	issues := Blocks{PriceHistory: p}.Check()
	if len(issues) != 1 || !strings.Contains(issues[0], `"dividends-backadjusted" is not split, total or unknown`) {
		t.Errorf("%q", issues)
	}
	// A week's closes are not a monthly series, and a block with no source or date says so.
	issues = Blocks{PriceHistory: &PriceHistory{Interval: "week", Adjusted: "split"}}.Check()
	if strings.Join(issues, "|") != `price_history: no source (the connector that wrote it)|price_history: no as_of|price_history.interval: "week" is not month: the series is not used` {
		t.Errorf("%q", issues)
	}
}

func TestWeightsAreConvertedToPercent(t *testing.T) {
	rows := []Holding{{Name: "Alpha Co", WeightPct: 0.0425}, {Name: "Beta Co", WeightPct: 0.005}}
	h := Holdings{Meta: Meta{Source: "Test Connector", AsOf: "2030-03-08"}, Rows: rows}
	if h.InPercent() {
		t.Fatal("fractions of one read as percent")
	}
	if issues := (Blocks{Holdings: &h}).Check(); len(issues) != 1 || !strings.Contains(issues[0], "sum to 0.0475: fractions of one") {
		t.Errorf("%q", issues)
	}
	h.Rows = WeightsToPercent(rows, 1)
	if h.Rows[0].WeightPct != 4.25 || h.Rows[1].WeightPct != 0.5 || rows[0].WeightPct != 0.0425 || !h.InPercent() {
		t.Errorf("%+v (input %+v)", h.Rows, rows)
	}
	if bp := WeightsToPercent([]Holding{{WeightPct: 425}}, 10000); bp[0].WeightPct != 4.25 {
		t.Errorf("basis points: %+v", bp)
	}
	// Many small weights in percent are percent.
	var many []Holding
	for range 300 {
		many = append(many, Holding{WeightPct: 0.3})
	}
	if !(Holdings{Rows: many}).InPercent() || len((Blocks{Holdings: &Holdings{Meta: h.Meta, Rows: many}}).Check()) != 0 {
		t.Error("300 holdings of 0.3% refused")
	}
}

func TestOldFilesStillLoadWithNoBlocks(t *testing.T) {
	b, err := os.ReadFile("testdata/old_broker.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var s Stock
	if err := yaml.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if !s.Blocks().Empty() || len(s.Blocks().Check()) != 0 {
		t.Errorf("%+v", s.Blocks())
	}
	var e ETF
	if err := yaml.Unmarshal([]byte("as_of: \"2030-03-08\"\nsource: Test Broker\nfund:\n  isin: XX0000000001\n  distribution_policy: distributing\n  ter_pct: 0.2\n"), &e); err != nil {
		t.Fatal(err)
	}
	if !e.Blocks().Empty() {
		t.Errorf("%+v", e.Blocks())
	}
	// A statements block written before units existed loads with units unknown.
	var st Stock
	if err := yaml.Unmarshal([]byte("statements:\n  source: Test Connector\n  as_of: \"2030-03-08\"\n  annual:\n  - period_end: \"2029-12-31\"\n    revenue: 10\n"), &st); err != nil || st.Statements.Units != "" || *st.Statements.Annual[0].Revenue != 10 {
		t.Errorf("%+v %v", st.Statements, err)
	}
}
