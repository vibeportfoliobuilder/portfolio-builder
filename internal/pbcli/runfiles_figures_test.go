package pbcli

// runfiles_figures_test.go - text that is moved between a run's files: no row, note or name may be
// lost or put in the wrong order when batches are joined, and what a prepared file cuts it must say.

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRankTableOrders(t *testing.T) {
	row := func(cells ...string) []string { return cells }
	for _, tc := range []struct {
		name string
		head []string
		rows [][]string
		want string
	}{
		{"by verdict, then score, a missing score last, an unknown verdict at the end", []string{"#", "Ticker", "**Verdict**", "Score"}, [][]string{
			row("1", "A", "PASS", "99"), row("2", "B", "WATCHLIST", "n/a"), row("3", "C", "WATCHLIST", "71 of 100"), row("4", "D", "**BUY-WORTHY**", "8"),
			row("5", "E", "BUY-WORTHY", "64.5"), row("6", "F", "later", "90"), row("7", "G", "BUY-WORTHY", "64.5"), row("8", "H", "WATCHLIST", "71.5")},
			"1E 2G 3D 4H 5C 6B 7A 8F"},
		{"no verdict column: by score", []string{"Rank", "Ticker", "Score"}, [][]string{row("1", "A", "5"), row("2", "B", "-3"), row("3", "C", "12")}, "1C 2A 3B"},
		{"no score column: as written within a verdict", []string{"Rank", "Ticker", "Verdict"}, [][]string{row("1", "A", "PASS"), row("2", "B", "BUY-WORTHY"), row("1", "C", "PASS"), row("2", "D", "BUY-WORTHY")}, "1B 2D 3A 4C"},
		{"a short row is kept", []string{"Rank", "Ticker", "Verdict", "Score"}, [][]string{row("1", "A"), row("2", "B", "PASS", "50")}, "1B 2A"},
	} {
		tb := mdTableRows{Head: tc.head, Rows: tc.rows}
		rankTable(tb)
		var got []string
		for _, r := range tb.Rows {
			got = append(got, r[0]+r[1])
		}
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, s, tc.want)
		}
	}
}

func TestSplitTablesLosesNoLine(t *testing.T) {
	body := "intro\n| A | B |\n|---|---|\n| 1 | 2 |\n| 3 | 4 |\nbetween\n| a pipe, but no table |\nmore\n| C |\n| :-- |\n| 5 |\n| last line"
	ts, rest := splitTables(body)
	if len(ts) != 2 || ts[0].String() != "| A | B |\n|---|---|\n| 1 | 2 |\n| 3 | 4 |\n" || ts[1].String() != "| C |\n| :-- |\n| 5 |\n| last line |\n" {
		t.Errorf("tables %+v", ts)
	}
	if got := strings.Join(rest, "|"); got != "intro|between|| a pipe, but no table ||more" {
		t.Errorf("rest %q", got)
	}
}

func TestAJoinKeepsEveryPartsText(t *testing.T) {
	data, dir := joinFixture(t)
	write(t, filepath.Join(dir, "verdicts_part2.md"), "# Verdicts\n\nIntro of batch 2.\n# A second title stays\n\n## Verdict table\n| Rank | Ticker | Verdict | Score |\n|---|---|---|---|\n| 1 | TSTB | PASS | 9 |\n\n## Notes\nShared note 2.\n\n## TSTB — Test B\nbody B\n")
	write(t, filepath.Join(dir, "verdicts_part10.md"), "# Verdicts\n\n## Notes\nShared note 10.\n\nOut of scope: TSTF (a fund); nothing else.\n")
	write(t, filepath.Join(dir, "verdicts_part1.md"), "# Verdicts of the run\n\nIntro of batch 1.\n\n## Verdict table\n| Rank | Ticker | Verdict | Score |\n|---|---|---|---|\n| 1 | TSTA | BUY-WORTHY | 80 |\n\n## Verdict table, funds\nNo fund.\n\n## TSTA — Test A\nbody A\n")
	out := joinRun(t, data)
	got := readStr(t, filepath.Join(dir, "verdicts.md"))
	if !strings.HasPrefix(got, "# Verdicts of the run (joined from 3 batch files)\n"+partsLinePrefix+"verdicts_part1.md, verdicts_part2.md, verdicts_part10.md\n") || out.Joined[0].Partial != "" {
		t.Errorf("title, order of the parts or coverage (%q):\n%s", out.Joined[0].Partial, got)
	}
	at := -1
	for _, want := range []string{
		"### Verdict table, all batches (ranked across verdicts_part1.md, verdicts_part2.md)", "| 1 | TSTA | BUY-WORTHY | 80 |\n| 2 | TSTB | PASS | 9 |", "Merged by pb run join",
		"### From verdicts_part1.md\n\nIntro of batch 1.", "#### Verdict table, funds (verdicts_part1.md)\n\nNo fund.",
		"### From verdicts_part2.md\n\nIntro of batch 2.\n# A second title stays", "#### Notes (verdicts_part2.md)\n\nShared note 2.",
		"### From verdicts_part10.md\n", "#### Notes (verdicts_part10.md)\n\nShared note 10.", "## TSTA — Test A\n\nbody A", "## TSTB — Test B\n\nbody B",
	} {
		i := strings.Index(got, want)
		if i <= at || strings.Count(got, want) != 1 {
			t.Errorf("%q is at %d after %d, %d times", want, i, at, strings.Count(got, want))
		}
		at = max(at, i)
	}
	if strings.Contains(got, "### From verdicts_part2.md\n\n# Verdicts") {
		t.Error("a later part's own title was kept")
	}
	// A part with no title: the file's own name.
	if s := joinParts([]string{"fit_part1.md"}, []string{"## TSTA\nx\n"}, map[string]bool{"TSTA": true}); !strings.HasPrefix(s, "# fit (joined from 1 batch files)\n") {
		t.Errorf("no title: %q", s)
	}
}

