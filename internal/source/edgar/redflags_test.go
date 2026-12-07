package edgar

// redflags_test.go - the late-filing notice is its own form, the red-flag table reads EDGAR's item
// lists, and the next period and its deadline come out right around month ends and weekends.

import (
	"slices"
	"testing"
	"time"
)

func ymd(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

// An NT 10-Q announces a 10-Q; counting it as one would make a missing report look filed.
func TestALateNoticeIsNotTheReportItAnnounces(t *testing.T) {
	for _, c := range []struct{ got, want string }{{"NT 10-Q", Form10Q}, {"NT 10-K", Form10K}, {"NT 10-K/A", Form10K}} {
		if sameForm(c.got, c.want) {
			t.Errorf("sameForm(%q, %q) is true", c.got, c.want)
		}
	}
	if !sameForm("NT 10-K/A", FormNT10K) || !sameForm("10-Q/A", Form10Q) {
		t.Error("an amended notice or report no longer matches its own form")
	}
}

func TestRedFlagsReadEDGARsItemList(t *testing.T) {
	if got := RedFlags("4.02,9.01"); !slices.Equal(got, []string{"4.02"}) {
		t.Errorf("4.02,9.01: %v", got)
	}
	if got := RedFlags("5.02, Item 4.01 ,2.02"); !slices.Equal(got, []string{"5.02", "4.01"}) {
		t.Errorf("spaced: %v", got)
	}
	if got := RedFlags("2.02,7.01,9.01"); got != nil {
		t.Errorf("routine: %v", got)
	}
	for _, r := range RedFlagItems {
		if m, ok := RedFlagMeaning(r.Item); !ok || m == "" {
			t.Errorf("%s has no meaning", r.Item)
		}
	}
}

func TestFlagsPerForm(t *testing.T) {
	for _, c := range []struct {
		form, items string
		want        []string
	}{
		{"NT 10-K", "", []string{FlagLateFiling}},
		{"NT 10-Q/A", "", []string{FlagLateFiling, FlagAmendment}},
		{"8-K", "1.03,9.01", []string{"1.03"}},
		{"8-K/A", "4.01,9.01", []string{"4.01", FlagAmendment}},
		{"10-Q/A", "", []string{FlagAmendment}},
		{"10-K", "", nil},
	} {
		if got := (Filing{Form: c.form, Items: c.items}).Flags(); !slices.Equal(got, c.want) {
			t.Errorf("%s %s: %v, want %v", c.form, c.items, got, c.want)
		}
	}
}

func TestTheNextQuarterKeepsAMonthEnd(t *testing.T) {
	for in, want := range map[string]string{
		"2028-03-31": "2028-06-30", "2028-06-30": "2028-09-30", "2028-09-30": "2028-12-31",
		"2028-12-31": "2029-03-31", "2028-06-24": "2028-09-24", "2028-11-30": "2029-02-28",
	} {
		if got := addQuarter(ymd(in)).Format(time.DateOnly); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestFilerCategoryAsEDGARStatesIt(t *testing.T) {
	for in, want := range map[string]FilerCategory{
		"Large accelerated filer":                            CategoryLargeAccelerated,
		"Accelerated filer<br>Smaller reporting company":     CategoryAccelerated,
		"Non-accelerated filer<br>Smaller reporting company": CategoryOther,
		"": CategoryNotStated,
	} {
		if got, _ := (Submissions{Category: in}).FilerCategory(); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

// A 52/53-week year ends on a weekday near the stated date, a few days off it.
func TestAnAnnualPeriodNearTheStatedFiscalYearEnd(t *testing.T) {
	s := Submissions{FYEnd: "0925"}
	if !s.annualPeriod(ymd("2028-09-30")) || !s.annualPeriod(ymd("2028-09-23")) {
		t.Error("a 52/53-week year end was not read as annual")
	}
	if s.annualPeriod(ymd("2028-06-24")) {
		t.Error("a third quarter was read as annual")
	}
}

// A 10-K due on a Saturday is due on the Monday.
func TestA10KDeadlineOnAWeekendMovesToMonday(t *testing.T) {
	s := Submissions{CIK: 1, FYEnd: "1231", Category: "Large accelerated filer"}
	s.Filings.Recent = recentFilings{
		AccessionNumber: []string{"0000000001-28-000001"},
		FilingDate:      []string{"2028-11-07"},
		ReportDate:      []string{"2028-09-30"},
		Form:            []string{Form10Q},
	}
	// 2028-12-31 plus 60 days is Thursday 2029-03-01: not late on it, late the day after.
	if _, late := s.LateReport(ymd("2029-03-01")); late {
		t.Error("late on the due date")
	}
	l, late := s.LateReport(ymd("2029-03-02"))
	if !late || l.Form != Form10K || l.Due.Format(time.DateOnly) != "2029-03-01" || l.Notice != nil {
		t.Errorf("%+v", l)
	}
	s.Category = "Non-accelerated filer"
	// 90 days is Saturday 2029-03-31, so Monday 2029-04-02.
	if _, late := s.LateReport(ymd("2029-04-02")); late {
		t.Error("late on the Monday the deadline moved to")
	}
	if l, late := s.LateReport(ymd("2029-04-03")); !late || l.Due.Format(time.DateOnly) != "2029-04-02" {
		t.Errorf("%+v", l)
	}
}
