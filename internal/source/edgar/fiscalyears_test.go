package edgar

import "testing"

// The SEC labels a filing's comparative periods with the filing's own year: the fiscal year is read
// from the period's end, and a 52/53-week year that ends in the first days of January is the year before.
func TestFiscalYearsComeFromThePeriodEnd(t *testing.T) {
	for end, want := range map[string]int{"2024-12-31": 2024, "2027-06-30": 2027, "2023-01-01": 2022, "2021-01-03": 2020, "2025-12-28": 2025,
		"2025-02-02": 2025, "2026-01-25": 2026, "2019-09-01": 2019, "": 0} {
		if got := FiscalYearOf(end); got != want {
			t.Errorf("%s: %d, want %d", end, got, want)
		}
	}
	// The year before the newest carries the newest filing's year in the facts document.
	c := CompanyFacts{CIK: 9999904, Facts: map[string]map[string]Concept{Taxonomy: {"Revenues": concept("USD",
		fy("2026-07-01", "2027-06-30", 90e6, 2028, "2028-08-01"), fy("2027-07-01", "2028-06-30", 100e6, 2028, "2028-08-01"),
		Fact{Start: "2028-07-01", End: "2028-09-30", Val: 26e6, FY: 2029, FP: "Q1", Form: "10-Q", Filed: "2028-11-01"},
		Fact{Start: "2028-04-01", End: "2028-06-30", Val: 27e6, FY: 2029, FP: "FY", Form: "10-K", Filed: "2029-08-01"})}}}
	d := c.Statements("2028-12-01")
	if d.Annual[0].FiscalYear != 2027 || d.Annual[1].FiscalYear != 2028 {
		t.Errorf("annual years %d %d", d.Annual[0].FiscalYear, d.Annual[1].FiscalYear)
	}
	// A quarter belongs to the fiscal year that ends after it.
	if q := d.Quarterly; q[0].PeriodEnd != "2028-06-30" || q[0].FiscalYear != 2028 || q[1].FiscalYear != 2029 {
		t.Errorf("quarters %+v", q)
	}
	// A file saved with the old labels reads the same.
	d.Annual[0].FiscalYear, d.Quarterly[0].FiscalYear = 2028, 2029
	d.SetFiscalYears()
	if d.Annual[0].FiscalYear != 2027 || d.Quarterly[0].FiscalYear != 2028 {
		t.Errorf("saved file: %d %d", d.Annual[0].FiscalYear, d.Quarterly[0].FiscalYear)
	}
}
