package edgar

// statements_test.go - edgar_facts.yaml rows from made-up companyfacts: us-gaap tag precedence per
// period, an ifrs-full (20-F) filer in its own currency, an empty units object, dps per fiscal year,
// balances on the rows' period ends, the computed fcf and net debt, and quarters.

import (
	"encoding/json"
	"testing"
)

func fy(start, end string, val float64, fy int, filed string) Fact {
	return Fact{Start: start, End: end, Val: val, FY: fy, FP: "FY", Form: "10-K", Filed: filed}
}

func concept(unit string, fs ...Fact) Concept {
	return Concept{Units: map[string]FactList{unit: fs}}
}

func TestStatementsTakeTheFirstTagPerPeriodAndNameIt(t *testing.T) {
	c := CompanyFacts{CIK: 9999902, EntityName: "Testco Inc", Facts: map[string]map[string]Concept{Taxonomy: {
		// 2027 under both tags: the first in the list wins; 2028 only under the second.
		"Revenues": concept("USD", fy("2027-01-01", "2027-12-31", 1_000e6, 2027, "2028-02-10")),
		"RevenueFromContractWithCustomerExcludingAssessedTax": concept("USD",
			fy("2027-01-01", "2027-12-31", 999e6, 2027, "2028-02-10"),
			fy("2028-01-01", "2028-12-31", 1_100e6, 2028, "2029-02-10")),
		"NetCashProvidedByUsedInOperatingActivities": concept("USD",
			fy("2027-01-01", "2027-12-31", 300e6, 2027, "2028-02-10"),
			// restated in the next 10-K: the later filing wins, and the period keeps fiscal year 2027
			fy("2027-01-01", "2027-12-31", 310e6, 2028, "2029-02-10"),
			fy("2028-01-01", "2028-12-31", 320e6, 2028, "2029-02-10")),
		"PaymentsToAcquirePropertyPlantAndEquipment": concept("USD", fy("2028-01-01", "2028-12-31", 70e6, 2028, "2029-02-10")),
		"LongTermDebt":                          concept("USD", Fact{End: "2028-12-31", Val: 500e6, FY: 2028, FP: "FY", Form: "10-K", Filed: "2029-02-10"}),
		"CashAndCashEquivalentsAtCarryingValue": concept("USD", Fact{End: "2028-12-31", Val: 120e6, FY: 2028, FP: "FY", Form: "10-K", Filed: "2029-02-10"}),
		"CommonStockDividendsPerShareDeclared": concept("USD/shares",
			fy("2027-01-01", "2027-12-31", 1.5, 2027, "2028-02-10"),
			fy("2028-01-01", "2028-12-31", 1.6, 2028, "2029-02-10"),
			Fact{Start: "2028-10-01", End: "2028-12-31", Val: 0.4, FY: 2028, FP: "FY", Form: "10-K", Filed: "2029-02-10"}),
		// Declared and never reported: the object form of units.
		"OperatingIncomeLoss": {Units: map[string]FactList{"USD": nil}},
	}}}
	d := c.Statements("2029-03-01")
	if len(d.Annual) != 2 {
		t.Fatalf("annual %+v", d.Annual)
	}
	y27, y28 := d.Annual[0], d.Annual[1]
	if *y27.Revenue != 1000 || *y28.Revenue != 1100 || y27.FiscalYear != 2027 || y28.FiscalYear != 2028 {
		t.Errorf("revenue %+v %+v", y27, y28)
	}
	if *y27.OCF != 310 || y27.FCF != nil || *y28.FCF != 250 || *y28.NetDebt != 380 || y27.TotalDebt != nil {
		t.Errorf("ocf/fcf/net debt %+v %+v", y27, y28)
	}
	if *y27.DPS != 1.5 || *y28.DPS != 1.6 || y28.Currency != "USD" || y28.DPSCurrency != "" || y27.OpIncome != nil {
		t.Errorf("dps %+v %+v", y27, y28)
	}
	rev := d.Tags["revenue"]
	if len(rev) != 2 || rev[0].Tag != "Revenues" || rev[0].To != "2027-12-31" || rev[1].Tag != "RevenueFromContractWithCustomerExcludingAssessedTax" || rev[1].From != "2028-12-31" {
		t.Errorf("revenue tags %+v", rev)
	}
	if d.Tags["fcf"][0].Tag != ComputedFCF || d.Tags["dps"][0].Tag != "CommonStockDividendsPerShareDeclared" {
		t.Errorf("tags %+v", d.Tags)
	}
	if len(d.Quarterly) != 1 || d.Quarterly[0].FiscalQuarter != 4 || *d.Quarterly[0].DPS != 0.4 {
		t.Errorf("quarters %+v", d.Quarterly)
	}
}

