package pbcli

// screenmarks_test.go - a screen row's optional marks (tags, currencies, broker_ratios) survive a
// rewrite of screen.yaml and reach the page.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestScreenMarksReachThePage(t *testing.T) {
	var row ScreenCandidate
	in := `{rank: 1, ticker: TSTA, name: Test A, group: GOAT, reason: x, tags: [favorite, "theme:test-tools"], currencies: [XTS, USD], broker_ratios: {provider: Test Research, pe: 12.5, roe_pct: 9}}`
	if err := yaml.Unmarshal([]byte(in), &row); err != nil {
		t.Fatal(err)
	}
	out, err := yaml.Marshal(row)
	if err != nil || !strings.Contains(string(out), "theme:test-tools") || !strings.Contains(string(out), "provider: Test Research") {
		t.Fatalf("a mark was lost: %v\n%s", err, out)
	}
	data := t.TempDir()
	dir := filepath.Join(data, "runs", "2031-03-09")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "screen.yaml"), []byte("as_of: x\nstocks:\n- "+in+"\nfunds: []\n"), 0o644)
	run(t, data, "report", "build", "--run", "2031-03-09")
	b, err := os.ReadFile(filepath.Join(data, "report", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"tags":["favorite","theme:test-tools"]`, `"currencies":["XTS","USD"]`, `"provider":"Test Research","pe":12.5`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}
