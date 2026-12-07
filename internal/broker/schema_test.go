package broker

// schema_test.go - the optional consensus and earnings fields survive a round trip, keep their
// order, and an older broker.yaml without them decodes and re-encodes unchanged.

import (
	"fmt"
	"os"
	"reflect"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
)

func fp(v float64) *float64 { return &v }

func TestConsensusFieldsRoundTrip(t *testing.T) {
	in := Stock{AsOf: "2030-03-08", Source: "Test Broker", Company: &Company{
		InstrumentID: "i-test", Symbol: "TSTC", Name: "Testco",
		RatingCounts:        &RatingCounts{Date: "2030-03-04", Buy: 16, Hold: 5, Sell: 0},
		RatingCountsYearAgo: &RatingCounts{Date: "2029-03-02", Buy: 14, Hold: 10, Sell: 1},
		EPS: []EPSPeriod{
			{FiscalYear: 2028, Period: "FY", Actual: fp(2.4), Estimate: fp(2.3), SurprisePct: fp(4.35)},
			{FiscalYear: 2029, Period: "Q4", Actual: fp(0.6), Estimate: fp(0.62), SurprisePct: fp(-3.23)},
			{FiscalYear: 2029, Period: "FY", Actual: fp(2.5), Estimate: fp(2.55)},
			{FiscalYear: 2030, Period: "Q1", Estimate: fp(0.66)},
			{FiscalYear: 2030, Period: "FY", Estimate: fp(2.7)},
		},
	}}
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
	// A zero sell count is a real count and is written; a period not yet reported has no actual.
	if !reflect.DeepEqual(out.Company.RatingCounts, &RatingCounts{Date: "2030-03-04", Buy: 16, Hold: 5}) || out.Company.EPS[3].Actual != nil {
		t.Errorf("%+v %+v", out.Company.RatingCounts, out.Company.EPS[3])
	}
	for i, want := range []string{"2028 FY", "2029 Q4", "2029 FY", "2030 Q1", "2030 FY"} {
		p := out.Company.EPS[i]
		if got := fmt.Sprintf("%d %s", p.FiscalYear, p.Period); got != want {
			t.Errorf("eps[%d] = %s, want %s", i, got, want)
		}
	}
}

// An older broker.yaml (no counts, no EPS rows) decodes with the new fields absent and is written
// back byte for byte.
func TestOldBrokerFileStillDecodes(t *testing.T) {
	b, err := os.ReadFile("testdata/old_broker.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var s Stock
	if err := yaml.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	co := s.Company
	if co == nil || co.TargetMean != 61.5 || co.RatingCounts != nil || co.RatingCountsYearAgo != nil || co.EPS != nil || len(s.Events) != 1 {
		t.Fatalf("%+v", s)
	}
	out, err := docfmt.MarshalYAML(s)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(b) {
		t.Errorf("re-encoded file differs:\n%s", out)
	}
}
