package dossier

// second_test.go - a connector's second provider (broker.Blocks.Second): never chosen, compared,
// and its disagreement kept beside the chosen value.

import (
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
)

func TestASecondProviderIsComparedNeverChosen(t *testing.T) {
	q := func(end string, fcf, div float64) broker.StatementRow {
		return broker.StatementRow{PeriodEnd: end, Currency: "XTS", FCF: fp(fcf), OCF: fp(fcf + 10), DividendsPaid: fp(-div), TotalDebt: fp(400)}
	}
	first := &broker.Statements{Meta: broker.Meta{Source: "Test Broker", Provider: "Vendor A", AsOf: "2030-03-08"},
		Interim: []broker.StatementRow{q("2029-03-31", 25, 15), q("2029-06-30", 25, 15), q("2029-09-30", 25, 15), q("2029-12-31", 25, 15)}}
	// The second provider's annual row says a payout of 80% against the first's 60%.
	second := &broker.Statements{Meta: broker.Meta{Source: "Test Research", Provider: "Vendor B", AsOf: "2030-03-08"},
		Annual: []broker.StatementRow{{PeriodEnd: "2029-12-31", FiscalYear: 2029, FCF: fp(100), DividendsPaid: fp(80), TotalDebt: fp(400)}}}
	in := Inputs{Connector: broker.Blocks{Statements: first, Second: &broker.Blocks{Statements: second}, SecondFile: "second.yaml"}, AsOf: asOf}
	r := TrailingRatios(in)[FieldFCFPayout]
	if *r.Value != 60 || r.Origin.By != "Test Broker" || len(r.Origin.SourcesDisagree) != 1 {
		t.Fatalf("%v %+v", *r.Value, r.Origin)
	}
	if d := r.Origin.SourcesDisagree[0]; d.Value != 80 || d.Chosen != 60 || d.Source != "second.yaml statements (fiscal year 2029)" {
		t.Errorf("%+v", d)
	}
	// Agreement within the tolerance flags nothing; with no first statements the second is not used.
	second.Annual[0].DividendsPaid = fp(61)
	if r := TrailingRatios(in)[FieldFCFPayout]; len(r.Origin.SourcesDisagree) != 0 {
		t.Errorf("%+v", r.Origin.SourcesDisagree)
	}
	in.Connector.Statements = nil
	if r := TrailingRatios(in); len(r) != 0 {
		t.Errorf("the second provider was chosen: %+v", r)
	}

	led := Inputs{Connector: broker.Blocks{DividendPayments: ledger(2018, 1), Second: &broker.Blocks{DividendPayments: ledger(2018, 1.2)}, SecondFile: "second.yaml"}, AsOf: asOf}
	l, _ := Dividends(led, 11)
	if l.Origin.By != "Test Connector" || len(l.Origin.SourcesDisagree) != 1 || l.Origin.SourcesDisagree[0].Source != "second.yaml dividend_payments" {
		t.Errorf("%+v", l.Origin)
	}
}
