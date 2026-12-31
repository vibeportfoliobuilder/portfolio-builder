package edgar

// figures_test.go - every line of a made-up filer's tagged facts, each tag of each line, the windows
// that make a fact a quarter or a year, FFO and AFFO by their parts, and every filing deadline.

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func day(end string, val float64, filed string) Fact {
	return Fact{End: end, Val: val, FP: "FY", Form: "10-K", Filed: filed}
}

func show(p *float64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%g", *p)
}

// Each tag alone fills its line, in the line's unit; of two tags the one listed first does.
func TestEveryTagOfEveryLine(t *testing.T) {
	for _, ft := range StatementFields {
		unit, in := "XTS", 5e6
		switch ft.Kind {
		case kindPerShare:
			unit, in = "XTS/shares", 5
		case kindShares:
			unit = "shares"
		}
		facts := func(tags map[string]float64) map[string]map[string]Concept {
			out := map[string]map[string]Concept{Taxonomy: {}, TaxonomyIFRS: {}}
			// A flow makes the row a balance is attached to.
			out[Taxonomy]["OperatingIncomeLoss"] = concept("XTS", fy("2027-01-01", "2027-12-31", 5e6, 2027, "2028-02-10"))
			for tag, times := range tags {
				tax, name, _ := strings.Cut(tag, ":")
				f := fy("2027-01-01", "2027-12-31", in*times, 2027, "2028-02-10")
				if ft.Kind == kindBalance {
					f = day("2027-12-31", in*times, "2028-02-10")
				}
				out[tax][name] = concept(unit, f)
			}
			return out
		}
		read := func(tags map[string]float64) string {
			d := CompanyFacts{Facts: facts(tags)}.Statements("2028-03-01")
			if len(d.Annual) != 1 || len(d.Quarterly) != 0 {
				return fmt.Sprintf("%+v", d)
			}
			return show(d.Annual[0].Field(ft.Field))
		}
		var all []string
		for _, tag := range ft.USGAAP {
			all = append(all, Taxonomy+":"+tag)
		}
		for _, tag := range ft.IFRS {
			all = append(all, TaxonomyIFRS+":"+tag)
		}
		for i, tag := range all {
			if got := read(map[string]float64{tag: 1}); got != "5" {
				t.Errorf("%s from %s: %s", ft.Field, tag, got)
			}
			if i > 0 {
				if got := read(map[string]float64{tag: 1, all[i-1]: 2}); got != "10" {
					t.Errorf("%s: %s is listed before %s and did not win: %s", ft.Field, all[i-1], tag, got)
				}
			}
		}
	}
	if (FactRow{}).Field("ebit") != nil {
		t.Error("a line there is none of")
	}
}