func TestScenarioPartsAreRefusedWhole(t *testing.T) {
	dir := t.TempDir()
	part := func(n int, s string) string {
		p := filepath.Join(dir, fmt.Sprintf("scenario_inputs_part%d.yaml", n))
		write(t, p, s)
		return p
	}
	good := part(1, "years: 7\nnote: kept\n")
	named := part(2, "names:\n- {ticker: TSTA}\n- {ticker: ''}\n- {ticker: ''}\n- {ticker: tsta, years: 3}\n")
	out, dups, err := joinScenarioInputs([]string{good, named})
	if err != nil || fmt.Sprint(dups) != "[TSTA]" || !strings.Contains(string(out), "years: 7\nnote: kept\nnames:\n") || strings.Count(string(out), "ticker:") != 3 || !strings.Contains(string(out), "years: 3") {
		t.Errorf("%v %v\n%s", dups, err, out)
	}
	for n, tc := range []struct{ body, want string }{{"", "not a mapping"}, {"- a\n", "not a mapping"}, {"names: x\n", "names is not a list"}, {"a: [\n", "part13.yaml"}} {
		if out, _, err := joinScenarioInputs([]string{good, part(10+n, tc.body)}); err == nil || !strings.Contains(err.Error(), tc.want) || out != nil {
			t.Errorf("%q: %v, %q", tc.body, err, out)
		}
	}
	// Part 10 comes after part 2.
	var names []string
	for _, p := range scenarioParts(dir) {
		names = append(names, strings.TrimPrefix(filepath.Base(p), "scenario_inputs_"))
	}
	if strings.Join(names, " ") != "part1.yaml part2.yaml part10.yaml part11.yaml part12.yaml part13.yaml" {
		t.Errorf("order %v", names)
	}
}

func TestHeadingsAndPathsOfRunSection(t *testing.T) {
	hs := mdHeadings(strings.Split("# One\n#no space\n###### Six\n####### Seven\n##\n```\n## in a fence\n```\n## After\r\ntext # not", "\n"))
	if fmt.Sprint(hs) != "[{1 One 0} {6 Six 2} {2 After 8}]" {
		t.Errorf("headings %v", hs)
	}
	for _, tc := range []struct {
		text, prefix string
		want         bool
	}{{"6.1 Moat", "6.1", true}, {"6.10 Moat", "6.1", false}, {"6.1: Moat", "6.1", true}, {"6.1) Moat", "6.1", true}, {"6.1", "6.1", true}, {"Moat", "", false}, {"Mo", "Moat", false}, {"Part 10", "part 1", false}, {"Moats", "moat", true}} {
		if got := headingMatches(tc.text, tc.prefix); got != tc.want {
			t.Errorf("%q starts with %q: %v", tc.text, tc.prefix, got)
		}
	}
	data, dir := joinFixture(t)
	write(t, filepath.Join(dir, "x.md"), "## Summary\nin the run\n")
	write(t, filepath.Join(data, "secrets", "x.md"), "## Summary\nsecret\n")
	write(t, filepath.Join(filepath.Dir(data), "outside.md"), "## Summary\noutside\n")
	if got := run(t, data, "run", "section", "x.md", "--summary"); !strings.Contains(got, "in the run") {
		t.Errorf("a bare name is looked up in the newest run: %q", got)
	}
	for _, p := range []string{"..", "../outside.md", "runs/../../outside.md", filepath.Join(dir, "x.md"), "secrets/x.md", "runs/../secrets/x.md", "watchlist.yaml"} {
		if out, err := runAny(t, data, "run", "section", p, "--summary"); err == nil || strings.Contains(out, "secret\n") || strings.Contains(out, "outside\n") {
			t.Errorf("%s was read: %q", p, out)
		}
	}
}

