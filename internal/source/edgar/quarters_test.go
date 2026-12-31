package edgar

// quarters_test.go - a quarter keeps its number when a later filing repeats it.

import "testing"

func TestAQuarterRepeatedInTheAnnualReportKeepsItsNumber(t *testing.T) {
	q := func(start, end, fp, filed string) Fact {
		return Fact{Start: start, End: end, Val: 1e6, FP: fp, Filed: filed}
	}
	d := CompanyFacts{Facts: map[string]map[string]Concept{Taxonomy: {"Revenues": concept("XTS",
		q("2028-01-01", "2028-03-31", "Q1", "2028-05-05"), q("2028-04-01", "2028-06-30", "Q2", "2028-08-05"), q("2028-07-01", "2028-09-30", "Q3", "2028-11-05"),
		// The annual report lists its four quarters, each under the fiscal period FY.
		q("2028-01-01", "2028-03-31", "FY", "2029-02-10"), q("2028-04-01", "2028-06-30", "FY", "2029-02-10"), q("2028-07-01", "2028-09-30", "FY", "2029-02-10"), q("2028-10-01", "2028-12-31", "FY", "2029-02-10"),
	)}}}.Statements("2029-03-01")
	if len(d.Quarterly) != 4 {
		t.Fatalf("%+v", d.Quarterly)
	}
	for i, r := range d.Quarterly {
		if r.FiscalQuarter != i+1 {
			t.Errorf("%s is quarter %d, want %d", r.PeriodEnd, r.FiscalQuarter, i+1)
		}
	}
}
