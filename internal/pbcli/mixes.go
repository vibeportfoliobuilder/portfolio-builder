package pbcli

// mixes.go - the mixes a run holds: the three /portfolio-builder writes, any candidate the run's
// mixes.yaml lists (a second builder's version, a variant the investor asked for), and the final one.

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// runMix is one mix of a run; File is relative to the run folder.
type runMix struct {
	Key   string `yaml:"key"`
	Label string `yaml:"label,omitempty"`
	File  string `yaml:"file,omitempty"`
}

// reportMixes are every run's mixes; the last is the investor's final one.
var reportMixes = []runMix{
	{"balanced", "Balanced", "allocation_balanced.yaml"},
	{"income", "Income tilt", "allocation_income.yaml"},
	{"growth", "Growth tilt", "allocation_growth.yaml"},
	{"final", "Final", "allocation_final.yaml"},
}

var mixKeyForm = regexp.MustCompile(`^[a-z0-9_-]+$`)

// candidateMixes reads the run's mixes.yaml: `mixes: [{key, label, file}]`, label and file optional
// (file: allocation_<key>.yaml, or a path below the run folder).
func (e *env) candidateMixes(run string) ([]runMix, error) {
	var doc struct {
		Mixes []runMix `yaml:"mixes"`
	}
	if _, err := e.readYAML(&doc, "runs", run, "mixes.yaml"); err != nil {
		return nil, err
	}
	taken := map[string]bool{"saved": true}
	for _, m := range reportMixes {
		taken[m.Key] = true
	}
	for i := range doc.Mixes {
		m := &doc.Mixes[i]
		if !mixKeyForm.MatchString(m.Key) || taken[m.Key] {
			return nil, fmt.Errorf("mixes.yaml: key %q is taken or not lower-case letters, digits, - and _", m.Key)
		}
		taken[m.Key] = true
		m.Label = cmpOrStr(m.Label, m.Key)
		m.File = cmpOrStr(m.File, "allocation_"+m.Key+".yaml")
		if !filepath.IsLocal(filepath.FromSlash(m.File)) {
			return nil, fmt.Errorf("mixes.yaml: %s: file %q is not inside the run folder", m.Key, m.File)
		}
	}
	return doc.Mixes, nil
}

// runMixes are the run's mixes in the report's order: the three, the candidates, the final one.
func (e *env) runMixes(run string) ([]runMix, error) {
	c, err := e.candidateMixes(run)
	n := len(reportMixes) - 1
	return slices.Concat(reportMixes[:n], c, reportMixes[n:]), err
}

// mixOfHeading is the mix a stress.md heading names: the name it holds first, the longest of those
// ("Income v2" is not the income mix, "Final (from income)" is the final one).
func mixOfHeading(mixes []runMix, heading string) string {
	h := strings.ToLower(heading)
	best, at, n := "", len(h), 0
	for _, m := range mixes {
		for _, name := range []string{m.Key, strings.ToLower(m.Label)} {
			if i := strings.Index(h, name); i >= 0 && (i < at || i == at && len(name) > n) {
				best, at, n = m.Key, i, len(name)
			}
		}
	}
	return best
}
