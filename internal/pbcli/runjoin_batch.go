package pbcli

// runjoin_batch.go - what pb run join needs once batches may run in parallel: the joined file records
// its parts and is rebuilt when more exist, says when it covers fewer names than the watchlist, merges
// the committee's per-batch verdict tables into one ranking, and joins scenario_inputs_part<N>.yaml.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/store"
)

// partsLinePrefix starts the line of a joined file that names its parts, in part order.
const partsLinePrefix = "Parts joined (pb run join): "

// joinedCountRe reads an older joined file's title, "(joined from 3 batch files)".
var joinedCountRe = regexp.MustCompile(`\(joined from (\d+) batch files?\)`)

// recordedParts is what an existing <base>.md says it was joined from: ok is false for a file an
// agent wrote whole. An older joined file without the parts line gives only its count.
func recordedParts(md string) (parts []string, count int, ok bool) {
	for _, l := range strings.Split(md, "\n") {
		if rest, found := strings.CutPrefix(strings.TrimSpace(l), partsLinePrefix); found {
			for _, p := range strings.Split(rest, ",") {
				if p = strings.TrimSpace(p); p != "" {
					parts = append(parts, p)
				}
			}
			return parts, len(parts), true
		}
	}
	if m := joinedCountRe.FindStringSubmatch(md); m != nil {
		n, _ := strconv.Atoi(m[1])
		return nil, n, true
	}
	return nil, 0, false
}

// rejoinReason says why a <base>.md that exists is rebuilt without --force: it was joined from fewer
// (or other) parts than exist now. "" keeps it: an agent's whole file, or a join of the same parts.
func rejoinReason(existing string, parts []string) string {
	rec, n, ok := recordedParts(existing)
	if !ok {
		return ""
	}
	if rec == nil {
		if len(parts) > n {
			return fmt.Sprintf("joined from %d batch files, %d exist now", n, len(parts))
		}
		return ""
	}
	have := map[string]bool{}
	for _, p := range rec {
		have[p] = true
	}
	var extra []string
	for _, p := range parts {
		if !have[p] {
			extra = append(extra, p)
		}
	}
	if len(extra) > 0 {
		return "not yet joined: " + strings.Join(extra, ", ")
	}
	return ""
}

// coverageNote is the first line of a joined file that covers fewer watchlist names than the
// watchlist holds: a name counts when it has a section, a row in a table or a place on an
// "Out of scope" line. "" when every name is covered or no watchlist is at hand.
func coverageNote(md string, order []string) string {
	if len(order) == 0 {
		return ""
	}
	seen := map[string]bool{}
	for _, l := range strings.Split(md, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "## "):
			seen[headTicker(strings.TrimPrefix(t, "## "))] = true
		case strings.HasPrefix(t, "|"):
			for _, c := range strings.Split(strings.Trim(t, "|"), "|") {
				seen[strings.ToUpper(strings.Trim(strings.TrimSpace(c), "*`"))] = true
			}
		case strings.HasPrefix(strings.ToLower(strings.TrimLeft(t, "-* ")), "out of scope"):
			for _, w := range strings.FieldsFunc(t, func(r rune) bool { return r == ' ' || r == ',' || r == ':' || r == ';' || r == '(' || r == ')' }) {
				seen[strings.ToUpper(strings.Trim(w, "*`."))] = true
			}
		}
	}
	var miss []string
	for _, t := range order {
		if !seen[strings.ToUpper(t)] {
			miss = append(miss, t)
		}
	}
	if len(miss) == 0 {
		return ""
	}
	return fmt.Sprintf("> Partial (pb run join): %d of %d watchlist names; not in any part yet: %s. Run pb run join again once the other batches are written.",
		len(order)-len(miss), len(order), strings.Join(miss, ", "))
}

// mdTableRows is one Markdown table of a section: the header cells, the separator line and the rows.
type mdTableRows struct {
	Head []string
	Sep  string
	Rows [][]string
}

// splitTables separates a section body into its tables and the lines outside them.
func splitTables(body string) (tables []mdTableRows, rest []string) {
	lines := strings.Split(body, "\n")
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "|") && i+1 < len(lines) && isSepRow(lines[i+1]) {
			t := mdTableRows{Head: tableCells(l), Sep: strings.TrimSpace(lines[i+1])}
			i += 2
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				t.Rows = append(t.Rows, tableCells(lines[i]))
			}
			i--
			tables = append(tables, t)
			continue
		}
		rest = append(rest, lines[i])
	}
	return tables, rest
}

