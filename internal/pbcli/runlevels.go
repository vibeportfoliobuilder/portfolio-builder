package pbcli

// runlevels.go - the machine-readable levels the portfolio strategist (fit.md) and the committee
// chair (verdicts.md) end their file with, in one fenced block marked ```yaml pb-levels. pb run
// review reads it; pb run section and the report page leave it out of the prose.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v4"
)

// levelsOpenRe opens a pb-levels block; fenceCloseRe closes any fence.
var (
	levelsOpenRe = regexp.MustCompile("^[ \t]*```+[ \t]*yaml[ \t]+pb-levels[ \t]*$")
	fenceCloseRe = regexp.MustCompile("^[ \t]*```+[ \t]*$")
)

// LevelsCond is one condition on a data field: the file under the name's folder and a pb get path
// ("derived.yaml rules.safe_dividend"), and one of equals, below or above.
type LevelsCond struct {
	Field  string   `yaml:"field" json:"field"`
	Equals any      `yaml:"equals,omitempty" json:"equals,omitempty"`
	Below  *float64 `yaml:"below,omitempty" json:"below,omitempty"`
	Above  *float64 `yaml:"above,omitempty" json:"above,omitempty"`
}

// LevelsEntry is one name in a pb-levels block: the chair's verdict, score and (WATCHLIST names)
// trigger, the strategist's add and trim levels (price currency) and exit conditions.
type LevelsEntry struct {
	Ticker    string       `yaml:"ticker" json:"ticker"`
	Verdict   string       `yaml:"verdict,omitempty" json:"verdict,omitempty"`
	Score     *float64     `yaml:"score,omitempty" json:"score,omitempty"`
	Trigger   *LevelsCond  `yaml:"trigger,omitempty" json:"trigger,omitempty"`
	AddBelow  *float64     `yaml:"add_below,omitempty" json:"add_below,omitempty"`
	TrimAbove *float64     `yaml:"trim_above,omitempty" json:"trim_above,omitempty"`
	ExitIf    []LevelsCond `yaml:"exit_if,omitempty" json:"exit_if,omitempty"`
}

// cutLevels takes every pb-levels block out of a Markdown file: the rest, and each block's YAML.
// A file without one comes back unchanged.
func cutLevels(md string) (string, []string) {
	if !strings.Contains(md, "pb-levels") {
		return md, nil
	}
	var rest, cur strings.Builder
	var blocks []string
	in := false
	for _, line := range strings.SplitAfter(md, "\n") {
		t := strings.TrimRight(line, "\r\n")
		switch {
		case !in && levelsOpenRe.MatchString(t):
			in = true
		case in && fenceCloseRe.MatchString(t):
			in = false
			blocks = append(blocks, cur.String())
			cur.Reset()
		case in:
			cur.WriteString(line)
		default:
			rest.WriteString(line)
		}
	}
	if in { // an unclosed block runs to the end of the file
		blocks = append(blocks, cur.String())
	}
	if len(blocks) == 0 {
		return md, nil
	}
	return strings.TrimRight(rest.String(), "\n ") + "\n", blocks
}

// levelsBlock is blocks joined into one fenced pb-levels block (the form an agent writes).
func levelsBlock(blocks []string) string {
	var b strings.Builder
	b.WriteString("```yaml pb-levels\n")
	for _, s := range blocks {
		b.WriteString(strings.TrimRight(s, "\n "))
		b.WriteString("\n")
	}
	b.WriteString("```\n")
	return b.String()
}

// parseLevels decodes blocks into entries by ticker (upper case); a misspelled key is an error,
// never a level silently dropped.
func parseLevels(blocks []string) (map[string]LevelsEntry, error) {
	out := map[string]LevelsEntry{}
	for _, s := range blocks {
		var es []LevelsEntry
		dec := yaml.NewDecoder(bytes.NewReader([]byte(s)))
		dec.KnownFields(true)
		if err := dec.Decode(&es); err != nil && !errors.Is(err, io.EOF) {
			return out, err
		}
		for _, x := range es {
			t := dirName(x.Ticker)
			if t == "" {
				return out, fmt.Errorf("an entry has no ticker")
			}
			out[t] = x
		}
	}
	return out, nil
}
