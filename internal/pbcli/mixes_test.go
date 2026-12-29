package pbcli

// mixes_test.go - a run's candidate mixes (mixes.yaml): on the report, and as a final mix's source.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
)

const candidateMix = `currency: XTS
start_amount: 100000
monthly: 20000
years: 10
start_year: 2031
price_growth_pct: 5
lines:
  - {ticker: RLTY, kind: stock, bucket: dividend_growth, weight_pct: 100, yield_pct: 5.5}
`

func candidateRun(t *testing.T, mixes string) (data, dir string) {
	t.Helper()
	data = t.TempDir()
	dir = filepath.Join(data, "runs", "2031-03-09")
	_ = os.MkdirAll(filepath.Join(dir, "second"), 0o755)
	for p, s := range map[string]string{
		filepath.Join(data, "watchlist.yaml"):                   "as_of: x\nsource: t\nitems:\n  - {ticker: RLTY, kind: stock}\n",
		filepath.Join(dir, "mixes.yaml"):                        mixes,
		filepath.Join(dir, "allocation_income.yaml"):            strings.Replace(candidateMix, "5.5", "4", 1),
		filepath.Join(dir, "second", "allocation_variant.yaml"): candidateMix,
		filepath.Join(dir, "stress.md"):                         "intro\n\n## Income v2\nthe variant\n\n## Income tilt\nthe tilt\n",
	} {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return data, dir
}

func TestACandidateMixIsOnTheReportAndBecomesTheFinalOne(t *testing.T) {
	data, dir := candidateRun(t, "mixes:\n- {key: income_v2, label: Income v2, file: second/allocation_variant.yaml}\n")
	run(t, data, "report", "build", "--run", "2031-03-09")
	b, err := os.ReadFile(filepath.Join(data, "report", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"key":"income_v2","label":"Income v2","file":"second/allocation_variant.yaml"`, `"stress":"the variant"`, `"stress":"the tilt"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the report lacks %s", want)
		}
	}
	p := filepath.Join(t.TempDir(), "final.json")
	_ = os.WriteFile(p, []byte(`{"run":"2031-03-09","mix":"income_v2","edited":true,"start_amount":100000,"monthly":20000,"years":10,"inflation_pct":3.2,
"lines":[{"ticker":"RLTY","kind":"stock","bucket":"","weight_pct":100}]}`), 0o600)
	if out := run(t, data, "final", "from-file", p); !strings.Contains(out, "second/allocation_variant.yaml") {
		t.Errorf("source mix not found: %s", out)
	}
	var a rules.Allocation
	readYAMLFile(t, filepath.Join(dir, "allocation_final.yaml"), &a)
	if a.StartYear != 2031 || a.PriceGrowthPct != 5 || len(a.Lines) != 1 || a.Lines[0].YieldPct == nil || *a.Lines[0].YieldPct != 5.5 || a.Lines[0].Bucket != "dividend_growth" {
		t.Errorf("the final mix did not take the candidate's fields: %+v", a)
	}
}

func TestMixesYAMLIsChecked(t *testing.T) {
	for _, bad := range []string{"{key: income}", "{key: saved}", "{key: Income V2}", "{key: a, file: ../../x.yaml}", "{key: a}, {key: a}"} {
		data, _ := candidateRun(t, "mixes: ["+bad+"]\n")
		e := &env{data: data}
		if m, err := e.candidateMixes("2031-03-09"); err == nil {
			t.Errorf("%s accepted: %+v", bad, m)
		}
	}
}