var sepRowRe = regexp.MustCompile(`^\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?$`)

func isSepRow(l string) bool { return sepRowRe.MatchString(strings.TrimSpace(l)) }

func tableCells(l string) []string {
	l = strings.TrimSpace(l)
	l = strings.TrimSuffix(strings.TrimPrefix(l, "|"), "|")
	var out []string
	for _, c := range strings.Split(l, "|") {
		out = append(out, strings.TrimSpace(c))
	}
	return out
}

var firstNumRe = regexp.MustCompile(`-?\d+(?:\.\d+)?`)

// rankTable orders a merged verdict table the way each batch's own is ordered: BUY-WORTHY first,
// then WATCHLIST, then PASS, and by score (highest first) within each; a rank column is renumbered.
func rankTable(t mdTableRows) {
	col := func(name string) int {
		for i, h := range t.Head {
			if strings.EqualFold(strings.Trim(h, "* "), name) {
				return i
			}
		}
		return -1
	}
	vc, sc, rc := col("Verdict"), col("Score"), col("Rank")
	if rc < 0 {
		rc = col("#")
	}
	at := func(r []string, i int) string {
		if i < 0 || i >= len(r) {
			return ""
		}
		return r[i]
	}
	order := func(r []string) int {
		switch v := verdictOf(at(r, vc)); {
		case vc < 0:
			return 0
		case v == "BUY-WORTHY":
			return 0
		case v == "WATCHLIST":
			return 1
		case v == "PASS":
			return 2
		}
		return 3
	}
	score := func(r []string) (float64, bool) {
		m := firstNumRe.FindString(at(r, sc))
		if sc < 0 || m == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(m, 64)
		return f, err == nil
	}
	sort.SliceStable(t.Rows, func(i, j int) bool {
		a, b := t.Rows[i], t.Rows[j]
		if oa, ob := order(a), order(b); oa != ob {
			return oa < ob
		}
		x, okx := score(a)
		y, oky := score(b)
		if okx != oky {
			return okx
		}
		return x > y
	})
	if rc >= 0 {
		for i, r := range t.Rows {
			if rc < len(r) {
				r[rc] = strconv.Itoa(i + 1)
			}
		}
	}
}

func (t mdTableRows) String() string {
	var b strings.Builder
	b.WriteString("| " + strings.Join(t.Head, " | ") + " |\n" + t.Sep + "\n")
	for _, r := range t.Rows {
		b.WriteString("| " + strings.Join(r, " | ") + " |\n")
	}
	return b.String()
}

// verdictTableHead is the committee chair's batch-wide ranking section (committee-chair.md).
func verdictTableHead(head string) bool {
	h := strings.ToLower(head)
	return strings.HasPrefix(h, "verdict table") || h == "summary"
}