func TestAFilersYearsAndQuarters(t *testing.T) {
	q := func(start, end, fp, filed string, val float64) Fact {
		return Fact{Start: start, End: end, Val: val, FP: fp, Form: "10-Q", Filed: filed}
	}
	// A year to the end of September: the quarter to December 2027 is the first of fiscal 2028.
	c := CompanyFacts{CIK: 7, EntityName: "Test Kiln", Facts: map[string]map[string]Concept{Taxonomy: {
		"Revenues": concept("XTS",
			fy("2026-10-01", "2027-09-30", 400e6, 2027, "2027-11-10"),
			fy("2026-10-01", "2027-09-30", 404e6, 2028, "2028-11-10"), // restated a year later
			q("2027-07-01", "2027-09-30", "FY", "2027-11-10", 110e6),
			q("2027-10-01", "2027-12-31", "Q2", "2028-05-08", 101e6), // repeated in a later report
			q("2027-10-01", "2027-12-31", "Q1", "2028-02-08", 100e6),
			q("2028-01-01", "2028-03-31", "Q2", "2028-05-08", 90e6),
			q("2027-10-01", "2028-03-31", "Q2", "2028-05-08", 190e6), // half a year is neither
			q("2028-04-01", "2028-06-30", "Q3", "2028-08-08", 95e6),
			q("bad", "2028-07-31", "Q3", "2028-08-08", 95e6)),
		"NetCashProvidedByUsedInOperatingActivities": concept("XTS", fy("2026-10-01", "2027-09-30", 60e6, 2027, "2027-11-10")),
		"PaymentsToAcquirePropertyPlantAndEquipment": concept("XTS", fy("2026-10-01", "2027-09-30", -25e6, 2027, "2027-11-10")), // a sign some filers write
		"LongTermDebt":                          concept("XTS", day("2027-09-30", 90e6, "2027-11-10"), day("2027-12-31", 80e6, "2028-02-08"), day("2020-09-30", 1, "2020-11-10")),
		"CashAndCashEquivalentsAtCarryingValue": concept("XTS", day("2027-09-30", 100e6, "2027-11-10"), day("2027-12-31", 30e6, "2028-02-08")),
		"CommonStockDividendsPerShareDeclared":  {Units: map[string]FactList{"XTS/shares": {fy("2026-10-01", "2027-09-30", 1.25, 2027, "2027-11-10")}, "pure": {day("x", 1, "x"), day("y", 1, "x")}}},
	}}}
	d := c.Statements("2028-09-01")
	line := func(r FactRow) string {
		return fmt.Sprintf("%s FY%d Q%d %s rev %s fcf %s debt %s cash %s net %s dps %s%s", r.PeriodEnd, r.FiscalYear, r.FiscalQuarter, r.Currency, show(r.Revenue), show(r.FCF), show(r.TotalDebt), show(r.Cash), show(r.NetDebt), show(r.DPS), r.DPSCurrency)
	}
	var got []string
	for _, r := range append(append([]FactRow(nil), d.Annual...), d.Quarterly...) {
		got = append(got, line(r))
	}
	want := []string{
		"2027-09-30 FY2027 Q0 XTS rev 404 fcf 35 debt 90 cash 100 net -10 dps 1.25",
		"2027-09-30 FY2027 Q4 XTS rev 110 fcf - debt 90 cash 100 net -10 dps -",
		"2027-12-31 FY2028 Q1 XTS rev 101 fcf - debt 80 cash 30 net 50 dps -",
		"2028-03-31 FY2028 Q2 XTS rev 90 fcf - debt - cash - net - dps -",
		"2028-06-30 FY2028 Q3 XTS rev 95 fcf - debt - cash - net - dps -",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if d.CIK != 7 || d.Name != "Test Kiln" || d.Units != FactsUnits || len(d.Gaps) != 0 {
		t.Errorf("%+v", d)
	}
	if s := d.Tags["revenue"]; len(s) != 1 || s[0] != (TagSpan{Tag: "Revenues", Taxonomy: Taxonomy, Unit: "XTS", From: "2027-09-30", To: "2028-06-30", Periods: 5}) {
		t.Errorf("revenue: %+v", s)
	}
	if s := d.Tags["total_debt"]; len(s) != 1 || s[0].Periods != 2 || s[0].From != "2027-09-30" || s[0].To != "2027-12-31" {
		t.Errorf("total debt: %+v", s)
	}
	if len(d.Tags["fcf"]) != 1 || len(d.Tags["net_debt"]) != 1 || d.Tags["net_debt"][0].Tag != ComputedNetDebt || len(d.Tags["ocf"]) != 1 {
		t.Errorf("%+v", d.Tags)
	}
}

func TestHowLongAYearAndAQuarterAre(t *testing.T) {
	for days, want := range map[int]string{79: "- -", 80: "quarter -", 100: "quarter -", 101: "- -", 349: "- -", 350: "- year", 380: "- year", 381: "- -"} {
		start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
		f := Fact{Start: "2027-01-01", End: start.AddDate(0, 0, days).Format(time.DateOnly)}
		got := []string{"-", "-"}
		if f.quarter() {
			got[0] = "quarter"
		}
		if f.annual() {
			got[1] = "year"
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%d days: %v, want %s", days, got, want)
		}
	}
	for _, f := range []Fact{{Start: "2027-01-01"}, {End: "2027-12-31"}} {
		if f.quarter() || f.annual() {
			t.Errorf("%+v", f)
		}
	}
}

func TestFFOByItsParts(t *testing.T) {
	yr := func(y string, v float64) Fact { return fy(y+"-01-01", y+"-12-31", v, 0, "2030-02-01") }
	for _, dep := range ffoLines[1].tags {
		for _, imp := range ffoLines[2].tags {
			for _, gain := range ffoLines[3].tags {
				got, _ := FundsFromOperations(CompanyFacts{Facts: map[string]map[string]Concept{Taxonomy: {
					"NetIncomeLoss": concept("USD", yr("2028", 100), yr("2029", 110), yr("2027", 90)),
					dep:             concept("USD", yr("2028", 50), yr("2029", 55)), // none for 2027
					imp:             concept("USD", yr("2029", 7)),
					gain:            concept("USD", yr("2028", 20), yr("2029", -4)), // a loss adds back
				}}})
				if len(got) != 2 || got["2028-12-31"].FFO != 130 || got["2029-12-31"].FFO != 176 || len(got["2029-12-31"].Lines) != 4 || got["2029-12-31"].PeriodEnd != "2029-12-31" {
					t.Fatalf("%s, %s, %s: %+v", dep, imp, gain, got)
				}
			}
		}
	}
	for _, ni := range ffoLines[0].tags {
		got, notes := FundsFromOperations(CompanyFacts{Facts: map[string]map[string]Concept{Taxonomy: {ni: concept("USD", yr("2028", 100)), "Depreciation": concept("USD", yr("2028", 50))}}})
		if got["2028-12-31"].FFO != 150 || len(notes) != 2 || !strings.Contains(notes[1], "impairments and the gains on property sales line") {
			t.Errorf("%s: %+v %q", ni, got, notes)
		}
	}
}

func TestAFFOIsReadInTheScaleTheFFOProves(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		ffo, want  float64
	}{
		{"in thousands", "AFFO\n$\n\n420,500\n", 500e6, 420.5e6},
		{"in millions", "Adjusted funds from operations (2)\n(—)\n$ 420.5", 500e6, 0}, // a cell that is no figure ends the search
		{"in millions, plain", "Diluted AFFO\n$ 420.5", 500e6, 420.5e6},
		{"in dollars", "AFFO\n420500000", 500e6, 420.5e6},
		{"at 40% of FFO", "AFFO\n200", 500e6, 200e6},
		{"under it", "AFFO\n199", 500e6, 0},
		{"at 160%", "AFFO\n800", 500e6, 800e6},
		{"over it", "AFFO\n801", 500e6, 0},
		{"per share", "AFFO per share\n420.5", 500e6, 0},
		{"the total after a per-share line", "AFFO per diluted share\n4.2\nAFFO\n420.5", 500e6, 420.5e6},
		{"four lines on", "AFFO\n\n$\n\n420.5", 500e6, 420.5e6},
		{"five lines on", "AFFO\n\n$\n\n\n420.5", 500e6, 0},
		{"no FFO to check against", "AFFO\n420.5", 0, 0},
	} {
		if got, head, ok := ReadAFFO(tc.text, tc.ffo); got != tc.want || ok != (tc.want > 0) || ok && !strings.Contains(strings.ToLower(head), "a") {
			t.Errorf("%s: %v %q %v, want %v", tc.name, got, head, ok, tc.want)
		}
	}
}

