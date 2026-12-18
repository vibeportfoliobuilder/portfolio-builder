package pbcli

// epfresh_test.go - refreshing only what changed: --reported picks the names with new results (by the
// broker's EARNINGS dates, else the fallback rule), --stale-days skips young data, --sections renews
// some blocks of a file, and --reuse-days carries the screen forward. Made-up files.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

func dossierYAML(asOf, lastQuarter, lastYear, quarterlyAsOf string) string {
	s := "as_of: \"" + asOf + "\"\nsource: eulerpool\nisin: ZZ0000000001\nticker: T\nidentity:\n  name: Test Co\n  country: US\n"
	if quarterlyAsOf != "" {
		s += "sections_as_of:\n  quarterly: \"" + quarterlyAsOf + "\"\n"
	}
	return s + "years:\n  - period: \"" + lastYear[:4] + "\"\n    period_end: \"" + lastYear + "\"\n    statements: {}\n" +
		"quarters:\n  - period: Q\n    period_end: \"" + lastQuarter + "\"\n    statements: {}\n"
}

func earnings(day string) string {
	return "as_of: \"2026-12-01\"\nsource: test\ninstrument:\n  id: i-test\n  symbol: T\nupcoming_events:\n  - instrument_id: i-test\n    type: EARNINGS\n    time: \"" + day + "T13:00:00Z\"\n"
}

func TestReportedPicksTheNamesWithNewResults(t *testing.T) {
	data := t.TempDir()
	e := &env{data: data, now: func() time.Time { return time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) }}
	seed(t, data, "stocks/AAA/financial_data.yaml", dossierYAML("2026-11-01", "2026-09-30", "2025-12-31", ""))
	seed(t, data, "stocks/AAA/broker.yaml", earnings("2026-11-20"))
	seed(t, data, "stocks/BBB/financial_data.yaml", dossierYAML("2026-11-01", "2026-09-30", "2025-12-31", ""))
	seed(t, data, "stocks/BBB/broker.yaml", earnings("2027-01-25"))
	seed(t, data, "stocks/CCC/financial_data.yaml", dossierYAML("2026-10-01", "2026-06-30", "2025-09-30", ""))
	seed(t, data, "stocks/DDD/financial_data.yaml", dossierYAML("2026-10-01", "2026-09-30", "2025-12-31", ""))
	seed(t, data, "stocks/GGG/financial_data.yaml", dossierYAML("2026-11-01", "2026-09-30", "2025-12-31", "2026-11-25"))
	seed(t, data, "stocks/GGG/broker.yaml", earnings("2026-11-20"))
	var ts []target
	for _, n := range []string{"AAA", "BBB", "CCC", "DDD", "EEE", "GGG"} {
		ts = append(ts, target{Ticker: n, ID: "ZZ0000000001"})
	}
	plans, skips := e.planFetch(ts, nil, true, 0)
	got := map[string]string{}
	for _, p := range plans {
		got[p.t.Ticker] = strings.Join(p.sections, ",")
	}
	want := map[string]string{
		"AAA": "quarterly,price,ratios,analyst,dividends",        // an earnings date after the file
		"CCC": "quarterly,price,ratios,analyst,dividends,annual", // fallback rule, and a fiscal year ended
	}
	if len(got) != len(want) || got["AAA"] != want["AAA"] || got["CCC"] != want["CCC"] {
		t.Errorf("plans %v, want %v", got, want)
	}
	why := map[string]string{}
	for _, s := range skips {
		why[s.Ticker] = s.Reason
	}
	for _, n := range []string{"BBB", "DDD", "EEE", "GGG"} {
		if why[n] == "" {
			t.Errorf("%s was not skipped (%v)", n, why)
		}
	}
	if !strings.Contains(why["EEE"], "in full first") || !strings.Contains(why["GGG"], "2026-11-25") {
		t.Errorf("reasons %v", why)
	}
}

func TestStaleDaysSkipsYoungData(t *testing.T) {
	data := t.TempDir()
	e := &env{data: data, now: func() time.Time { return time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) }}
	seed(t, data, "stocks/AAA/financial_data.yaml", dossierYAML("2026-12-10", "2026-09-30", "2025-12-31", ""))
	seed(t, data, "stocks/BBB/financial_data.yaml", dossierYAML("2026-10-10", "2026-09-30", "2025-12-31", ""))
	// Its quarterly block is young, its full fetch old.
	seed(t, data, "stocks/CCC/financial_data.yaml", dossierYAML("2026-10-10", "2026-09-30", "2025-12-31", "2026-12-15"))
	ts := []target{{Ticker: "AAA"}, {Ticker: "BBB"}, {Ticker: "CCC"}, {Ticker: "NEW"}}
	plans, skips := e.planFetch(ts, nil, false, 30)
	if len(plans) != 3 || len(skips) != 1 || skips[0].Ticker != "AAA" {
		t.Errorf("full: plans %+v skips %+v", plans, skips)
	}
	plans, skips = e.planFetch(ts, []string{eulerpool.SectionQuarterly}, false, 30)
	if len(plans) != 2 || len(skips) != 2 {
		t.Errorf("quarterly: plans %+v skips %+v", plans, skips)
	}
	if asOf, young := e.young(30, "stocks", "AAA", "financial_data.yaml"); !young || asOf != "2026-12-10" {
		t.Errorf("young %s %v", asOf, young)
	}
}

