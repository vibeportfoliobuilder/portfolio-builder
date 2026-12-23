package pack

// run.go - data/config.yaml's run: block, how /portfolio-run batches the analysts and when it asks
// the investor between them. Every key is optional; unset keeps the behaviour from before the block.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// The ask_before values: when /portfolio-run asks the investor before starting a subagent.
const (
	AskSubagent = "subagent" // before each subagent (and each batch); one at a time (unset)
	AskAgent    = "agent"    // once per agent stage, covering all its batches
	AskNone     = "none"     // never between stages; the three gates still ask
)

// RunConfig is the run: block. BatchSize is the names per agent call; ParallelBatches is how many
// batches of one stage run at once ("" or "1" one after another, a number, or "max"); AskBefore is
// one of the Ask* values.
type RunConfig struct {
	BatchSize       *int   `yaml:"batch_size,omitempty" json:"batch_size"`
	ParallelBatches string `yaml:"parallel_batches,omitempty" json:"parallel_batches"`
	AskBefore       string `yaml:"ask_before,omitempty" json:"ask_before"`
}

// LoadRun reads the run: block of dataDir/config.yaml; no file or no block is the zero RunConfig.
func LoadRun(dataDir string) (RunConfig, error) {
	p := filepath.Join(dataDir, "config.yaml")
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return RunConfig{}, nil
	}
	if err != nil {
		return RunConfig{}, err
	}
	var doc struct {
		Run RunConfig `yaml:"run"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return RunConfig{}, fmt.Errorf("%s: %w", p, err)
	}
	r := doc.Run
	r.ParallelBatches = strings.ToLower(strings.TrimSpace(r.ParallelBatches))
	r.AskBefore = strings.ToLower(strings.TrimSpace(r.AskBefore))
	if err := r.check(); err != nil {
		return RunConfig{}, fmt.Errorf("%s: run.%w", p, err)
	}
	return r, nil
}

func (r RunConfig) check() error {
	if r.BatchSize != nil && *r.BatchSize < 1 {
		return fmt.Errorf("batch_size: %d is not a number of names (1 or more)", *r.BatchSize)
	}
	if p := r.ParallelBatches; p != "" && p != "max" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 {
			return fmt.Errorf("parallel_batches: %q is not 1 or more, nor max", p)
		}
	}
	switch r.AskBefore {
	case "", AskSubagent, AskAgent, AskNone:
	default:
		return fmt.Errorf("ask_before: %q is not %s, %s or %s", r.AskBefore, AskSubagent, AskAgent, AskNone)
	}
	return nil
}

// Means says what each key does at its current value, unset included, for pb packs.
func (r RunConfig) Means() map[string]string {
	out := map[string]string{}
	if r.BatchSize == nil {
		out["batch_size"] = "unset: as before the key, one call per agent for the whole watchlist, batches only above about 25 names"
	} else {
		out["batch_size"] = fmt.Sprintf("%d names per agent call (batch files <base>_part<N>.md, joined with pb run join)", *r.BatchSize)
	}
	switch p := r.ParallelBatches; p {
	case "", "1":
		out["parallel_batches"] = "unset or 1: the batches of a stage run one after another"
	case "max":
		out["parallel_batches"] = "max: every batch of a stage starts at once; the stages still run in order"
	default:
		out["parallel_batches"] = "up to " + p + " batches of a stage at once; the stages still run in order, each waiting for its slowest batch"
	}
	switch r.AskBefore {
	case "", AskSubagent:
		out["ask_before"] = "unset or subagent: one subagent at a time, and the investor is asked before each further subagent (so no batches in parallel)"
	case AskAgent:
		out["ask_before"] = "agent: one ask per agent stage, covering all its batches (which may run in parallel up to parallel_batches)"
	case AskNone:
		out["ask_before"] = "none: no asks between the stages; the three gates still ask"
	}
	return out
}
