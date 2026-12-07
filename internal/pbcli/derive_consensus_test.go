package pbcli

// derive_consensus_test.go - pb derive carries the broker's buy/hold/sell split, its change against
// a year ago and the EPS figures, and nothing at all when the broker states none of them.

import (
	"os"
	"path/filepath"
	"testing"
)

const consensusBroker = `as_of: "2030-03-08"
source: Test Broker
instrument: {id: i-plain, symbol: PLAIN, name: Plainco, exchange: XTEST, mic: XTST, currency: XTS, issue_type: COMMON, key: plain}
company:
  instrument_id: i-plain
  symbol: PLAIN
  name: Plainco
  issue_type: COMMON
  target_mean: 12.5
  target_analysts: 23
  rating_counts: {date: "2030-03-04", buy: 16, hold: 5, sell: 2}
  rating_counts_year_ago: {date: "2029-03-02", buy: 14, hold: 10, sell: 1}
  eps:
  - {fiscal_year: 2025, period: FY, actual: 0.9, estimate: 1.0}
  - {fiscal_year: 2026, period: FY, actual: 1.1, estimate: 1.0}
  - {fiscal_year: 2027, period: FY, actual: 1.2, estimate: 1.2}
  - {fiscal_year: 2028, period: FY, actual: 1.1, estimate: 1.3}
  - {fiscal_year: 2029, period: Q4, actual: 0.4, estimate: 0.3}
  - {fiscal_year: 2029, period: FY, actual: 1.4, estimate: 1.35}
  - {fiscal_year: 2030, period: Q1, estimate: 0.38}
  - {fiscal_year: 2030, period: FY, estimate: 1.52}
  - {fiscal_year: 2031, period: FY, estimate: 1.7}
`

func deriveWithBroker(t *testing.T, brokerYAML string) Derived {
	t.Helper()
	data := getData(t)
	if brokerYAML != "" {
		if err := os.WriteFile(filepath.Join(data, "stocks", "PLAIN", "broker.yaml"), []byte(brokerYAML), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(t, data, "derive", "PLAIN")
	var d Derived
	readYAMLFile(t, filepath.Join(data, "stocks", "PLAIN", "derived.yaml"), &d)
	return d
}

func TestDeriveCarriesTheConsensusSplit(t *testing.T) {
	c := deriveWithBroker(t, consensusBroker).BrokerConsensus
	if c == nil || c.Buy == nil || *c.Buy != 16 || *c.Hold != 5 || *c.Sell != 2 || c.RatingsAsOf != "2030-03-04" || c.Analysts != 23 {
		t.Fatalf("%+v", c)
	}
	// 16 of 23 (69.6%) against 14 of 25 (56.0%): +13.6 pp.
	if c.BuyShareChangePP == nil || *c.BuyShareChangePP != 13.6 || c.YearAgoAsOf != "2029-03-02" {
		t.Errorf("change %v as of %q", c.BuyShareChangePP, c.YearAgoAsOf)
	}
	// The first fiscal year not yet reported; quarters are not years.
	if c.EPSNextEstimate == nil || *c.EPSNextEstimate != 1.52 || c.EPSNextFiscalYear != 2030 {
		t.Errorf("next estimate %v for %d", c.EPSNextEstimate, c.EPSNextFiscalYear)
	}
	// 2026–2029: 1.1 ≥ 1.0, 1.2 ≥ 1.2, 1.1 < 1.3, 1.4 ≥ 1.35; 2025 is a fifth year back.
	if c.EPSBeatsLast4Y == nil || *c.EPSBeatsLast4Y != 3 || c.EPSYearsCompared != 4 {
		t.Errorf("beats %v of %d", c.EPSBeatsLast4Y, c.EPSYearsCompared)
	}
}

func TestDeriveWithoutTheNewFieldsWritesNoneOfThem(t *testing.T) {
	old := `as_of: "2030-03-08"
source: Test Broker
instrument: {id: i-plain, symbol: PLAIN, name: Plainco, exchange: XTEST, mic: XTST, currency: XTS, issue_type: COMMON, key: plain}
company: {instrument_id: i-plain, symbol: PLAIN, name: Plainco, issue_type: COMMON, target_mean: 12.5, target_analysts: 9, rating_mean: 2.2}
`
	c := deriveWithBroker(t, old).BrokerConsensus
	if c == nil || c.TargetMean != 12.5 {
		t.Fatalf("%+v", c)
	}
	if c.Buy != nil || c.Hold != nil || c.Sell != nil || c.BuyShareChangePP != nil || c.EPSNextEstimate != nil || c.EPSBeatsLast4Y != nil || c.RatingsAsOf != "" {
		t.Errorf("figures the broker did not state: %+v", c)
	}
	// Counts without a year-ago month give no change.
	c = brokerConsensusOf(t, "rating_counts: {date: \"2030-03-04\", buy: 0, hold: 3, sell: 0}")
	if c.Buy == nil || *c.Buy != 0 || c.BuyShareChangePP != nil {
		t.Errorf("no year ago: %+v", c)
	}
}

func brokerConsensusOf(t *testing.T, companyYAML string) *TargetSummary {
	t.Helper()
	b := "as_of: x\nsource: t\ninstrument: {id: i, symbol: PLAIN, name: P, exchange: X, mic: X, currency: XTS, issue_type: COMMON, key: p}\ncompany:\n  " + companyYAML + "\n"
	return deriveWithBroker(t, b).BrokerConsensus
}