func TestStatementsOfAnIFRSFilerInItsOwnCurrency(t *testing.T) {
	raw := `{"cik": 9999903, "entityName": "Testco Overseas plc", "facts": {"ifrs-full": {
	  "Revenue": {"units": {"XTS": [{"start": "2027-01-01", "end": "2027-12-31", "val": 2500000000, "fy": 2027, "fp": "FY", "form": "20-F", "filed": "2028-04-20"}]}},
	  "ProfitLossAttributableToOwnersOfParent": {"units": {"XTS": [{"start": "2027-01-01", "end": "2027-12-31", "val": -40000000, "fy": 2027, "fp": "FY", "form": "20-F", "filed": "2028-04-20"}]}},
	  "DividendsRecognisedAsDistributionsToOwnersPerShare": {"units": {"USD/shares": [{"start": "2027-01-01", "end": "2027-12-31", "val": 0.75, "fy": 2027, "fp": "FY", "form": "20-F", "filed": "2028-04-20"}]}},
	  "Borrowings": {"units": {"XTS": {}}}
	}}}`
	var c CompanyFacts
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	d := c.Statements("2028-05-01")
	if len(d.Annual) != 1 || len(d.Gaps) != 0 {
		t.Fatalf("%+v", d)
	}
	r := d.Annual[0]
	if r.Currency != "XTS" || *r.Revenue != 2500 || *r.NetIncome != -40 || *r.DPS != 0.75 || r.DPSCurrency != "USD" || r.TotalDebt != nil {
		t.Errorf("%+v", r)
	}
	if s := d.Tags["revenue"]; len(s) != 1 || s[0].Taxonomy != TaxonomyIFRS || s[0].Unit != "XTS" {
		t.Errorf("tags %+v", d.Tags)
	}
}

// Some foreign filers tag only the dividend paid per share; the distributions' own tag wins where both are.
func TestTheDividendPaidPerShareIsReadWhereItIsTheOnlyOne(t *testing.T) {
	year := func(y string, v string) string {
		return `{"start": "` + y + `-01-01", "end": "` + y + `-12-31", "val": ` + v + `, "fp": "FY", "form": "20-F", "filed": "2028-04-20"}`
	}
	raw := `{"cik": 9999905, "entityName": "Testco Overseas plc", "facts": {"ifrs-full": {
	  "DividendsRecognisedAsDistributionsToOwnersPerShare": {"units": {"USD/shares": [` + year("2027", "0.75") + `]}},
	  "DividendsPaidOrdinarySharesPerShare": {"units": {"USD/shares": [` + year("2026", "0.7") + `,` + year("2027", "0.9") + `]}}
	}}}`
	var c CompanyFacts
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	d := c.Statements("2028-05-01")
	if len(d.Annual) != 2 || d.Annual[0].DPS == nil || *d.Annual[0].DPS != 0.7 || *d.Annual[1].DPS != 0.75 || d.Annual[0].Currency != "USD" {
		t.Errorf("%+v", d.Annual)
	}
}

func TestStatementsOfAFilerWithNoFieldTaggedIsAGap(t *testing.T) {
	d := CompanyFacts{CIK: 1, Facts: map[string]map[string]Concept{Taxonomy: {"SomethingElse": concept("USD", fy("2027-01-01", "2027-12-31", 1, 2027, "2028-02-01"))}}}.Statements("2028-03-01")
	if len(d.Annual) != 0 || len(d.Gaps) != 1 || d.Tags != nil {
		t.Errorf("%+v", d)
	}
}
