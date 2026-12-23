package pbcli

// derive_chair_test.go - pb derive's coverage grade and the strategy's veto flags, on a made-up
// name (TSTC, currency XTS).

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
	"go.yaml.in/yaml/v4"
)

var chairNow = time.Date(2030, 6, 15, 0, 0, 0, 0, time.UTC)

// chairDossier has five fiscal years and a quarterly dividend; fcf and payments are filled in.
func chairDossier(fcf [5]float64, payments string) string {
	var b strings.Builder
	b.WriteString(`as_of: "2030-06-10"
source: eulerpool
isin: XX0000000001
ticker: TSTC
currency: XTS
price_currency: XTS
identity: {name: Testco, country: US, sector: Industrials, industry: Machinery}
price: {current: 50}
ratios: {payout_ratio: 50, fcf_payout_ratio: 50, debt_to_fcf: 1, dividend_yield: 3}
years:
`)
	for i, v := range fcf {
		fy := 2025 + i
		b.WriteString("- {fiscal_year: " + itoa(fy) + ", period_end: \"" + itoa(fy) + "-12-31\", statements: {revenue: 1000, fcf: " + ftoa(v) + "}}\n")
	}
	if payments != "" {
		b.WriteString("dividend_history:\n  currency: XTS\n  payment_years: 10\n  no_cut_years: 10\n  increase_streak_years: 5\n  cagr_1y: 2\n  cagr_3y: 2\n  cagr_5y: 2\n  payments:\n" + payments)
	}
	return b.String()
}

func itoa(i int) string     { b, _ := json.Marshal(i); return string(b) }
func ftoa(f float64) string { b, _ := json.Marshal(f); return string(b) }

// quarterly pays 0.5 a quarter from mid-2028; last is the newest payment's amount.
func quarterly(last float64) string {
	dates := []string{"2028-08-01", "2028-11-01", "2029-02-01", "2029-05-01", "2029-08-01", "2029-11-01", "2030-02-01", "2030-05-01"}
	var b strings.Builder
	for i, d := range dates {
		v := 0.5
		if i == len(dates)-1 {
			v = last
		}
		b.WriteString("  - {ex_date: \"" + d + "\", dps: " + ftoa(v) + "}\n")
	}
	return b.String()
}

const chairHumanView = `as_of: "2030-05-01"
source: made-up research house
covered: true
moat: None
fair_value: 60
fair_value_currency: XTS
fair_value_as_of: "2030-04-01"
`

type chairFiles struct {
	dossier, human, edgar string
}

