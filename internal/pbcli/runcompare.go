package pbcli

// runcompare.go - double research: two independent versions of one research file
// (<stem>.a.md and <stem>.b.md). pb run compare lists, per name, where their labels differ;
// pb run merge writes the one <stem>.md the next agent reads, holding both versions.

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/store"
)

// mergeHeader opens a merged file: the chair weighs evidence, not models, so neither is named.
const mergeHeader = "This analyst ran twice, independently, on the same names and data. Review 1 and Review 2 below are " +
	"both complete. Where they agree, treat the point as confirmed; where they disagree, weigh the evidence " +
	"each cites against the data files and say which you follow and why."

// compareKinds are the research files compare reads, by file name, and the labels each carries.
var compareKinds = []struct {
	Kind, Prefix, Glob string
	Fields             []string
}{
	{"moat", "moat_review", "moat_review.md", []string{"moat"}},
	{"ceo", "ceo_review", "ceo_review.md", []string{"ceo"}},
	{"scenario", "scenarios", "scenarios.md", []string{"base_price_cagr_pct", "base_net_yoc_y10_pct", "bear_attractive"}},
	{"news", "news_macro", "news_macro*.md", []string{"news_class", "news_overall"}},
}

// label is one field's value in one file, and where in the file it was read.
type label struct {
	Value string
	Num   *float64
	From  string
}

var (
	moatResultRe = regexp.MustCompile(`(?im)^[\s*-]*\**result\**\s*:?\s*\**\s*(CONSISTENT|DISAGREES|UNTESTABLE)\b\**\s*(?:\(([^)\n]*)\))?`)
	ceoPassRe    = regexp.MustCompile(`(?im)^[\s*-]*\**pass\w*\b[^\n?]*\?\**\s*:?\s*\**\s*(YES|NO|CONDITIONAL)\b`)
	labelWordRe  = map[string]*regexp.Regexp{
		"moat":            regexp.MustCompile(`(?i)\b(CONSISTENT|DISAGREES|UNTESTABLE)\b`),
		"ceo":             regexp.MustCompile(`(?i)\b(CONDITIONAL|YES|NO)\b`),
		"news_overall":    regexp.MustCompile(`(?i)\b(ALL CLEAR|WATCH|ALERT)\b`),
		"bear_attractive": regexp.MustCompile(`(?i)\b(YES|NO|PARTLY|MARGINAL)\b`),
	}
	numRe       = regexp.MustCompile(`[-+]?\d+(?:\.\d+)?`)
	newsBlockRe = regexp.MustCompile(`(?i)^(serious issues?|temporary pain|noise)\b`)
	noneItemRe  = regexp.MustCompile(`(?i)^\W*(none|nothing|no |n/a|-\s*$)`)
)

// mdRow is one table row keyed by its header cells (lower case), and the table's line.
type mdRow struct {
	Cells map[string]string
	Line  int
}

// tableRows reads every Markdown table of md into rows keyed by ticker (the "Ticker" column, else
// the first cell).
func tableRows(md string) map[string][]mdRow {
	out := map[string][]mdRow{}
	lines := strings.Split(md, "\n")
	cells := func(l string) []string {
		l = strings.TrimSpace(l)
		l = strings.TrimSuffix(strings.TrimPrefix(l, "|"), "|")
		var c []string
		for _, x := range strings.Split(l, "|") {
			c = append(c, strings.TrimSpace(x))
		}
		return c
	}
	sepRe := regexp.MustCompile(`^\|?\s*:?-{2,}`)
	for i := 0; i+1 < len(lines); i++ {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "|") || !sepRe.MatchString(strings.TrimSpace(lines[i+1])) {
			continue
		}
		head := cells(lines[i])
		tcol := 0
		for k, h := range head {
			if strings.EqualFold(strings.Trim(h, "*` "), "ticker") {
				tcol = k
			}
		}
		for j := i + 2; j < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j]), "|"); j++ {
			c := cells(lines[j])
			if tcol >= len(c) {
				continue
			}
			row := mdRow{Cells: map[string]string{}, Line: i}
			for k, h := range head {
				if k < len(c) {
					row.Cells[strings.ToLower(strings.Trim(h, "*` "))] = strings.Trim(c[k], "*` ")
				}
			}
			t := headTicker(strings.Trim(c[tcol], "*` "))
			out[t] = append(out[t], row)
		}
		i++
	}
	return out
}

