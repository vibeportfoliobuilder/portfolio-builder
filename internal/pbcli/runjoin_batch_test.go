package pbcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// joinFixture is a run folder with a made-up three-name watchlist (TSTA, TSTB, TSTF).
func joinFixture(t *testing.T) (data, dir string) {
	t.Helper()
	data = t.TempDir()
	dir = filepath.Join(data, "runs", "2031-01-02")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wl := "as_of: 2031-01-02\nsource: test\nitems:\n  - {ticker: TSTA, kind: stock}\n  - {ticker: TSTB, kind: stock}\n  - {ticker: TSTF, kind: etf}\n"
	write(t, filepath.Join(data, "watchlist.yaml"), wl)
	return data, dir
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readStr(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type joinOut struct {
	Joined []joinRow `json:"joined"`
}

func joinRun(t *testing.T, data string, args ...string) joinOut {
	t.Helper()
	var out joinOut
	s := run(t, data, append([]string{"run", "join", "--run", "2031-01-02"}, args...)...)
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		t.Fatalf("%v\n%s", err, s)
	}
	return out
}

// A join made while batches are missing says so first, names its parts, and is rebuilt without
// --force once another part lands; an agent's own whole file is never replaced.
func TestRunJoinRecordsPartsAndRebuilds(t *testing.T) {
	data, dir := joinFixture(t)
	write(t, filepath.Join(dir, "moat_review_part1.md"), "# Moat Review\n\n## Summary\n| Ticker |\n|---|\n| TSTA |\n\nOut of scope: TSTF\n\n## TSTA — Test A\nbody A\n")
	out := joinRun(t, data)
	if len(out.Joined) != 1 || out.Joined[0].Kept || !strings.Contains(out.Joined[0].Partial, "2 of 3") {
		t.Fatalf("%+v", out)
	}
	got := readStr(t, filepath.Join(dir, "moat_review.md"))
	first, _, _ := strings.Cut(got, "\n")
	if !strings.HasPrefix(first, "> Partial (pb run join): 2 of 3 watchlist names; not in any part yet: TSTB.") {
		t.Errorf("first line %q", first)
	}
	if !strings.Contains(got, partsLinePrefix+"moat_review_part1.md\n") {
		t.Errorf("no parts line:\n%s", got)
	}
	if again := joinRun(t, data); !again.Joined[0].Kept {
		t.Errorf("same parts were rebuilt: %+v", again)
	}
	write(t, filepath.Join(dir, "moat_review_part2.md"), "# Moat Review\n\n## Summary\n| Ticker |\n|---|\n| TSTB |\n\n## TSTB — Test B\nbody B\n")
	out = joinRun(t, data)
	if r := out.Joined[0]; r.Kept || !strings.Contains(r.Rebuilt, "moat_review_part2.md") || r.Partial != "" {
		t.Fatalf("not rebuilt: %+v", r)
	}
	got = readStr(t, filepath.Join(dir, "moat_review.md"))
	if strings.Contains(got, "Partial") || !strings.Contains(got, "body B") || !strings.HasPrefix(got, "# Moat Review (joined from 2 batch files)\n") {
		t.Errorf("rebuilt file:\n%s", got)
	}
	// An older join (count in the title only) is rebuilt when more parts exist; a whole file is kept.
	write(t, filepath.Join(dir, "moat_review.md"), "# Moat Review (joined from 1 batch files)\n\n## TSTA — A\n")
	if r := joinRun(t, data).Joined[0]; r.Kept || r.Rebuilt == "" {
		t.Errorf("older join kept: %+v", r)
	}
	write(t, filepath.Join(dir, "moat_review.md"), "# Moat Review\n\n## TSTA — written whole\n")
	if r := joinRun(t, data).Joined[0]; !r.Kept {
		t.Errorf("an agent's whole file was replaced: %+v", r)
	}
	if r := joinRun(t, data, "--force").Joined[0]; r.Kept {
		t.Errorf("--force kept it: %+v", r)
	}
}

// The committee's batch tables become one ranking: BUY-WORTHY first, by score, ranks renumbered.
func TestRunJoinRanksVerdictsAcrossBatches(t *testing.T) {
	data, dir := joinFixture(t)
	head := "| Rank | Ticker | Verdict | Score |\n|---|---|---|---|\n"
	write(t, filepath.Join(dir, "verdicts_part1.md"), "# Verdicts\n\n## Verdict table (gate 2 of the run)\n"+head+
		"| 1 | TSTA | WATCHLIST | 71 |\n\nOne note of batch 1.\n\n## TSTA — Test A\n- Verdict: **WATCHLIST** — score 71\n")
	write(t, filepath.Join(dir, "verdicts_part2.md"), "# Verdicts\n\n## Verdict table (gate 2 of the run)\n"+head+
		"| 1 | TSTB | BUY-WORTHY | 64 |\n| 2 | TSTF | PASS | 80 |\n\n## TSTB — Test B\n- Verdict: **BUY-WORTHY** — score 64\n\n## TSTF — Test Fund\n- Verdict: PASS\n")
	joinRun(t, data)
	got := readStr(t, filepath.Join(dir, "verdicts.md"))
	want := head + "| 1 | TSTB | BUY-WORTHY | 64 |\n| 2 | TSTA | WATCHLIST | 71 |\n| 3 | TSTF | PASS | 80 |\n"
	if !strings.Contains(got, want) {
		t.Fatalf("merged table missing:\n%s", got)
	}
	if strings.Count(got, "| Rank |") != 1 {
		t.Errorf("the batch tables are still there:\n%s", got)
	}
	if !strings.Contains(got, "#### Verdict table (gate 2 of the run) notes (verdicts_part1.md)\n\nOne note of batch 1.") {
		t.Errorf("batch notes lost:\n%s", got)
	}
	sec, err := pickSections(got, "verdicts.md", nil, false, []string{"Verdict table"})
	if err != nil || !strings.Contains(sec, "| 3 | TSTF | PASS | 80 |") {
		t.Errorf("pb run section --heading: %v\n%s", err, sec)
	}
	if verdictOf(strings.Split(got, "## TSTB")[1]) != "BUY-WORTHY" {
		t.Error("ticker sections changed")
	}
}

// scenario_inputs_part<N>.yaml are merged into the scenario_inputs.yaml pb scenario --file reads.
func TestRunJoinMergesScenarioInputs(t *testing.T) {
	data, dir := joinFixture(t)
	write(t, filepath.Join(dir, "scenario_inputs_part1.yaml"), "years: 10\nnames:\n  - ticker: TSTA\n    cases:\n      base: {div_growth: 4, price_cagr: 5}\n")
	write(t, filepath.Join(dir, "parts", "scenario_inputs_part2.yaml"), "years: 10\nnames:\n  - ticker: TSTB\n    cases:\n      base: {div_growth: 2, price_cagr: 3}\n")
	out := joinRun(t, data)
	if len(out.Joined) != 1 || !strings.HasSuffix(out.Joined[0].File, "scenario_inputs.yaml") || len(out.Joined[0].Parts) != 2 {
		t.Fatalf("%+v", out)
	}
	p := filepath.Join(dir, "scenario_inputs.yaml")
	var sf ScenarioFile
	readYAMLFile(t, p, &sf)
	if sf.Years != 10 || len(sf.Names) != 2 || sf.Names[0].Ticker != "TSTA" || sf.Names[1].Ticker != "TSTB" || *sf.Names[1].Cases["base"].PriceCAGR != 3 {
		t.Fatalf("%+v", sf)
	}
	if !strings.HasPrefix(readStr(t, p), scenarioJoinedPrefix+"scenario_inputs_part1.yaml, scenario_inputs_part2.yaml\n") {
		t.Errorf("parts not recorded:\n%s", readStr(t, p))
	}
	if r := joinRun(t, data).Joined[0]; !r.Kept {
		t.Errorf("same parts rebuilt: %+v", r)
	}
	write(t, filepath.Join(dir, "scenario_inputs_part3.yaml"), "names:\n  - ticker: TSTA\n    cases:\n      base: {div_growth: 1, price_cagr: 1}\n")
	r := joinRun(t, data).Joined[0]
	if r.Kept || r.Rebuilt == "" || len(r.Duplicates) != 1 || r.Duplicates[0] != "TSTA" {
		t.Fatalf("%+v", r)
	}
	readYAMLFile(t, p, &sf)
	if len(sf.Names) != 2 || *sf.Names[0].Cases["base"].PriceCAGR != 1 {
		t.Errorf("later part does not win: %+v", sf)
	}
	// The merged file passes pb scenario's strict read (the record is a comment).
	for _, tk := range []string{"TSTA", "TSTB"} {
		write(t, filepath.Join(data, "stocks", tk, "financial_data.yaml"), "price:\n  current: 50\ndividend_history:\n  currency: XTS\n  ttm_per_share: 2\n")
	}
	run(t, data, "scenario", "--file", p)
	// An agent's own scenario_inputs.yaml is kept.
	write(t, p, "names: []\n")
	if r := joinRun(t, data).Joined[0]; !r.Kept {
		t.Errorf("own file replaced: %+v", r)
	}
}
