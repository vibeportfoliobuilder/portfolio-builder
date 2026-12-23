package pbcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
)

// pb packs prints data/config.yaml's run: block, and what an unset key means.
func TestPacksRunBlock(t *testing.T) {
	t.Cleanup(packtest.Activate) // a data folder with a config.yaml activates its packs
	type runOut struct {
		BatchSize       *int              `json:"batch_size"`
		ParallelBatches *string           `json:"parallel_batches"`
		AskBefore       *string           `json:"ask_before"`
		Means           map[string]string `json:"means"`
	}
	read := func(data string, args ...string) runOut {
		var m struct{ Run runOut }
		out := run(t, data, append([]string{"packs"}, args...)...)
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return m.Run
	}
	unset := read(t.TempDir(), "--brief")
	if unset.BatchSize != nil || unset.ParallelBatches != nil || unset.AskBefore != nil {
		t.Errorf("unset keys printed as values: %+v", unset)
	}
	if !strings.Contains(unset.Means["ask_before"], "before each further subagent") || !strings.Contains(unset.Means["parallel_batches"], "one after another") ||
		!strings.Contains(unset.Means["batch_size"], "25 names") {
		t.Errorf("unset meanings: %v", unset.Means)
	}
	data := t.TempDir()
	cfg := "country: exampleland\nbroker: examplebroker\nrun:\n  batch_size: 10\n  parallel_batches: max\n  ask_before: agent\n"
	if err := os.WriteFile(filepath.Join(data, "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	set := read(data)
	if set.BatchSize == nil || *set.BatchSize != 10 || set.ParallelBatches == nil || *set.ParallelBatches != "max" || set.AskBefore == nil || *set.AskBefore != "agent" {
		t.Errorf("set: %+v", set)
	}
	if !strings.Contains(set.Means["ask_before"], "one ask per agent stage") {
		t.Errorf("means: %v", set.Means)
	}
	if err := os.WriteFile(filepath.Join(data, "config.yaml"), []byte("run:\n  parallel_batches: 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := read(data); n.ParallelBatches == nil || *n.ParallelBatches != "3" || !strings.Contains(n.Means["parallel_batches"], "up to 3") {
		t.Errorf("a number: %+v", n)
	}
	for _, bad := range []string{"run:\n  ask_before: sometimes\n", "run:\n  parallel_batches: 0\n", "run:\n  batch_size: 0\n"} {
		if err := os.WriteFile(filepath.Join(data, "config.yaml"), []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		root := NewRoot(&strings.Builder{})
		root.SetArgs([]string{"--data", data, "packs"})
		root.SetErr(&strings.Builder{})
		if err := root.Execute(); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
