package pbcli

// prepare_double_test.go - run files that hold two independent reviews (pb run merge of batch files):
// the summaries are found in them, a prepared file carries the key parts of both reviews, and what a
// prepared file leaves out is listed at its top with the command that prints it.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// doubleRun writes a moat review in two versions of two batches each and merges it with pb run merge.
// Review 2 names one part a little differently and lacks another.
func doubleRun(t *testing.T, long int) string {
	t.Helper()
	data := prepareData(t)
	dir := filepath.Join(data, "runs", "2031-01-02")
	if err := os.Remove(filepath.Join(dir, "moat_review.md")); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"a", "b"} {
		for i, tk := range []string{"TSTA", "TSTB"} {
			mind := "### What would change my mind\nChange " + v + " " + tk + ".\n"
			dividend := "### What it means for the dividend\nDividend " + v + " " + tk + "." + strings.Repeat(" long", long) + "\n"
			if v == "b" {
				mind, dividend = strings.Replace(mind, "What would", "Would", 1), ""
			}
			md := fmt.Sprintf("# Moat Review\n\n## Summary\n| Ticker | Result |\n|---|---|\n| %s | ROW-%s-%s |\n\n## %s — Made-up\n- Result: LINE-%s-%s\n\n### Trend test\nTrend %s %s.\n\n%s\n%s\n## Sources\n- none\n",
				tk, v, tk, tk, v, tk, v, tk, dividend, mind)
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("moat_review.%s_part%d.md", v, i+1)), []byte(md), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	run(t, data, "run", "merge", "moat_review.md", "--run", "2031-01-02")
	return data
}

func preparedFor(t *testing.T, data, agent, tickers string, more ...string) string {
	t.Helper()
	run(t, data, append([]string{"run", "prepare", "--run", "2031-01-02", "--agent", agent, "--tickers", tickers}, more...)...)
	return readStr(t, filepath.Join(data, "runs", "2031-01-02", "prepared", agent+".md"))
}

func TestSummaryOfTwoReviewsInBatches(t *testing.T) {
	data := doubleRun(t, 0)
	out := run(t, data, "run", "section", "runs/2031-01-02/moat_review.md", "--summary")
	for _, w := range []string{"ROW-a-TSTA", "ROW-a-TSTB", "ROW-b-TSTA", "ROW-b-TSTB"} {
		if strings.Count(out, w) != 1 {
			t.Errorf("%s: %d times\n%s", w, strings.Count(out, w), out)
		}
	}
	if strings.Contains(out, "Trend") {
		t.Errorf("more than the summaries:\n%s", out)
	}
	if out := run(t, data, "run", "section", "runs/2031-01-02/moat_review.md", "--heading", "Sources"); strings.Count(out, "- none") != 4 {
		t.Errorf("sources:\n%s", out)
	}
}

func TestPreparedFileHoldsBothReviews(t *testing.T) {
	data := doubleRun(t, 0)
	md := preparedFor(t, data, "committee-chair", "TSTA")
	for _, w := range []string{
		"> ### Review 1 (moat_review.a.md)", "> ### Review 2 (moat_review.b.md)", "LINE-a-TSTA", "LINE-b-TSTA", "ROW-a-TSTA", "ROW-b-TSTA",
		"Dividend a TSTA.", "Change a TSTA.", "Change b TSTA.",
		"- Review 2 wrote no part: What it means for the dividend",
		"- Not included (only the parts this agent weighs, of each of two reviews): `./pb run section runs/2031-01-02/moat_review.md TSTA`",
	} {
		if !strings.Contains(md, w) {
			t.Errorf("no %q", w)
		}
	}
	for _, w := range []string{"Trend a TSTA", "TSTB"} {
		if strings.Contains(md, w) {
			t.Errorf("%q does not belong in this batch's file", w)
		}
	}
	// One block of both reviews, for the agent that asks for one.
	md = preparedFor(t, data, "news-macro-analyst", "TSTA")
	if !strings.Contains(md, "Change a TSTA.") || !strings.Contains(md, "Change b TSTA.") || strings.Contains(md, "Dividend a") {
		t.Errorf("news:\n%s", md)
	}
}

// A long first review takes nothing from the second.
func TestALongReviewLeavesRoomForTheOther(t *testing.T) {
	md := preparedFor(t, doubleRun(t, 5000), "committee-chair", "TSTA,TSTB")
	for _, w := range []string{"Dividend a TSTA.", "Change b TSTA.", "Change b TSTB."} {
		if !strings.Contains(md, w) {
			t.Errorf("no %q", w)
		}
	}
	top, _, _ := strings.Cut(md, "\n## Shared inputs")
	if !strings.Contains(top, "- Cut (Review 1 at ") || !strings.Contains(top, "`./pb run section runs/2031-01-02/moat_review.md <T>` for TSTA, TSTB") {
		t.Errorf("the cut is not at the top:\n%s", top)
	}
}

func TestWhatIsLeftOutIsListedAtTheTop(t *testing.T) {
	data := prepareData(t)
	md := preparedFor(t, data, "scenario-analyst", "TSTA,TSTB", "--max-chars", "2500")
	top, rest, _ := strings.Cut(md, "\n## Shared inputs")
	for _, w := range []string{
		"\n## Not included\n",
		"- Not included (size cap of 2500 characters for one name): `./pb facts TSTA --md`",
		"- Cut (price.monthly_closes: the last 24 dates): `./pb get TSTA financial_data.yaml price.monthly_closes`",
	} {
		if !strings.Contains(top, w) {
			t.Errorf("not at the top: %q\n%s", w, top)
		}
	}
	if strings.Contains(rest, "Not included") {
		t.Error("listed twice")
	}
	// Without a cut there is no list.
	if md := preparedFor(t, data, "news-macro-analyst", "TSTB"); strings.Contains(md, "Not included") {
		t.Errorf("an empty list:\n%s", md)
	}
}

// Each agent has its own limits: the moat reviewer gets the moat argument whole.
func TestLimitsPerAgent(t *testing.T) {
	data := prepareData(t)
	p := filepath.Join(data, "stocks", "TSTA", "human_view.yaml")
	text := strings.Repeat("Invented moat argument. ", 100) + "THE-END"
	hv := "as_of: \"2030-11-30\"\ncovered: true\ncommentary:\n  - {title: Economic Moat, date: \"2030-11-30\", text: \"" + text + "\"}\n"
	if err := os.WriteFile(p, []byte(hv), 0o644); err != nil {
		t.Fatal(err)
	}
	if md := preparedFor(t, data, "moat-reviewer", "TSTA"); !strings.Contains(strings.Join(strings.Fields(md), " "), "THE-END") {
		t.Error("the moat text is cut")
	}
	for name, r := range prepRecipes {
		if r.Limits.Name <= 0 || r.Limits.Text <= 0 || r.Limits.Section <= 0 || r.Limits.List <= 0 {
			t.Errorf("%s has no limits: %+v", name, r.Limits)
		}
	}
}
