package pbcli

// edgar_redflags_test.go - pb edgar on made-up submissions (CIK 9999901, filings dated 2028): the
// late-filing notice and a red-flag 8-K that routine 8-Ks pushed out of the last five are listed,
// the late block says when a 10-Q is past its deadline, and --md prints the Red flags first.

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
)

var updateEdgarGolden = flag.Bool("update-edgar", false, "rewrite testdata/edgar/*.md from the current output")

// edgarAsOf is 50 days after the period the late fixture's missing 10-Q covers (2028-09-30).
var edgarAsOf = time.Date(2028, 11, 19, 0, 0, 0, 0, time.UTC)

func loadSubmissions(t *testing.T, name string) edgar.Submissions {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "edgar", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var s edgar.Submissions
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	s.CIK = 9999901
	return s
}

// withRow puts one more filing at the head of the column-wise block, as EDGAR would list it.
func withRow(s edgar.Submissions, form, filed, period, accession, doc string) edgar.Submissions {
	r := &s.Filings.Recent
	r.Form = append([]string{form}, r.Form...)
	r.FilingDate = append([]string{filed}, r.FilingDate...)
	r.ReportDate = append([]string{period}, r.ReportDate...)
	r.AccessionNumber = append([]string{accession}, r.AccessionNumber...)
	r.Items = append([]string{""}, r.Items...)
	r.PrimaryDocument = append([]string{doc}, r.PrimaryDocument...)
	r.PrimaryDocDesc = append([]string{form}, r.PrimaryDocDesc...)
	return s
}

func filingsOf(doc EdgarDoc, form string) []EdgarFiling {
	var out []EdgarFiling
	for _, f := range doc.Filings {
		if f.Form == form {
			out = append(out, f)
		}
	}
	return out
}

func TestEdgarListsTheLateNoticeAndARedFlag8KPushedOutOfTheLastFive(t *testing.T) {
	doc := edgarDocFrom(loadSubmissions(t, "late"), edgarAsOf)

	nt := filingsOf(doc, "NT 10-Q")
	if len(nt) != 1 || !slices.Equal(nt[0].Flags, []string{"late_filing"}) || nt[0].Accession != "0009999901-28-000100" {
		t.Fatalf("NT 10-Q: %+v", nt)
	}
	eightKs := filingsOf(doc, "8-K")
	if len(eightKs) != 6 {
		t.Fatalf("want the last five 8-Ks and the red-flag one, got %d: %+v", len(eightKs), eightKs)
	}
	red := eightKs[5]
	if red.Filed != "2028-05-20" || red.Items != "4.02,9.01" || !slices.Equal(red.Flags, []string{"4.02"}) {
		t.Errorf("the 4.02 8-K: %+v", red)
	}
	for _, f := range eightKs[:5] {
		if len(f.Flags) != 0 {
			t.Errorf("a routine 8-K carries flags: %+v", f)
		}
	}
	// The 5.02 of 2027-06-01 is older than twelve months and not among the last five.
	for _, f := range eightKs {
		if f.Filed == "2027-06-01" {
			t.Errorf("an 8-K older than the window is listed: %+v", f)
		}
	}
	if !strings.HasSuffix(red.Index, "/Archives/edgar/data/9999901/000999990128000092/0009999901-28-000092-index.htm") {
		t.Errorf("index URL: %s", red.Index)
	}

	want := EdgarLate{PeriodEnd: "2028-09-30", Due: "2028-11-14", Form: "10-Q", NTFiled: true, NTAccession: "0009999901-28-000100",
		DueBasis: "Accelerated filer (EDGAR category): 40 days; plus 5 days for the NT 10-Q"}
	if doc.Late == nil || *doc.Late != want {
		t.Fatalf("late:\n got %+v\nwant %+v", doc.Late, want)
	}
}

