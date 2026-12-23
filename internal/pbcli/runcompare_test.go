package pbcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cmpRun = "runs/2031-03-08/"

var cmpFiles = map[string]string{
	"moat_review.a.md": `# Moat Review — watchlist of 2031-03-08 — by Hamilton the Moat Reviewer

## Summary
| Ticker | Name | Moat / trend | Result | Axis | Confidence |
|---|---|---|---|---|---|
| TSTA | Test A | Wide / stable | CONSISTENT | - | H |
| TSTB | Test B | Narrow / stable | DISAGREES | trend | M |

## TSTA — Test A Corp
- Result: CONSISTENT — confidence H
### Trend test
Flat.

## TSTB — Test B Corp
- Result: **DISAGREES (trend)** — confidence M
### Trend test
Down in review one.

## Sources
- example.test, 2031-03-01
`,
	"moat_review.b.md": `# Moat Review — watchlist of 2031-03-08 — by Hamilton the Moat Reviewer

## Summary
| Ticker | Name | Moat / trend | Result | Axis | Confidence |
|---|---|---|---|---|---|
| TSTA | Test A | Wide / stable | CONSISTENT | - | H |
| TSTB | Test B | Narrow / stable | DISAGREES | rating and trend | M |
| TSTC | Test C | none | UNTESTABLE | - | L |

## TSTA — Test A Corp
- Result: CONSISTENT — confidence M
### Trend test
Flat too.

## TSTB — Test B Corp
- Result: DISAGREES (rating and trend) — confidence L
### Trend test
Down in review two.

## TSTC — Test C Corp
- Result: UNTESTABLE — confidence L
`,
	"ceo_review.a.md": "# CEO & Management Review\n\n## TSTA — Test A Corp\n- CEO quality: STRONG\n- Pass the CEO filter for a 10-year hold? YES\n",
	"ceo_review.b.md": "# CEO & Management Review\n\n## TSTA — Test A Corp\n- CEO quality: ADEQUATE\n- Pass the CEO filter for a 10-year hold? **CONDITIONAL**\n",
	"scenarios.a.md": `# Scenarios

## Summary
| Ticker | Price (ccy) | Y10 price bull / base / bear | Price CAGR base | Net YoC Y10 bull / base / bear | Bear attractive? |
|---|---|---|---|---|---|
| TSTA | 10 XTS | 30 / 20 / 9 | 7.2% | 9.1% / 6.5% / 4.0% | YES |
`,
	"scenarios.b.md": `# Scenarios

## Summary
| Ticker | Price (ccy) | Y10 price bull / base / bear | Price CAGR base | Net YoC Y10 bull / base / bear | Bear attractive? |
|---|---|---|---|---|---|
| TSTA | 10 XTS | 31 / 21 / 8 | 7.9% | 9.5% / 8.0% / 3.0% | NO — a loss at the bear target |
`,
	"news_macro_2031-03-08.a.md": `# News & Macro

## Status
| Ticker | Overall (ALL CLEAR / WATCH / ALERT) | Thesis | Items (Noise / Temp / Serious) |
|---|---|---|---|
| TSTA | ALL CLEAR | INTACT | 3 / 0 / 0 |

## TSTA — Test A Corp
### Serious issues
- none
### Noise
- a headline

## TSTB — Test B Corp
### Noise
- a rumour
`,
	"news_macro_2031-03-08.b.md": `# News & Macro

## Status
| Ticker | Overall (ALL CLEAR / WATCH / ALERT) | Thesis | Items (Noise / Temp / Serious) |
|---|---|---|---|
| TSTA | WATCH | INTACT | 2 / 1 / 0 |

## TSTA — Test A Corp
### Temporary pain
- a guidance trim, survivable

## TSTB — Test B Corp
### Noise
- a rumour
`,
}