// mergeVerdictTables joins the batches' verdict tables (section by section, table by table) into one
// ranking; heads are the sections found, bodies their text per part. It returns the merged block and
// each part's section text left once its tables are taken out.
func mergeVerdictTables(names []string, bodies []string, head string) (merged string, rests []string) {
	var tables []mdTableRows
	for _, body := range bodies {
		ts, rest := splitTables(body)
		rests = append(rests, strings.TrimSpace(strings.Join(rest, "\n")))
		for k, t := range ts {
			if k >= len(tables) {
				tables = append(tables, mdTableRows{Head: t.Head, Sep: t.Sep})
			}
			tables[k].Rows = append(tables[k].Rows, t.Rows...)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### %s, all batches (ranked across %s)\n\n", head, strings.Join(names, ", "))
	for _, t := range tables {
		rankTable(t)
		b.WriteString(t.String() + "\n")
	}
	b.WriteString("Merged by pb run join from each batch's table: BUY-WORTHY first, then WATCHLIST and PASS, by score within each; each part's own notes follow under its file.\n\n")
	return b.String(), rests
}

// scenarioPartRe names a scenario analyst's batch inputs: scenario_inputs_part<N>.yaml.
var scenarioPartRe = regexp.MustCompile(`^scenario_inputs_part(\d+)\.yaml$`)

// scenarioJoinedPrefix starts the comment line a joined scenario_inputs.yaml records its parts in.
const scenarioJoinedPrefix = "# Parts joined (pb run join): "

// scenarioParts lists a run's scenario_inputs_part<N>.yaml (in the run folder or parts/), by part.
func scenarioParts(dir string) []string {
	var out []string
	for _, d := range []string{dir, filepath.Join(dir, "parts")} {
		ms, _ := filepath.Glob(filepath.Join(d, "scenario_inputs_part*.yaml"))
		for _, m := range ms {
			if scenarioPartRe.MatchString(filepath.Base(m)) {
				out = append(out, m)
			}
		}
	}
	no := func(p string) int {
		n, _ := strconv.Atoi(scenarioPartRe.FindStringSubmatch(filepath.Base(p))[1])
		return n
	}
	sort.SliceStable(out, func(i, j int) bool { return no(out[i]) < no(out[j]) })
	return out
}

// joinScenarioInputs merges the parts' names: lists into one document (the first part's other keys,
// in its order); a ticker in two parts keeps the later part's cases and is listed in dups.
func joinScenarioInputs(paths []string) (out []byte, dups []string, err error) {
	var top *yaml.Node
	var names []*yaml.Node
	at := map[string]int{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, nil, err
		}
		var doc yaml.Node
		if err := yaml.Unmarshal(b, &doc); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
			return nil, nil, fmt.Errorf("%s: not a mapping with a names: list", filepath.Base(p))
		}
		m := doc.Content[0]
		if top == nil {
			top = m
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value != "names" {
				continue
			}
			if m.Content[i+1].Kind != yaml.SequenceNode {
				return nil, nil, fmt.Errorf("%s: names is not a list", filepath.Base(p))
			}
			for _, n := range m.Content[i+1].Content {
				t := strings.ToUpper(nodeField(n, "ticker"))
				if k, seen := at[t]; seen && t != "" {
					names[k] = n
					dups = append(dups, t)
					continue
				}
				at[t] = len(names)
				names = append(names, n)
			}
		}
	}
	if top == nil {
		return nil, nil, nil
	}
	merged := &yaml.Node{Kind: yaml.MappingNode}
	hasNames := false
	for i := 0; i+1 < len(top.Content); i += 2 {
		v := top.Content[i+1]
		if top.Content[i].Value == "names" {
			v, hasNames = &yaml.Node{Kind: yaml.SequenceNode, Content: names}, true
		}
		merged.Content = append(merged.Content, top.Content[i], v)
	}
	if !hasNames {
		merged.Content = append(merged.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "names"}, &yaml.Node{Kind: yaml.SequenceNode, Content: names})
	}
	body, err := docfmt.MarshalYAML(merged)
	if err != nil {
		return nil, nil, err
	}
	var base []string
	for _, p := range paths {
		base = append(base, filepath.Base(p))
	}
	return append([]byte(scenarioJoinedPrefix+strings.Join(base, ", ")+"\n"), body...), dups, nil
}

func nodeField(n *yaml.Node, key string) string {
	if n.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return strings.TrimSpace(n.Content[i+1].Value)
		}
	}
	return ""
}

// joinRow is one file pb run join wrote or kept.
type joinRow struct {
	File       string   `yaml:"file"`
	Parts      []string `yaml:"parts"`
	Kept       bool     `yaml:"kept,omitempty"`
	Rebuilt    string   `yaml:"rebuilt,omitempty"`
	Partial    string   `yaml:"partial,omitempty"`
	Duplicates []string `yaml:"duplicates,omitempty"`
}

// joinScenarioFile writes dir/scenario_inputs.yaml from its parts: kept when it exists and is an
// agent's own file or a join of the same parts, unless force.
func joinScenarioFile(dir string, force bool) (*joinRow, error) {
	paths := scenarioParts(dir)
	if len(paths) == 0 {
		return nil, nil
	}
	p := filepath.Join(dir, "scenario_inputs.yaml")
	r := &joinRow{File: p}
	for _, x := range paths {
		r.Parts = append(r.Parts, filepath.Base(x))
	}
	if old, err := os.ReadFile(p); err == nil && !force {
		first, _, _ := bytes.Cut(old, []byte("\n"))
		rec, ok := strings.CutPrefix(string(first), scenarioJoinedPrefix)
		if !ok {
			r.Kept = true
			return r, nil
		}
		why := rejoinReason(partsLinePrefix+rec, r.Parts)
		if why == "" {
			r.Kept = true
			return r, nil
		}
		r.Rebuilt = why
	}
	out, dups, err := joinScenarioInputs(paths)
	if err != nil {
		return nil, err
	}
	r.Duplicates = dups
	return r, store.WriteFileAtomic(p, out)
}