// column is the first cell of a ticker's rows whose header matches every word in want.
func column(rows []mdRow, want ...string) (string, string, bool) {
	for _, r := range rows {
		var hs []string
		for h := range r.Cells {
			hs = append(hs, h)
		}
		sort.Strings(hs)
	next:
		for _, h := range hs {
			for _, w := range want {
				if !strings.Contains(h, w) {
					continue next
				}
			}
			return r.Cells[h], h, true
		}
	}
	return "", "", false
}

// normAxis makes "rating and trend" and "both" one axis.
func normAxis(a string) string {
	a = strings.ToLower(strings.TrimSpace(a))
	switch {
	case a == "":
		return ""
	case strings.Contains(a, "both") || strings.Contains(a, "rating") && strings.Contains(a, "trend"):
		return "both"
	case strings.Contains(a, "trend"):
		return "trend"
	case strings.Contains(a, "rating"):
		return "rating"
	}
	return a
}

// fileLabels reads the labels of every name in one research file.
func fileLabels(kind, md string, tickers map[string]bool) (map[string]map[string]label, []string) {
	_, secs := splitOrdered(md)
	body := map[string]string{}
	var order []string
	for _, s := range secs {
		if !isTickerHead(s.Head, tickers) {
			continue
		}
		t := headTicker(s.Head)
		if _, ok := body[t]; !ok {
			order = append(order, t)
			body[t] = s.Body
		}
	}
	rows := tableRows(md)
	for _, t := range slices.Sorted(maps.Keys(rows)) {
		if _, ok := body[t]; !ok && (len(tickers) == 0 && tickerHeadRe.MatchString(t+" — x") || tickers[t]) {
			order = append(order, t)
			body[t] = ""
		}
	}
	out := map[string]map[string]label{}
	set := func(t, f string, l label) {
		if out[t] == nil {
			out[t] = map[string]label{}
		}
		out[t][f] = l
	}
	word := func(f, cell string) string {
		if m := labelWordRe[f].FindString(cell); m != "" {
			return strings.ToUpper(m)
		}
		return ""
	}
	for _, t := range order {
		b, r := body[t], rows[t]
		switch kind {
		case "moat":
			if m := moatResultRe.FindStringSubmatch(b); m != nil {
				v := strings.ToUpper(m[1])
				if ax := normAxis(m[2]); v == "DISAGREES" && ax != "" {
					v += " (" + ax + ")"
				}
				set(t, "moat", label{Value: v, From: "the name's Result line"})
			} else if c, h, ok := column(r, "result"); ok && word("moat", c) != "" {
				v := word("moat", c)
				if ax, _, ok := column(r, "axis"); ok && v == "DISAGREES" && normAxis(ax) != "" && ax != "-" {
					v += " (" + normAxis(ax) + ")"
				}
				set(t, "moat", label{Value: v, From: "the table's " + h + " column"})
			}
		case "ceo":
			if m := ceoPassRe.FindStringSubmatch(b); m != nil {
				set(t, "ceo", label{Value: strings.ToUpper(m[1]), From: "the name's pass line"})
			} else if c, h, ok := column(r, "pass"); ok && word("ceo", c) != "" {
				set(t, "ceo", label{Value: word("ceo", c), From: "the table's " + h + " column"})
			}
		case "news":
			if c, h, ok := column(r, "overall"); ok && word("news_overall", c) != "" {
				set(t, "news_overall", label{Value: word("news_overall", c), From: "the table's " + h + " column"})
			}
			if v, from := newsClass(b, r); v != "" {
				set(t, "news_class", label{Value: v, From: from})
			}
		case "scenario":
			if c, h, ok := column(r, "cagr", "base"); ok {
				if n := firstNum(c); n != nil {
					set(t, "base_price_cagr_pct", label{Value: fmtPct(*n), Num: n, From: "the table's " + h + " column"})
				}
			}
			if c, h, ok := column(r, "yoc", "base"); ok {
				parts := strings.Split(c, "/")
				if len(parts) == 3 {
					c = parts[1]
				}
				if n := firstNum(c); n != nil {
					set(t, "base_net_yoc_y10_pct", label{Value: fmtPct(*n), Num: n, From: "the table's " + h + " column"})
				}
			}
			if c, h, ok := column(r, "bear", "attractive"); ok && word("bear_attractive", c) != "" {
				set(t, "bear_attractive", label{Value: word("bear_attractive", c), From: "the table's " + h + " column"})
			}
		}
	}
	return out, order
}

