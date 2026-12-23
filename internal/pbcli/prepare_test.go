package pbcli

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updatePrepareGolden = flag.Bool("update-prepare", false, "rewrite testdata/prepare/golden/*.md from the current output")

// prepareData copies the made-up data folder of testdata/prepare/data.
func prepareData(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	copyTree(t, filepath.Join("prepare", "data"), data)
	return data
}

// treeHashes is every file under dir and its hash: pb run prepare must change none of them.
func treeHashes(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = sha256.Sum256(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// One golden file per recipe; every name's blocks name their source, a name with no files gets
// its DATA UNAVAILABLE lines, and nothing under data/ changes but the one output file.
func TestRunPrepareGolden(t *testing.T) {
	for _, agent := range []string{"moat-reviewer", "ceo-filter", "scenario-analyst", "news-macro-analyst", "committee-chair", "portfolio-strategist"} {
		t.Run(agent, func(t *testing.T) {
			data := prepareData(t)
			before := treeHashes(t, data)
			var res struct {
				File  string   `json:"file"`
				Names []string `json:"names"`
			}
			out := run(t, data, "run", "prepare", "--run", "2031-01-02", "--agent", agent, "--tickers", "TSTF,TSTB,TSTA", "--part", "2")
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			want := filepath.Join(data, "runs", "2031-01-02", "prepared", agent+"_part2.md")
			if res.File != want || strings.Join(res.Names, ",") != "TSTA,TSTB,TSTF" {
				t.Fatalf("%+v", res)
			}
			after := treeHashes(t, data)
			delete(after, want)
			for p, h := range before {
				if after[p] != h {
					t.Errorf("%s changed", p)
				}
				delete(after, p)
			}
			for p := range after {
				t.Errorf("%s was written", p)
			}
			got := readStr(t, want)
			golden := filepath.Join("testdata", "prepare", "golden", agent+".md")
			if *updatePrepareGolden {
				if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if exp := readStr(t, golden); got != exp {
				t.Errorf("%s differs from %s (go test -run TestRunPrepareGolden -update-prepare rewrites it):\n%s", agent, golden, got)
			}
			// Watchlist order, a heading per name, and every block heading names a source.
			ia, ib := strings.Index(got, "\n## TSTA"), strings.Index(got, "\n## TSTB")
			if ia < 0 || ib < ia {
				t.Errorf("not in watchlist order")
			}
			for _, l := range strings.Split(got, "\n") {
				if strings.HasPrefix(l, "### ") && !strings.Contains(l, ".yaml") && !strings.Contains(l, ".md") && !strings.Contains(l, "pb ") && !strings.Contains(l, ".txt") {
					t.Errorf("a block without its source: %q", l)
				}
			}
			bare := got[ib:]
			if j := strings.Index(bare[1:], "\n## "); j > 0 {
				bare = bare[:j+1]
			}
			if !strings.Contains(bare, unavailable) {
				t.Errorf("TSTB has no files and no DATA UNAVAILABLE line:\n%s", bare)
			}
		})
	}
}

// The size cap turns later blocks into pointers, the same way every time; long text and series are cut.
func TestRunPrepareSizeCap(t *testing.T) {
	data := prepareData(t)
	args := []string{"run", "prepare", "--run", "2031-01-02", "--agent", "scenario-analyst", "--tickers", "TSTA", "--max-chars", "2500"}
	run(t, data, args...)
	p := filepath.Join(data, "runs", "2031-01-02", "prepared", "scenario-analyst.md")
	first := readStr(t, p)
	run(t, data, args...)
	if again := readStr(t, p); again != first {
		t.Error("two runs differ")
	}
	if !strings.Contains(first, "- Not included (size cap of 2500 characters for one name): `./pb facts TSTA --md`") {
		t.Errorf("no pointer for the cut block:\n%s", first)
	}
	if !strings.Contains(first, "price.monthly_closes: the last 24 of 36 dates; the rest: `./pb get TSTA financial_data.yaml price.monthly_closes`") {
		t.Errorf("series not cut:\n%s", first)
	}
	full := readStr(t, filepath.Join("testdata", "prepare", "golden", "moat-reviewer.md"))
	if !strings.Contains(full, "commentary[title=Economic Moat].text: text at 1200 of") {
		t.Errorf("long commentary not cut in the moat file")
	}
}

func TestRunPrepareRefuses(t *testing.T) {
	data := prepareData(t)
	for _, args := range [][]string{
		{"--agent", "stress-tester"}, {"--agent", "nobody"}, {"--agent", "moat-reviewer", "--tickers", "NOPE"},
	} {
		root := NewRoot(&strings.Builder{})
		root.SetArgs(append([]string{"--data", data, "run", "prepare", "--run", "2031-01-02"}, args...))
		root.SetErr(&strings.Builder{})
		if err := root.Execute(); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	// Codex's underscore names are the same agents.
	run(t, data, "run", "prepare", "--run", "2031-01-02", "--agent", "moat_reviewer")
	if _, err := os.Stat(filepath.Join(data, "runs", "2031-01-02", "prepared", "moat-reviewer.md")); err != nil {
		t.Error(err)
	}
}