func TestWhatAPreparedFileCutsItSays(t *testing.T) {
	lim := prepLimits{Text: 5, List: 2}
	day := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		in         any
		want, cuts string
	}{
		{"12345", "12345", ""},
		{"ééééé+", "ééééé …[cut]", "text at 5 of 6 characters"},
		{[]any{1, 2}, "[1 2]", ""},
		{[]any{1, 2, 3, 4}, "[1 2]", "the first 2 of 4 items"},
		{[]any{"abcdef", 2, 3}, "[abcde …[cut] 2]", "text at 5 of 6 characters; the first 2 of 3 items"},
		{map[string]any{"2030-01": 1, "2030-03": 3, "2030-02": 2}, "map[2030-02:2 2030-03:3]", "the last 2 of 3 dates"},
		{map[string]any{"2030-01": 1, "2030-02": 2}, "map[2030-01:1 2030-02:2]", ""},
		{map[string]any{"a": 1, "b": 2, "2030-01": 3}, "map[2030-01:3 a:1 b:2]", ""}, // not a series: nothing goes
		{day, "2030-01-02", ""},
		{day.Add(time.Second), "2030-01-02T00:00:01Z", ""},
		{day.Add(time.Hour), "2030-01-02T01:00:00Z", ""},
	} {
		got, cuts := trimValue(tc.in, lim)
		if fmt.Sprint(got) != tc.want || strings.Join(cuts, "; ") != tc.cuts {
			t.Errorf("%v: %v %q, want %s %q", tc.in, got, cuts, tc.want, tc.cuts)
		}
	}
	for _, tc := range []struct {
		in   any
		want bool
	}{{nil, true}, {" ", true}, {[]any{}, true}, {[]any{nil, ""}, true}, {[]any{nil, 0}, false}, {map[string]any{}, true}, {map[string]any{"a": nil}, false}, {0, false}, {false, false}} {
		if got := absent(tc.in); got != tc.want {
			t.Errorf("absent(%#v) = %v", tc.in, got)
		}
	}
	if got := demotePrepared("# A\n## B\ntext\n```\n# code\n```\n### C\n\n"); got != "#### A\n##### B\ntext\n```\n# code\n```\n###### C\n" {
		t.Errorf("headings %q", got)
	}
	p := &preparer{}
	if s := p.cut("ééé", 3, "x.md", "TSTA", "cmd"); s != "ééé" || p.cuts != 0 {
		t.Errorf("a text at the limit was cut: %q", s)
	}
	if s := p.cut("éééé", 3, "x.md", "TSTA", "cmd"); s != "ééé …[cut at 3 of 4 characters; the rest: `cmd`]" || p.cuts != 1 {
		t.Errorf("a text over the limit: %q", s)
	}
}

func TestBatchRowsKeepsItsOwnNames(t *testing.T) {
	p := &preparer{items: []WatchItem{{Ticker: "TSTA"}}, all: []WatchItem{{Ticker: "TSTA"}, {Ticker: "TSTB"}}}
	md := "## Summary\nintro\n\n#### Batch 1\n| Rank | Ticker | Peer |\n|---|---|---|\n| 1 | **TSTA** | TSTB |\n| 2 | tstb | TSTA |\n| 3 | OTHER | TSTB |\n\n#### Batch 2\n| Ticker |\n|---|\n| TSTB |\n\n#### Notes\nno rows here"
	got, others := p.batchRows(md)
	want := "## Summary\nintro\n\n#### Batch 1\n| Rank | Ticker | Peer |\n|---|---|---|\n| 1 | **TSTA** | TSTB |\n| 3 | OTHER | TSTB |\n\n#### Notes\nno rows here"
	if got != want || !others {
		t.Errorf("%v\n%s", others, got)
	}
	if _, others := p.batchRows("| TSTA |"); others {
		t.Error("nothing was left out, yet it says so")
	}
}