func TestSectionsRenewOnlyTheirBlocksOnDisk(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	useFakeEP(t, f)
	data := t.TempDir()
	seed(t, data, "stocks/AAA/financial_data.yaml", dossierYAML("2026-11-01", "2026-09-30", "2025-12-31", ""))
	m := decode(t, run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--sections", "insider"))
	if f.hits.Load() != 1 {
		t.Errorf("%d requests, want 1 (Form 4)", f.hits.Load())
	}
	r := m["results"].([]any)[0].(map[string]any)
	if r["sections"] == nil || r["file"] == nil {
		t.Errorf("result %v", r)
	}
	var d eulerpool.Dossier
	readYAMLFile(t, filepath.Join(data, "stocks/AAA/financial_data.yaml"), &d)
	if d.AsOf != "2026-11-01" || d.SectionsAsOf["insider"] == "" || len(d.Quarters) != 1 || d.Identity.Name != "Test Co" {
		t.Errorf("dossier %+v", d)
	}
	if _, err := runAny(t, data, "ep", "fetch", "AAA", "--sections", "nope"); err == nil {
		t.Error("an unknown section was accepted")
	}
}

func TestTheScreenIsCarriedForward(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	useFakeEP(t, f)
	data := t.TempDir()
	now := time.Now().UTC()
	prior, cur := now.AddDate(0, 0, -5).Format("2006-01-02"), now.Format("2006-01-02")
	y := 4.0
	block := &returns.Figures{AsOf: "2026-12-01", YieldPct: &y}
	ter := 0.12
	old := ScreenDoc{
		Stocks: []ScreenCandidate{{Ticker: "CCC", ISIN: "ZZ0000000004", Industry: "Widgets", Returns: block}},
		Funds:  []FundCandidate{{Ticker: "FFF", ISIN: "ZZ0000000003", Returns: block, Facts: &FundFacts{TERPct: &ter, Sources: []string{epFundSource}}}},
	}
	b, _ := docfmt.MarshalYAML(old)
	seed(t, data, "runs/"+prior+"/screen.yaml", string(b))
	b, _ = docfmt.MarshalYAML(ScreenDoc{
		Stocks: []ScreenCandidate{{Ticker: "CCC", ISIN: "ZZ0000000004"}},
		Funds:  []FundCandidate{{Ticker: "FFF", ISIN: "ZZ0000000003"}},
	})
	seed(t, data, "runs/"+cur+"/screen.yaml", string(b))

	m := decode(t, run(t, data, "ep", "returns", "--screen", "--run", cur, "--reuse-days", "30"))
	if f.hits.Load() != 2 { // the benchmark's profile and quotes only
		t.Errorf("%d requests, want 2", f.hits.Load())
	}
	if s := m["screen"].(map[string]any); s["reused"] != float64(2) {
		t.Errorf("screen report %v", s)
	}
	m = decode(t, run(t, data, "screen", "enrich", "--run", cur, "--reuse-days", "30"))
	if f.hits.Load() != 2 || m["reused"] != float64(2) {
		t.Errorf("enrich: %d requests, report %v", f.hits.Load(), m)
	}
	var after ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs", cur, "screen.yaml"), &after)
	s, fd := after.Stocks[0], after.Funds[0]
	if s.Returns == nil || *s.Returns.YieldPct != 4 || !strings.Contains(strings.Join(s.Returns.Notes, " "), prior) || s.Industry != "Widgets" {
		t.Errorf("stock %+v", s)
	}
	if fd.Returns == nil || fd.Facts == nil || fd.Facts.TERPct == nil || *fd.Facts.TERPct != 0.12 || !strings.Contains(strings.Join(fd.Facts.Sources, " "), prior) {
		t.Errorf("fund %+v %+v", fd, fd.Facts)
	}
	// Without --reuse-days the candidates are asked again.
	run(t, data, "ep", "returns", "--screen", "--run", cur)
	if f.hits.Load() <= 4 {
		t.Errorf("without --reuse-days only %d requests", f.hits.Load())
	}
}