// newsClass is the name's most severe item class: the table's item counts (Noise / Temp /
// Serious), else the "### Serious issues / Temporary pain / Noise" blocks that list an item.
func newsClass(body string, rows []mdRow) (string, string) {
	if c, h, ok := column(rows, "items"); ok {
		var ns []float64
		for _, m := range numRe.FindAllString(c, -1) {
			f, _ := strconv.ParseFloat(m, 64)
			ns = append(ns, f)
		}
		if len(ns) == 3 {
			for i, k := range []string{"SERIOUS ISSUE", "TEMPORARY PAIN", "NOISE"} {
				if ns[2-i] > 0 {
					return k, "the table's " + h + " column"
				}
			}
			return "NO ITEMS", "the table's " + h + " column"
		}
	}
	found := map[string]bool{}
	seen := false
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		h := strings.TrimSpace(strings.TrimLeft(l, "#"))
		if !strings.HasPrefix(l, "###") {
			continue
		}
		m := newsBlockRe.FindString(h)
		if m == "" {
			continue
		}
		seen = true
		for _, x := range lines[i+1:] {
			if strings.HasPrefix(x, "#") {
				break
			}
			x = strings.TrimSpace(x)
			item := strings.HasPrefix(x, "-") || strings.HasPrefix(x, "*") || regexp.MustCompile(`^\d+\.`).MatchString(x) ||
				strings.HasPrefix(x, "|") && !strings.Contains(x, "---")
			if item && !noneItemRe.MatchString(strings.TrimLeft(x, "-*| 0123456789.")) {
				found[strings.ToLower(m)[:4]] = true
				break
			}
		}
	}
	for _, k := range []struct{ key, v string }{{"seri", "SERIOUS ISSUE"}, {"temp", "TEMPORARY PAIN"}, {"nois", "NOISE"}} {
		if found[k.key] {
			return k.v, "the name's item blocks"
		}
	}
	if seen {
		return "NO ITEMS", "the name's item blocks"
	}
	return "", ""
}

func firstNum(s string) *float64 {
	s = strings.ReplaceAll(s, "−", "-")
	m := numRe.FindString(s)
	if m == "" {
		return nil
	}
	f, err := strconv.ParseFloat(m, 64)
	if err != nil {
		return nil
	}
	return &f
}

func fmtPct(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) + "%" }

// researchKind names a research file's kind by its file name, else by its title.
func researchKind(name, md string) (int, bool) {
	base := strings.ToLower(filepath.Base(name))
	for i, k := range compareKinds {
		if strings.HasPrefix(base, k.Prefix) {
			return i, true
		}
	}
	title := strings.ToLower(strings.SplitN(strings.TrimSpace(md), "\n", 2)[0])
	for i, w := range []string{"moat review", "ceo", "scenarios", "news"} {
		if strings.HasPrefix(title, "# "+w) {
			return i, true
		}
	}
	return 0, false
}

// cmpPair is one pair of files compare reads (rel: as a pb run section argument).
type cmpPair struct {
	Kind         int
	A, B         string // display names
	RelA, RelB   string
	MdA, MdB     string
	Merged       string // the merged <stem>.md beside a .a/.b pair, when it exists
	MergedExists bool
}

// cmpField is one field of one name in both files.
type cmpField struct {
	A    string   `yaml:"a"`
	B    string   `yaml:"b"`
	From string   `yaml:"from"`
	Read []string `yaml:"read,omitempty"`
}