func cmpData(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	for n, c := range cmpFiles {
		p := filepath.Join(data, cmpRun, n)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

// pb run compare --run reads every .a/.b pair: labels per name, disagreements first, figures
// within --pp agree, a name one file lacks is a disagreement.
func TestRunCompare(t *testing.T) {
	data := cmpData(t)
	var out struct {
		Compared []map[string]string
		Names    int
		Dis      int `json:"names_disagreeing"`
		Rows     []struct {
			Ticker   string
			Disagree []string
			Fields   map[string]struct{ A, B, From string }
			Read     []string
		}
		Gaps []string
	}
	if err := json.Unmarshal([]byte(run(t, data, "run", "compare", "--run", "2031-03-08")), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Compared) != 4 || out.Names != 3 || out.Dis != 3 {
		t.Fatalf("compared %v, names %d, disagreeing %d", out.Compared, out.Names, out.Dis)
	}
	byT := map[string]int{}
	for i, r := range out.Rows {
		byT[r.Ticker] = i
	}
	a := out.Rows[byT["TSTA"]]
	if strings.Join(a.Disagree, ",") != "ceo,news_class,news_overall,base_net_yoc_y10_pct,bear_attractive" {
		t.Errorf("TSTA disagrees on %v", a.Disagree)
	}
	if f := a.Fields["news_class"]; f.A != "NOISE" || f.B != "TEMPORARY PAIN" {
		t.Errorf("news class %+v", f)
	}
	if f := a.Fields["base_price_cagr_pct"]; f.A != "7.2%" || f.B != "7.9%" {
		t.Errorf("CAGR within 1 point is not an agreement: %+v", f)
	}
	if f := a.Fields["moat"]; f.A != "CONSISTENT" || f.B != "CONSISTENT" || f.From != "the name's Result line" {
		t.Errorf("moat %+v", f)
	}
	if b := out.Rows[byT["TSTB"]]; b.Fields["moat"].A != "DISAGREES (trend)" || b.Fields["moat"].B != "DISAGREES (both)" ||
		len(b.Read) != 2 || b.Read[0] != "./pb run section "+cmpRun+"moat_review.a.md TSTB" {
		t.Errorf("TSTB %+v", b)
	}
	if c := out.Rows[byT["TSTC"]]; c.Fields["moat"].A != "DATA UNAVAILABLE" || len(c.Disagree) != 1 {
		t.Errorf("TSTC %+v", c)
	}
	if len(out.Gaps) == 0 || !strings.Contains(strings.Join(out.Gaps, "\n"), "TSTB news_overall: DATA UNAVAILABLE in both files") {
		t.Errorf("gaps %v", out.Gaps)
	}
	md := run(t, data, "run", "compare", cmpRun+"scenarios.a.md", cmpRun+"scenarios.b.md", "--pp", "2", "--md")
	if !strings.Contains(md, "| TSTA | bear_attractive | YES | NO |") || strings.Contains(md, "| TSTA | base_net_yoc_y10_pct") {
		t.Errorf("--pp 2:\n%s", md)
	}
}

// pb run merge writes <file>.md with both reviews per name, in a shape pb run section reads: a
// name's section holds Review 1 and Review 2, --summary prints both summaries.
func TestRunMerge(t *testing.T) {
	data := cmpData(t)
	out := run(t, data, "run", "merge", "moat_review.md", "--run", "2031-03-08")
	if !strings.Contains(out, `"names": 3`) || !strings.Contains(out, `"moat_review.a.md":["TSTC"]`) {
		t.Errorf("merge: %s", out)
	}
	b, _ := os.ReadFile(filepath.Join(data, cmpRun, "moat_review.md"))
	md := string(b)
	if !strings.HasPrefix(md, "# Moat Review — watchlist of 2031-03-08 — by Hamilton the Moat Reviewer (two independent reviews)\n\n"+mergeHeader) {
		t.Errorf("header:\n%s", md)
	}
	sec := run(t, data, "run", "section", cmpRun+"moat_review.md", "TSTB")
	if !strings.HasPrefix(sec, "## TSTB — Test B Corp (Review 1, Review 2)\n\n### Review 1 (moat_review.a.md)\n\n- Result: **DISAGREES (trend)**") ||
		!strings.Contains(sec, "#### Trend test\nDown in review one.") || !strings.Contains(sec, "### Review 2 (moat_review.b.md)") ||
		!strings.Contains(sec, "Down in review two.") || strings.Contains(sec, "TSTC") {
		t.Errorf("section:\n%s", sec)
	}
	if sec := run(t, data, "run", "section", cmpRun+"moat_review.md", "TSTC"); !strings.Contains(sec, "Review 1 has no section for TSTC: DATA UNAVAILABLE") {
		t.Errorf("TSTC:\n%s", sec)
	}
	sum := run(t, data, "run", "section", cmpRun+"moat_review.md", "--summary")
	if strings.Count(sum, "#### Summary (moat_review.") != 2 {
		t.Errorf("summary:\n%s", sum)
	}
	// Kept unless --force; compare now points at the merged file.
	if out := run(t, data, "run", "merge", cmpRun+"moat_review.md"); !strings.Contains(out, `"kept": true`) {
		t.Errorf("second merge: %s", out)
	}
	if out := run(t, data, "run", "compare", cmpRun+"moat_review.a.md", cmpRun+"moat_review.b.md"); !strings.Contains(out, "./pb run section "+cmpRun+"moat_review.md TSTB") {
		t.Errorf("compare after merge: %s", out)
	}
}

// Batch files of one version (<file>.a_partN.md) are joined: by pb run join into <file>.a.md, and
// on the fly by merge.
func TestRunMergeBatches(t *testing.T) {
	data := cmpData(t)
	dir := filepath.Join(data, cmpRun)
	_ = os.Remove(filepath.Join(dir, "ceo_review.a.md"))
	_ = os.WriteFile(filepath.Join(dir, "ceo_review.a_part1.md"), []byte("# CEO & Management Review\n\n## TSTA — Test A Corp\n- Pass the CEO filter for a 10-year hold? NO\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "ceo_review.a_part2.md"), []byte("# CEO & Management Review\n\n## TSTB — Test B Corp\n- Pass the CEO filter for a 10-year hold? YES\n"), 0o644)
	out := run(t, data, "run", "merge", "ceo_review.md", "--run", "2031-03-08")
	if !strings.Contains(out, `"names": 2`) {
		t.Errorf("merge from batches: %s", out)
	}
	if sec := run(t, data, "run", "section", cmpRun+"ceo_review.md", "TSTB"); !strings.Contains(sec, "hold? YES") || !strings.Contains(sec, "Review 2 has no section for TSTB") {
		t.Errorf("section:\n%s", sec)
	}
	if out := run(t, data, "run", "join", "--run", "2031-03-08"); !strings.Contains(out, "ceo_review.a.md") {
		t.Errorf("join: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "ceo_review.a.md")); err != nil {
		t.Errorf("join did not write ceo_review.a.md: %v", err)
	}
}