func filings(rows ...[3]string) Submissions { // form, filed, period
	s := Submissions{CIK: 1}
	r := &s.Filings.Recent
	for i, x := range rows {
		r.Form, r.FilingDate, r.ReportDate = append(r.Form, x[0]), append(r.FilingDate, x[1]), append(r.ReportDate, x[2])
		r.AccessionNumber = append(r.AccessionNumber, fmt.Sprintf("0000000001-29-%06d", i))
	}
	return s
}

func TestEveryFilingDeadline(t *testing.T) {
	const large, accelerated, other = "Large accelerated filer", "Accelerated filer", "Non-accelerated filer"
	// The report after the one for `last`, the fiscal year ending in December.
	for _, tc := range []struct {
		name, category, last string
		notice               [][3]string
		form, due            string
	}{
		{"a large filer's quarter", large, "2029-03-31", nil, Form10Q, "2029-08-09"}, // 40 days
		{"an accelerated filer's quarter", accelerated, "2029-03-31", nil, Form10Q, "2029-08-09"},
		{"another's quarter", other, "2029-03-31", nil, Form10Q, "2029-08-14"}, // 45
		{"no category: the longest", "", "2029-03-31", nil, Form10Q, "2029-08-14"},
		{"a large filer's year", large, "2029-09-30", nil, Form10K, "2030-03-01"},              // 60
		{"an accelerated filer's year", accelerated, "2029-09-30", nil, Form10K, "2030-03-18"}, // 75 days is Saturday the 16th
		{"another's year", other, "2029-09-30", nil, Form10K, "2030-04-01"},                    // 90 days is Sunday the 31st
		{"a quarter with a notice", large, "2029-03-31", [][3]string{{"NT 10-Q", "2029-08-10", "2029-06-30"}}, Form10Q, "2029-08-14"},
		{"a year with a notice", large, "2029-09-30", [][3]string{{"NT 10-K", "2030-03-02", ""}}, Form10K, "2030-03-18"}, // Saturday the 16th
		{"a notice for another period", large, "2029-03-31", [][3]string{{"NT 10-Q", "2029-05-10", "2029-03-31"}}, Form10Q, "2029-08-09"},
		{"an undated notice filed before", large, "2029-03-31", [][3]string{{"NT 10-Q", "2029-06-30", ""}}, Form10Q, "2029-08-09"},
		{"a notice for the other report", large, "2029-03-31", [][3]string{{"NT 10-K", "2029-08-10", "2029-06-30"}}, Form10Q, "2029-08-09"},
	} {
		s := filings(append(tc.notice, [3]string{Form10Q, "2029-05-05", tc.last}, [3]string{Form10K, "2029-02-20", "2028-12-31"}, [3]string{Form8K, "2029-12-30", "2029-12-30"})...)
		s.FYEnd, s.Category = "1231", tc.category
		due := ymd(tc.due)
		if l, late := s.LateReport(due); late {
			t.Errorf("%s: late on %s: %+v", tc.name, tc.due, l)
		}
		l, late := s.LateReport(due.AddDate(0, 0, 1))
		if !late || l.Form != tc.form || !l.Due.Equal(due) || (l.Notice != nil) != strings.Contains(l.DueBasis, "plus ") {
			t.Errorf("%s: %+v, want %s due %s", tc.name, l, tc.form, tc.due)
		}
	}
	if _, late := filings([3]string{Form8K, "2029-12-30", "2029-12-30"}).LateReport(ymd("2039-01-01")); late {
		t.Error("a filer of neither report")
	}
	// No stated year end: a year after the last 10-K's period is one.
	s := filings([3]string{Form10K, "2029-02-20", "2028-12-31"}, [3]string{Form10Q, "2029-11-05", "2029-09-30"})
	if l, late := s.LateReport(ymd("2030-06-01")); !late || l.Form != Form10K || l.PeriodEnd.Format(time.DateOnly) != "2029-12-31" {
		t.Errorf("%+v", l)
	}
	for _, bad := range []string{"", "1331", "0032", "0100", "12", "x231"} {
		if _, _, ok := monthDay(bad); ok {
			t.Errorf("%q is a year end", bad)
		}
	}
}