type cmpRow struct {
	Ticker   string              `yaml:"ticker"`
	Disagree []string            `yaml:"disagree"`
	Fields   map[string]cmpField `yaml:"fields"`
	Read     []string            `yaml:"read,omitempty"`
}

// compare lists every name's labels in both files; a figure differs when more than pp apart.
func comparePairs(pairs []cmpPair, tickers map[string]bool, pp float64) ([]cmpRow, []string) {
	idx := map[string]int{}
	var rows []cmpRow
	var gaps []string
	for _, p := range pairs {
		k := compareKinds[p.Kind]
		la, oa := fileLabels(k.Kind, p.MdA, tickers)
		lb, ob := fileLabels(k.Kind, p.MdB, tickers)
		seen := map[string]bool{}
		for _, t := range append(oa, ob...) {
			if seen[t] {
				continue
			}
			seen[t] = true
			i, ok := idx[t]
			if !ok {
				idx[t] = len(rows)
				i = len(rows)
				rows = append(rows, cmpRow{Ticker: t, Fields: map[string]cmpField{}, Disagree: []string{}})
			}
			r := &rows[i]
			read := []string{"./pb run section " + p.RelA + " " + t, "./pb run section " + p.RelB + " " + t}
			if p.MergedExists {
				read = []string{"./pb run section " + p.Merged + " " + t}
			}
			differs := false
			for _, f := range k.Fields {
				a, b := la[t][f], lb[t][f]
				na, nb := orGap(a.Value), orGap(b.Value)
				from := strings.TrimPrefix(strings.Join(uniq([]string{fromOf("a", a), fromOf("b", b)}), "; "), "; ")
				fl := cmpField{A: na, B: nb, From: from}
				d := false
				switch {
				case a.Value == "" && b.Value == "":
					gaps = append(gaps, fmt.Sprintf("%s %s: DATA UNAVAILABLE in both files (%s, %s)", t, f, p.A, p.B))
				case a.Num != nil && b.Num != nil:
					d = math.Abs(*a.Num-*b.Num) > pp+1e-9
				default:
					d = a.Value != b.Value
				}
				if d {
					fl.Read = read
					r.Disagree, differs = append(r.Disagree, f), true
				}
				r.Fields[f] = fl
			}
			if differs {
				r.Read = append(r.Read, read...)
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return len(rows[i].Disagree) > 0 && len(rows[j].Disagree) == 0 })
	return rows, gaps
}

func orGap(v string) string {
	if v == "" {
		return "DATA UNAVAILABLE"
	}
	return v
}

func fromOf(side string, l label) string {
	if l.From == "" {
		return ""
	}
	return side + ": " + l.From
}

func uniq(xs []string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	if len(out) == 2 && strings.TrimPrefix(out[0], "a: ") == strings.TrimPrefix(out[1], "b: ") {
		return []string{strings.TrimPrefix(out[0], "a: ")}
	}
	return out
}

// versionRe names one version of a double-research file: <stem>.a.md or <stem>.b.md.
var versionRe = regexp.MustCompile(`^(.+)\.([ab])\.md$`)

// resolve finds a file or folder: under the data folder first, then as given (a sandbox copy's
// data/runs/<date>). Nothing under a secrets folder is read.
func (e *env) resolve(arg string) (string, error) {
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(arg)), "/") {
		if part == "secrets" {
			return "", fmt.Errorf("%s: a secrets folder is never read", arg)
		}
	}
	for _, p := range []string{e.path(arg), e.path("runs", arg), arg} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	if !strings.ContainsAny(arg, `/\`) {
		if p := e.path("runs", e.latestRun(), arg); fileExists(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s: no such file or folder (under %s, nor as given)", arg, e.data)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// rel is p as pb run section takes it: relative to the data folder when inside it.
func (e *env) rel(p string) string {
	abs, _ := filepath.Abs(p)
	data, _ := filepath.Abs(e.data)
	if r, err := filepath.Rel(data, abs); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return p
}

// readVersion reads <stem>.<v>.md, else its batch files (<stem>.<v>_partN.md) joined.
func readVersion(dir, stem, v string, tickers map[string]bool) (string, string, error) {
	name := stem + "." + v + ".md"
	if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
		return name, string(b), nil
	} else if !os.IsNotExist(err) {
		return "", "", err
	}
	parts := runParts(dir, stem+"."+v+"_part*.md")[name]
	if len(parts) == 0 {
		return "", "", fmt.Errorf("%s: no such file (nor %s.%s_part<N>.md batch files)", filepath.Join(dir, name), stem, v)
	}
	names, contents, err := readParts(parts)
	if err != nil {
		return "", "", err
	}
	return name, joinParts(names, contents, tickers), nil
}

func (e *env) pairFiles(a, b string, tickers map[string]bool) ([]cmpPair, error) {
	pa, err := e.resolve(a)
	if err != nil {
		return nil, err
	}
	pb, err := e.resolve(b)
	if err != nil {
		return nil, err
	}
	sa, _ := os.Stat(pa)
	sb, _ := os.Stat(pb)
	if sa.IsDir() != sb.IsDir() {
		return nil, fmt.Errorf("give two files or two run folders, not one of each")
	}
	if !sa.IsDir() {
		ma, err := os.ReadFile(pa)
		if err != nil {
			return nil, err
		}
		mb, err := os.ReadFile(pb)
		if err != nil {
			return nil, err
		}
		k, ok := researchKind(pa, string(ma))
		if !ok {
			return nil, fmt.Errorf("%s: not a moat, CEO, scenario or news file (by its name or title)", a)
		}
		p := cmpPair{Kind: k, A: filepath.Base(pa), B: filepath.Base(pb), RelA: e.rel(pa), RelB: e.rel(pb), MdA: string(ma), MdB: string(mb)}
		ma2, mb2 := versionRe.FindStringSubmatch(filepath.Base(pa)), versionRe.FindStringSubmatch(filepath.Base(pb))
		if ma2 != nil && mb2 != nil && ma2[1] == mb2[1] && filepath.Dir(pa) == filepath.Dir(pb) {
			m := filepath.Join(filepath.Dir(pa), ma2[1]+".md")
			p.Merged, p.MergedExists = e.rel(m), fileExists(m)
		}
		return []cmpPair{p}, nil
	}
	var out []cmpPair
	for i, k := range compareKinds {
		na, ma, err := agentFile(pa, k.Glob, tickers)
		if err != nil {
			return nil, err
		}
		nb, mb, err := agentFile(pb, k.Glob, tickers)
		if err != nil {
			return nil, err
		}
		if na == "" || nb == "" {
			continue
		}
		out = append(out, cmpPair{Kind: i, A: e.rel(filepath.Join(pa, na)), B: e.rel(filepath.Join(pb, nb)),
			RelA: e.rel(filepath.Join(pa, strings.Fields(na)[0])), RelB: e.rel(filepath.Join(pb, strings.Fields(nb)[0])), MdA: ma, MdB: mb})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s and %s share no moat, CEO, scenario or news file", a, b)
	}
	return out, nil
}

// runPairs finds every <stem>.a.md / <stem>.b.md pair (or their batch files) of a run folder.
func (e *env) runPairs(run string, tickers map[string]bool) ([]cmpPair, error) {
	dir := e.path("runs", run)
	stems := map[string]bool{}
	for _, d := range []string{dir, filepath.Join(dir, "parts")} {
		ms, _ := filepath.Glob(filepath.Join(d, "*.a*.md"))
		for _, m := range ms {
			base := filepath.Base(m)
			if p := partRe.FindStringSubmatch(base); p != nil {
				base = p[1] + ".md"
			}
			if v := versionRe.FindStringSubmatch(base); v != nil && v[2] == "a" {
				stems[v[1]] = true
			}
		}
	}
	var keys []string
	for s := range stems {
		keys = append(keys, s)
	}
	sort.Strings(keys)
	var out []cmpPair
	for _, s := range keys {
		na, ma, err := readVersion(dir, s, "a", tickers)
		if err != nil {
			return nil, err
		}
		nb, mb, err := readVersion(dir, s, "b", tickers)
		if err != nil {
			return nil, err
		}
		k, ok := researchKind(na, ma)
		if !ok {
			continue
		}
		m := filepath.Join(dir, s+".md")
		out = append(out, cmpPair{Kind: k, A: na, B: nb, RelA: e.rel(filepath.Join(dir, na)), RelB: e.rel(filepath.Join(dir, nb)),
			MdA: ma, MdB: mb, Merged: e.rel(m), MergedExists: fileExists(m)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no <file>.a.md / <file>.b.md pair of a moat, CEO, scenario or news file", dir)
	}
	return out, nil
}

func compareCmd(e *env) *cobra.Command {
	var run string
	var pp float64
	c := &cobra.Command{
		Use:   "compare [<a> <b>] [--run <date>] [--pp N] [--md]",
		Short: "List, per name, where two versions of the moat, CEO, scenario or news file disagree",
		Long: `Reads two versions of a research file (the double research's <file>.a.md and <file>.b.md, or two
run folders) and prints per name the labels each gives, disagreements first, with the pb run section
commands that print the two versions' sections:
  moat_review   moat: CONSISTENT / DISAGREES (rating|trend|both) / UNTESTABLE (the name's Result line,
                else the Summary table's Result and Axis columns)
  ceo_review    ceo: YES / NO / CONDITIONAL (the name's "Pass the CEO filter" line, else the table)
  scenarios     base_price_cagr_pct and base_net_yoc_y10_pct (the Summary table's base figures; they
                differ when more than --pp points apart) and bear_attractive
  news_macro    news_class: the most severe item (SERIOUS ISSUE / TEMPORARY PAIN / NOISE / NO ITEMS,
                from the Status table's item counts, else the name's item blocks) and news_overall
                (ALL CLEAR / WATCH / ALERT, the Status table)
A label a file does not state is DATA UNAVAILABLE: missing in one file is a disagreement, missing in
both is listed under gaps. Arguments are paths under the data folder (a bare file name is read from
the newest run), else as given. With --run and no arguments, every <file>.a.md / <file>.b.md pair of
that run folder (batch files <file>.a_partN.md are joined) is compared. Read-only.
Examples:
  pb run compare --run <date> --md
  pb run compare runs/<date>/moat_review.a.md runs/<date>/moat_review.b.md
  pb run compare runs/<date> runs/<other date> --md`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 && len(args) != 2 {
				return fmt.Errorf("give two files or folders, or --run <date> alone")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			tickers, err := e.watchTickers()
			if err != nil {
				return err
			}
			var pairs []cmpPair
			if len(args) == 2 {
				pairs, err = e.pairFiles(args[0], args[1], tickers)
			} else {
				if run == "" {
					run = e.latestRun()
				}
				pairs, err = e.runPairs(run, tickers)
			}
			if err != nil {
				return err
			}
			rows, gaps := comparePairs(pairs, tickers, pp)
			n := 0
			for _, r := range rows {
				if len(r.Disagree) > 0 {
					n++
				}
			}
			if e.md {
				_, err := fmt.Fprint(e.out, compareMD(pairs, rows, gaps, n, pp))
				return err
			}
			var files []map[string]string
			for _, p := range pairs {
				files = append(files, map[string]string{"kind": compareKinds[p.Kind].Kind, "a": p.RelA, "b": p.RelB})
			}
			return e.printJSON(map[string]any{"compared": files, "tolerance_pp": pp, "names": len(rows),
				"names_disagreeing": n, "rows": rows, "gaps": gaps})
		},
	}
	c.Flags().StringVar(&run, "run", "", "run date whose <file>.a.md / <file>.b.md pairs to compare (default: the newest)")
	c.Flags().Float64Var(&pp, "pp", 1, "percentage points two scenario figures may differ by and still agree")
	return c
}

func compareMD(pairs []cmpPair, rows []cmpRow, gaps []string, n int, pp float64) string {
	var b strings.Builder
	b.WriteString("# Double research: where the two versions disagree\n\n")
	for _, p := range pairs {
		fmt.Fprintf(&b, "- %s: A = %s, B = %s\n", compareKinds[p.Kind].Kind, p.RelA, p.RelB)
	}
	fmt.Fprintf(&b, "\n%d names, %d with a disagreement (scenario figures differ when more than %g percentage points apart).\n\n", len(rows), n, pp)
	var fields []string
	for _, p := range pairs {
		fields = append(fields, compareKinds[p.Kind].Fields...)
	}
	b.WriteString("## Disagreements\n\n")
	var dis [][]string
	for _, r := range rows {
		for _, f := range r.Disagree {
			fl := r.Fields[f]
			dis = append(dis, []string{r.Ticker, f, fl.A, fl.B, "`" + strings.Join(fl.Read, "`, `") + "`"})
		}
	}
	if len(dis) == 0 {
		b.WriteString("None: the two versions give the same labels for every name.\n\n")
	} else {
		b.WriteString(mdTable([]string{"Ticker", "Field", "A", "B", "Read"}, dis) + "\n")
	}
	b.WriteString("## Every name (A / B)\n\n")
	var all [][]string
	for _, r := range rows {
		row := []string{r.Ticker}
		for _, f := range fields {
			fl, ok := r.Fields[f]
			switch {
			case !ok:
				row = append(row, "–")
			case fl.A == fl.B:
				row = append(row, fl.A)
			default:
				row = append(row, "**"+fl.A+" / "+fl.B+"**")
			}
		}
		all = append(all, row)
	}
	b.WriteString(mdTable(append([]string{"Ticker"}, fields...), all))
	if len(gaps) > 0 {
		b.WriteString("\n## Gaps\n\n")
		for _, g := range gaps {
			b.WriteString("- " + g + "\n")
		}
	}
	return b.String()
}

// demote lowers every heading of md (outside code fences) by one level, at most to ######.
func demote(md string) string {
	lines := strings.Split(md, "\n")
	fence := false
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			continue
		}
		if !fence && strings.HasPrefix(l, "#") {
			n := len(l) - len(strings.TrimLeft(l, "#"))
			if n < 6 && len(l) > n && l[n] == ' ' {
				lines[i] = "#" + l
			}
		}
	}
	return strings.Join(lines, "\n")
}

// mergeVersions writes the merged file: the header, each version's intro and batch-wide sections
// (as "#### <heading> (<file>)", so pb run section --summary prints both summaries), then one
// "## <T> — …" section per name holding "### Review 1 (<file>)" and "### Review 2 (<file>)".
func mergeVersions(names, contents []string, tickers map[string]bool) (string, int, map[string][]string) {
	type ver struct {
		intro  string
		other  []mdSection
		secs   map[string]mdSection
		titled string
	}
	var vs []ver
	var order []string
	seen := map[string]bool{}
	for _, c := range contents {
		intro, sections := splitOrdered(c)
		v := ver{secs: map[string]mdSection{}}
		var rest []string
		for _, l := range strings.Split(intro, "\n") {
			if v.titled == "" && strings.HasPrefix(l, "# ") {
				v.titled = strings.TrimSpace(l)
				continue
			}
			rest = append(rest, l)
		}
		v.intro = strings.TrimSpace(strings.Join(rest, "\n"))
		for _, s := range sections {
			if !isTickerHead(s.Head, tickers) {
				v.other = append(v.other, s)
				continue
			}
			t := headTicker(s.Head)
			if _, dup := v.secs[t]; dup {
				continue
			}
			v.secs[t] = s
			if !seen[t] {
				seen[t] = true
				order = append(order, t)
			}
		}
		vs = append(vs, v)
	}
	title := cmpOr(vs[0].titled, vs[1].titled)
	if title == "" {
		title = "# " + strings.TrimSuffix(versionRe.ReplaceAllString(names[0], "$1"), ".md")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s (two independent reviews)\n\n%s\n\n", title, mergeHeader)
	for i, v := range vs {
		fmt.Fprintf(&b, "### From %s (Review %d)\n\n", names[i], i+1)
		if v.intro != "" {
			b.WriteString(demote(v.intro) + "\n\n")
		}
		for _, s := range v.other {
			fmt.Fprintf(&b, "#### %s (%s)\n\n%s\n\n", s.Head, names[i], demote(demote(s.Body)))
		}
	}
	missing := map[string][]string{}
	for _, t := range order {
		head := ""
		for _, v := range vs {
			if s, ok := v.secs[t]; ok && head == "" {
				head = s.Head
			}
		}
		fmt.Fprintf(&b, "## %s (Review 1, Review 2)\n\n", head)
		for i, v := range vs {
			fmt.Fprintf(&b, "### Review %d (%s)\n\n", i+1, names[i])
			s, ok := v.secs[t]
			if !ok {
				missing[names[i]] = append(missing[names[i]], t)
				fmt.Fprintf(&b, "Review %d has no section for %s: DATA UNAVAILABLE from this review.\n\n", i+1, t)
				continue
			}
			if s.Head != head {
				fmt.Fprintf(&b, "*Review %d's heading: %s*\n\n", i+1, s.Head)
			}
			if body := strings.TrimSpace(demote(s.Body)); body != "" {
				b.WriteString(body + "\n\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n", len(order), missing
}

func mergeCmd(e *env) *cobra.Command {
	var run string
	var force bool
	c := &cobra.Command{
		Use:   "merge <file.md> [--run <date>] [--force]",
		Short: "Write <file>.md from the double research's two versions, <file>.a.md and <file>.b.md",
		Long: `Double research runs a research agent twice, independently, on two models: one writes <file>.a.md,
the other <file>.b.md (or their batch files <file>.a_partN.md, joined on the fly). merge writes
<file>.md beside them, the file the next agent and pb report build read:
  # <title> (two independent reviews)
  a header: where the reviews agree, treat the point as confirmed; where they disagree, weigh the
  evidence each cites against the data and say which you follow
  ### From <file>.a.md (Review 1), its intro and "#### <heading> (<file>.a.md)" sections (Summary,
  Sources …), then the same for Review 2
  ## <T> — <name> (Review 1, Review 2), per name, with "### Review 1 (<file>.a.md)" and
  "### Review 2 (<file>.b.md)" holding each version's section, its headings one level lower
So pb run section <file>.md <T> prints both reviews of a name and --summary both summaries. A name
only one version covers says DATA UNAVAILABLE for the other. The models are not named. An existing
<file>.md is kept unless --force. A bare file name is read from the run folder (--run, default the
newest). pb run compare lists the disagreements.
Example:
  pb run merge moat_review.md --run <date>`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clean := filepath.Clean(args[0])
			if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || !strings.HasSuffix(clean, ".md") {
				return fmt.Errorf("%s: give a .md file name, or its path under the data folder", args[0])
			}
			if v := versionRe.FindStringSubmatch(filepath.Base(clean)); v != nil {
				clean = filepath.Join(filepath.Dir(clean), v[1]+".md")
			}
			var dir string
			if strings.ContainsAny(args[0], `/\`) {
				dir = e.path(filepath.Dir(clean))
			} else {
				if run == "" {
					run = e.latestRun()
				}
				dir = e.path("runs", run)
			}
			stem := strings.TrimSuffix(filepath.Base(clean), ".md")
			tickers, err := e.watchTickers()
			if err != nil {
				return err
			}
			var names, contents []string
			for _, v := range []string{"a", "b"} {
				n, c, err := readVersion(dir, stem, v, tickers)
				if err != nil {
					return err
				}
				names, contents = append(names, n), append(contents, c)
			}
			out := filepath.Join(dir, stem+".md")
			md, count, missing := mergeVersions(names, contents, tickers)
			kept := fileExists(out) && !force
			if !kept {
				if err := store.WriteFileAtomic(out, []byte(md)); err != nil {
					return err
				}
			}
			res := map[string]any{"file": e.rel(out), "from": names, "names": count, "kept": kept}
			if kept {
				res["note"] = "the file exists and is kept: --force rewrites it"
			}
			if len(missing) > 0 {
				res["missing"] = missing
			}
			return e.printJSON(res)
		},
	}
	c.Flags().StringVar(&run, "run", "", "run date for a bare file name (default: the newest data/runs/<date>)")
	c.Flags().BoolVar(&force, "force", false, "rewrite a <file>.md that already exists")
	return c
}