func TestEdgarHasNoLateBlockOnceTheReportIsFiled(t *testing.T) {
	sub := withRow(loadSubmissions(t, "late"), "10-Q", "2028-11-14", "2028-09-30", "0009999901-28-000101", "tstf-20280930.htm")
	doc := edgarDocFrom(sub, edgarAsOf)
	if doc.Late != nil {
		t.Errorf("late block with the 10-Q filed: %+v", doc.Late)
	}
	// The notice stays listed: a late 10-Q is still a fact about the filer.
	if len(filingsOf(doc, "NT 10-Q")) != 1 {
		t.Errorf("the NT 10-Q dropped out once the 10-Q was filed")
	}
}

func TestEdgarHasNoLateBlockWithinTheExtendedDeadline(t *testing.T) {
	// 2028-11-14 is the extended due date: a report due today is not late yet.
	if doc := edgarDocFrom(loadSubmissions(t, "late"), time.Date(2028, 11, 14, 0, 0, 0, 0, time.UTC)); doc.Late != nil {
		t.Errorf("late on the due date: %+v", doc.Late)
	}
}

func TestEdgarUsesTheLongestDeadlineWhenTheCategoryIsNotStated(t *testing.T) {
	sub := loadSubmissions(t, "late")
	sub.Category = ""
	// 45 days is 2028-11-14 and five more a Sunday, so the deadline moves to Monday 2028-11-20.
	if doc := edgarDocFrom(sub, edgarAsOf); doc.Late != nil {
		t.Fatalf("late before the longest deadline: %+v", doc.Late)
	}
	doc := edgarDocFrom(sub, time.Date(2028, 11, 22, 0, 0, 0, 0, time.UTC))
	if doc.Late == nil || doc.Late.Due != "2028-11-20" || !strings.HasPrefix(doc.Late.DueBasis, edgar.DueBasisNotStated) {
		t.Errorf("late: %+v", doc.Late)
	}
}

func TestEdgarListsAForeignFilersNT20F(t *testing.T) {
	doc := edgarDocFrom(loadSubmissions(t, "foreign"), edgarAsOf)
	nt := filingsOf(doc, "NT 20-F")
	if len(nt) != 1 || !slices.Equal(nt[0].Flags, []string{"late_filing"}) {
		t.Fatalf("NT 20-F: %+v\n%+v", nt, doc.Filings)
	}
	if len(filingsOf(doc, "20-F")) != 1 || len(filingsOf(doc, "6-K")) != 3 {
		t.Errorf("filings: %+v", doc.Filings)
	}
	if doc.Late != nil || len(doc.Notes) != 1 || !strings.Contains(doc.Notes[0], "foreign private issuer") {
		t.Errorf("late %+v notes %v", doc.Late, doc.Notes)
	}
}

func TestEdgarMarksAnAmendment(t *testing.T) {
	sub := withRow(loadSubmissions(t, "clean"), "10-K/A", "2028-04-20", "2027-12-31", "0009999901-28-000101", "tstf-10ka.htm")
	doc := edgarDocFrom(sub, edgarAsOf)
	if k := filingsOf(doc, "10-K/A"); len(k) != 1 || !slices.Equal(k[0].Flags, []string{"amendment"}) {
		t.Errorf("10-K/A: %+v", doc.Filings)
	}
}

// The --md output, against golden files (go test ./internal/pbcli -run EdgarMarkdown -update-edgar).
func TestEdgarMarkdownWithAndWithoutRedFlags(t *testing.T) {
	for _, name := range []string{"late", "clean"} {
		t.Run(name, func(t *testing.T) {
			got := edgarMarkdown("TSTF", edgarDocFrom(loadSubmissions(t, name), edgarAsOf))
			p := filepath.Join("testdata", "edgar", name+".md")
			if *updateEdgarGolden {
				if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("--md differs from %s:\n%s", p, got)
			}
			if hasFlags := strings.HasPrefix(got, "## Red flags: TSTF\n"); hasFlags != (name == "late") {
				t.Errorf("Red flags first: %v, want %v", hasFlags, name == "late")
			}
		})
	}
}