func deriveChair(t *testing.T, veto []string, f chairFiles) Derived {
	t.Helper()
	data := t.TempDir()
	dir := filepath.Join(data, "stocks", "TSTC")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"financial_data.yaml": f.dossier, "human_view.yaml": f.human, "edgar.yaml": f.edgar} {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := packtest.Set()
	s.Strategy.Veto = veto
	pack.Use(s)
	t.Cleanup(packtest.Activate)
	var out bytes.Buffer
	e := &env{data: data, out: &out, now: func() time.Time { return chairNow }}
	d, err := e.derive(target{Ticker: "TSTC", ID: "TSTC"}, fxTable{"XTS": 1})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func hitFlags(d Derived) []string {
	var out []string
	if d.VetoesHit != nil {
		for _, h := range *d.VetoesHit {
			out = append(out, h.Flag)
		}
	}
	return out
}

func TestCoverageGradeBoundaries(t *testing.T) {
	yes := true
	fresh := &HumanView{Covered: &yes, Moat: "Wide", FairValue: 10, FairValueAsOf: "2029-06-16"}
	stale := &HumanView{Covered: &yes, Moat: "Wide", FairValue: 10, FairValueAsOf: "2029-06-14"}
	gap := []string{"eulerpool: the annual cash-flow statement ends 2028-12-31 while the income statement reaches 2029-12-31"}
	for _, tc := range []struct {
		name  string
		hv    *HumanView
		years int
		gaps  []string
		want  string
	}{
		{"all three hold", fresh, 5, nil, "A"},
		{"a gap that touches neither", fresh, 5, []string{"pb derive: no FX rate for XTS in data/macro.yaml, so no USD market cap or cap band (run pb ep macro)"}, "A"},
		{"vendor-wide line", fresh, 5, []string{"eulerpool (vendor-wide, full text in data/x): dividends"}, "A"},
		{"fair value 12 months and a day old", stale, 5, nil, "B"},
		{"four years", fresh, 4, nil, "B"},
		{"a statements gap", fresh, 9, gap, "B"},
		{"a dividend repair", fresh, 9, []string{"pb repair: the dividend ledger repeats a payment"}, "B"},
		{"two fail", stale, 4, nil, "C"},
		{"not covered", &HumanView{Covered: new(bool), Moat: "Wide"}, 5, nil, "B"},
		{"no human view", nil, 10, nil, "C"},
	} {
		c := coverageOf(tc.hv, tc.years, tc.gaps, chairNow)
		if c.Grade != tc.want {
			t.Errorf("%s: grade %s, want %s (%v)", tc.name, c.Grade, tc.want, c.Reasons)
		}
		if (c.Grade == "A") != (len(c.Reasons) == 0) {
			t.Errorf("%s: reasons %v for grade %s", tc.name, c.Reasons, c.Grade)
		}
		for _, r := range c.Reasons {
			if !strings.Contains(r, ".yaml") {
				t.Errorf("%s: reason %q names no file", tc.name, r)
			}
		}
	}
}

func TestDeriveWritesCoverageAndNoVetoesWhenTheKeyIsUnset(t *testing.T) {
	d := deriveChair(t, nil, chairFiles{dossier: chairDossier([5]float64{-1, -1, -1, -1, -1}, quarterly(0.1)), human: chairHumanView})
	if d.Coverage == nil || d.Coverage.Grade != "A" {
		t.Errorf("coverage %+v", d.Coverage)
	}
	if d.VetoesHit != nil || d.VetoesUnchecked != nil {
		t.Errorf("veto unset, yet vetoes_hit %v unchecked %v", d.VetoesHit, d.VetoesUnchecked)
	}
	if b, _ := json.Marshal(d); strings.Contains(string(b), "vetoes_hit") {
		t.Errorf("vetoes_hit written with veto unset")
	}
	if !slices.Contains(pack.Active().Strategy.Unset(), "veto") {
		t.Errorf("veto not listed under strategy_unset: %v", pack.Active().Strategy.Unset())
	}
}

func TestVetoSetAndNothingTripsWritesAnEmptyList(t *testing.T) {
	hv := strings.Replace(chairHumanView, "moat: None", "moat: Wide", 1)
	d := deriveChair(t, []string{"dividend_cut_12m", "moat_none", "negative_fcf_3y"}, chairFiles{dossier: chairDossier([5]float64{5, 5, -1, 5, -1}, quarterly(0.5)), human: hv})
	if d.VetoesHit == nil || len(*d.VetoesHit) != 0 || len(d.VetoesUnchecked) != 0 {
		t.Fatalf("hits %v unchecked %v", d.VetoesHit, d.VetoesUnchecked)
	}
	b, err := json.Marshal(d)
	if err != nil || !strings.Contains(string(b), `"vetoes_hit":[]`) {
		t.Errorf("want vetoes_hit: [] written: %s", b)
	}
	if y, err := docfmt.MarshalYAML(d); err != nil || !strings.Contains(string(y), "vetoes_hit: []") {
		t.Errorf("derived.yaml: %s %v", y, err)
	}
}

func TestEachVetoFlagFromFixtures(t *testing.T) {
	edgarYAML := `as_of: "2030-06-10"
source: sec edgar
cik: 1
name: Testco
late: {period_end: "2030-03-31", due: "2030-05-10", form: 10-Q, nt_filed: false}
filings:
- {form: 8-K, filed: "2030-01-10", items: "4.02,9.01", flags: ["4.02"], url: "https://example.invalid/a"}
- {form: 8-K, filed: "2029-01-10", items: "4.01", flags: ["4.01"], url: "https://example.invalid/b"}
- {form: NT 10-K, filed: "2030-03-02", flags: [late_filing], url: "https://example.invalid/c"}
`
	all := slices.Clone(pack.VetoFlags)
	d := deriveChair(t, all, chairFiles{
		dossier: chairDossier([5]float64{5, 5, -1, -2, -3}, quarterly(0.4)),
		human:   chairHumanView,
		edgar:   edgarYAML,
	})
	got := hitFlags(d)
	for _, f := range []string{"edgar_red_flag_12m", "late_filing", "dividend_cut_12m", "moat_none", "negative_fcf_3y"} {
		if !slices.Contains(got, f) {
			t.Errorf("%s not hit: %+v", f, d.VetoesHit)
		}
	}
	// The red flag of 2029-01-10 is older than 12 months; late_filing comes from the late block and the NT form.
	n := map[string]int{}
	for _, h := range *d.VetoesHit {
		n[h.Flag]++
		if !strings.Contains(h.Detail, ".yaml") {
			t.Errorf("%s: detail %q names no file", h.Flag, h.Detail)
		}
	}
	if n["edgar_red_flag_12m"] != 1 || n["late_filing"] != 2 {
		t.Errorf("counts %v", n)
	}
	// safe_dividend_fail follows rules.safe_dividend: hit on a fail, unchecked when it is not settled.
	switch d.Rules.Safe {
	case "fail":
		if !slices.Contains(got, "safe_dividend_fail") {
			t.Errorf("safe %s but no hit", d.Rules.Safe)
		}
	case "pass":
		if slices.Contains(got, "safe_dividend_fail") {
			t.Errorf("safe pass but hit")
		}
	default:
		if !slices.ContainsFunc(d.VetoesUnchecked, func(u VetoUnchecked) bool { return u.Flag == "safe_dividend_fail" }) {
			t.Errorf("safe %s, not listed unchecked: %+v", d.Rules.Safe, d.VetoesUnchecked)
		}
	}
	if v := vetoText(d); !strings.Contains(v, "moat_none") {
		t.Errorf("md cell %q", v)
	}
}

func TestSafeDividendFailVeto(t *testing.T) {
	out := &Derived{}
	out.Rules.Safe = "fail"
	hits, un := vetoes([]string{"safe_dividend_fail"}, vetoInput{out: out, now: chairNow})
	if len(hits) != 1 || hits[0].Flag != "safe_dividend_fail" || !strings.Contains(hits[0].Detail, "rules.safe_dividend") || len(un) != 0 {
		t.Errorf("%+v %+v", hits, un)
	}
	out.Rules.Safe = "needs_look"
	if hits, un := vetoes([]string{"safe_dividend_fail"}, vetoInput{out: out, now: chairNow}); len(hits) != 0 || len(un) != 1 {
		t.Errorf("needs_look: %+v %+v", hits, un)
	}
}

func TestMissingDataIsUncheckedNotAPass(t *testing.T) {
	d := deriveChair(t, []string{"edgar_red_flag_12m", "late_filing", "moat_none", "dividend_cut_12m"}, chairFiles{dossier: chairDossier([5]float64{1, 1, 1, 1, 1}, "")})
	if len(hitFlags(d)) != 0 || len(d.VetoesUnchecked) != 4 {
		t.Errorf("hits %v unchecked %+v", hitFlags(d), d.VetoesUnchecked)
	}
	if d.Coverage == nil || d.Coverage.Grade != "C" {
		t.Errorf("no human view: coverage %+v", d.Coverage)
	}
}

func TestDividendCutArtifactMark(t *testing.T) {
	// A special a year earlier: the drop back to the regular payment may be no cut at all.
	pays := "  - {ex_date: \"2028-08-01\", dps: 0.5}\n  - {ex_date: \"2028-11-01\", dps: 0.5}\n  - {ex_date: \"2029-02-01\", dps: 0.5}\n  - {ex_date: \"2029-05-01\", dps: 0.5}\n" +
		"  - {ex_date: \"2029-08-01\", dps: 2.5}\n  - {ex_date: \"2029-11-01\", dps: 0.5}\n  - {ex_date: \"2030-02-01\", dps: 0.5}\n  - {ex_date: \"2030-05-01\", dps: 0.5}\n"
	// On 2030-09-01 the 2030-08-01 payment (0.5) meets the year-ago special (2.5).
	pays2 := pays + "  - {ex_date: \"2030-08-01\", dps: 0.5}\n"
	in := vetoInput{now: time.Date(2030, 9, 1, 0, 0, 0, 0, time.UTC), out: &Derived{}}
	if err := yamlInto(chairDossier([5]float64{1, 1, 1, 1, 1}, pays2), &in.dossier); err != nil {
		t.Fatal(err)
	}
	hits, _ := vetoes([]string{"dividend_cut_12m"}, in)
	if len(hits) != 1 || hits[0].PossibleArtifact != "" {
		t.Fatalf("no special marked: %+v", hits)
	}
	in.out.SpecialDividends = specialAt("2029-08-01")
	hits, _ = vetoes([]string{"dividend_cut_12m"}, in)
	if len(hits) != 1 || !strings.Contains(hits[0].PossibleArtifact, "special") {
		t.Errorf("special marked: %+v", hits)
	}
	// A ledger in another currency than the statements: an FX move can look like a cut.
	in.out.SpecialDividends = nil
	in.dossier.Dividends.Currency = "XXX"
	hits, _ = vetoes([]string{"dividend_cut_12m"}, in)
	if len(hits) != 1 || !strings.Contains(hits[0].PossibleArtifact, "FX") {
		t.Errorf("fx: %+v", hits)
	}
}

func TestStoppedDividendIsACut(t *testing.T) {
	pays := "  - {ex_date: \"2028-11-01\", dps: 0.5}\n  - {ex_date: \"2029-05-01\", dps: 0.5}\n"
	in := vetoInput{now: chairNow, out: &Derived{}}
	if err := yamlInto(chairDossier([5]float64{1, 1, 1, 1, 1}, pays), &in.dossier); err != nil {
		t.Fatal(err)
	}
	hits, un := vetoes([]string{"dividend_cut_12m"}, in)
	if len(hits) != 1 || !strings.Contains(hits[0].Detail, "no payment") || len(un) != 0 {
		t.Errorf("%+v %+v", hits, un)
	}
}

func TestNegativeFCFNeedsAllThreeYears(t *testing.T) {
	in := vetoInput{now: chairNow, out: &Derived{}}
	if err := yamlInto(chairDossier([5]float64{-1, -1, 2, -1, -1}, ""), &in.dossier); err != nil {
		t.Fatal(err)
	}
	if hits, un := vetoes([]string{"negative_fcf_3y"}, in); len(hits) != 0 || len(un) != 0 {
		t.Errorf("two negative years: %+v %+v", hits, un)
	}
	in.dossier.Identity.Industry = "Regional Banks"
	if hits, un := vetoes([]string{"negative_fcf_3y"}, in); len(hits) != 0 || len(un) != 1 {
		t.Errorf("bank: %+v %+v", hits, un)
	}
}

func TestAnUnknownVetoFlagIsAnError(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "profile"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pack.StrategyFile), []byte("veto: [moat_none, gut_feeling]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := pack.LoadStrategy(dir); err == nil || !strings.Contains(err.Error(), "gut_feeling") {
		t.Errorf("err %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, pack.StrategyFile), []byte("veto: [moat_none, late_filing]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := pack.LoadStrategy(dir)
	if err != nil || !slices.Equal(s.Veto, []string{"moat_none", "late_filing"}) || slices.Contains(s.Unset(), "veto") {
		t.Errorf("%+v %v", s.Veto, err)
	}
}

func TestPacksPrintsTheVetoKey(t *testing.T) {
	s := packtest.Set()
	s.Strategy.Veto = []string{"moat_none"}
	pack.Use(s)
	t.Cleanup(packtest.Activate)
	out := run(t, t.TempDir(), "packs", "--brief")
	if !strings.Contains(out, `"veto"`) || !strings.Contains(out, "moat_none") {
		t.Errorf("pb packs --brief: %s", out)
	}
}

func yamlInto(s string, v any) error { return yaml.Unmarshal([]byte(s), v) }

func specialAt(exDates ...string) *returns.Special {
	return &returns.Special{Count: len(exDates), ExDates: exDates}
}