func TestWhichFilingCoversAPeriod(t *testing.T) {
	s := filings([3]string{Form10Q, "2029-05-05", "2029-03-31"}, [3]string{Form10Q, "2030-01-30", "2029-12-31"}, [3]string{Form10K, "2030-02-20", "2029-12-31"}, [3]string{Form10K + "/A", "2030-04-20", "2029-12-31"}, [3]string{Form8K, "2030-05-01", "2029-12-31"})
	for period, want := range map[string]string{"2029-12-31": "10-K/A", "2030-01-05": "10-K/A", "2030-01-06": "", "2029-03-28": "10-Q"} {
		if f, ok := s.FiledFor(ymd(period)); f.Form != want || ok != (want != "") {
			t.Errorf("%s: %q, want %q", period, f.Form, want)
		}
	}
	if len(s.Recent(Form10Q, 1)) != 1 || len(s.Recent(Form10Q, 9)) != 2 || s.Recent(Form10K, 9)[0].Form != "10-K/A" {
		t.Error("the latest filings of a form")
	}
	got := s.Since(ymd("2030-02-20"), 2, Form10K, Form8K)
	if len(got) != 2 || got[0].Form != Form8K || got[1].Form != "10-K/A" || len(s.Since(ymd("2030-02-20"), -1, Form10K, Form8K)) != 3 {
		t.Errorf("%+v", got)
	}
	// A row that lacks its date or its number is dropped, and no list is read past its shortest column.
	s.Filings.Recent.FilingDate[0], s.Filings.Recent.AccessionNumber[1] = "", " "
	s.Filings.Recent.Form = append(s.Filings.Recent.Form, Form10K)
	if len(s.Rows()) != 3 {
		t.Errorf("%+v", s.Rows())
	}
	if m := MergeFilings(s.Rows()[1:], s.Rows()); len(m) != 3 || m[0].Form != Form8K {
		t.Errorf("%+v", m)
	}
}
