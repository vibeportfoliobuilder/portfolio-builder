package pbcli

// epgaps_test.go - pb ep fetch --gaps-only on made-up merged data: only the sections behind the
// missing fields are asked for, nothing when every field is covered, a name with no file in full,
// the estimate with the days at the daily limit, and --only restricted to documented routes.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

var gapsNow = time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)

// freshQuarters are four connector quarters ending a month before now.
func freshQuarters(now time.Time) string {
	var q strings.Builder
	q.WriteString("statements:\n  source: Test Connector\n  as_of: \"2026-12-01\"\n  interim:\n")
	end := now.AddDate(0, -1, 0)
	for i := 3; i >= 0; i-- {
		fmt.Fprintf(&q, "  - {period_end: \"%s\", fcf: 500, ocf: 600, dividends_paid: -300, total_debt: 6000}\n", end.AddDate(0, 0, -91*i).Format("2006-01-02"))
	}
	return q.String()
}

func TestGapsOnlyAsksOnlyForTheMissingSections(t *testing.T) {
	data := dossierData(t)
	e := &env{data: data, now: func() time.Time { return gapsNow }}
	ts := []target{{Ticker: "TSTD", ID: "XX0000000011"}}

	// Eulerpool alone: 12 fully paid years are short of the 16 the Stable streaks need, but its
	// ledger is current, so asking again adds nothing; its TTM (to 2026-09-30) is fresh.
	plans, skips, _ := e.planGaps(ts, true, nil, 0)
	if len(plans) != 0 || len(skips) != 1 || !strings.Contains(skips[0].Reason, "nothing missing") {
		t.Fatalf("%+v %+v", plans, skips)
	}
	// A year on, the ledger and the TTM are stale: dividends and quarterly, and nothing else.
	e.now = func() time.Time { return gapsNow.AddDate(1, 0, 0) }
	plans, _, gaps := e.planGaps(ts, true, nil, 0)
	if len(plans) != 1 || !slices.Equal(plans[0].sections, []string{eulerpool.SectionQuarterly, eulerpool.SectionDividends}) {
		t.Fatalf("%+v", plans)
	}
	g := gaps[0].Missing
	if len(g) != 2 || g[0].Field != "dividend_history" || g[0].Have != "12 years from financial_data.yaml dividend_history" || g[0].Need != "16 fully paid years" ||
		!slices.Contains(g[0].Routes, "equity/dividends-by-fy") || !strings.Contains(g[0].Rule, "stable_payer_years") {
		t.Errorf("%+v", g)
	}
	// A connector ledger of 22 years and fresh connector quarters cover both: nothing is asked.
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), "as_of: \"2026-12-01\"\nsource: Test Broker\n"+tstdLedger(2004, 1)+freshQuarters(gapsNow.AddDate(1, 0, 0)))
	if plans, skips, _ := e.planGaps(ts, true, nil, 0); len(plans) != 0 || len(skips) != 1 {
		t.Errorf("%+v %+v", plans, skips)
	}
	// Ten fiscal years of statements asked for: the vendor's ten cover it, eleven do not.
	e.now = func() time.Time { return gapsNow }
	if plans, _, _ := e.planGaps(ts, true, nil, 10); len(plans) != 0 {
		t.Errorf("%+v", plans)
	}
	plans, _, gaps = e.planGaps(ts, true, nil, 11)
	if len(plans) != 1 || !slices.Equal(plans[0].sections, []string{eulerpool.SectionAnnual}) || gaps[0].Missing[0].Have != "10 years from financial_data.yaml years" {
		t.Errorf("%+v %+v", plans, gaps)
	}
	// No file: a full fetch, said why.
	plans, _, gaps = e.planGaps([]target{{Ticker: "NEWCO", ID: "XX0000000012"}}, true, nil, 0)
	if len(plans) != 1 || plans[0].sections != nil || !gaps[0].Full {
		t.Errorf("%+v %+v", plans, gaps)
	}
}

func TestGapsOnlyEstimateAndOnlyRoutes(t *testing.T) {
	useFakeEP(t, &fakeEP{okFor: 1000})
	data := dossierData(t)
	// TSTD has no dividend ledger at Eulerpool: the dividends section is asked for.
	p := filepath.Join(data, "stocks", "TSTD", "financial_data.yaml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	ttm := time.Now().UTC().AddDate(0, -2, 0).Format("2006-01-02")
	s := strings.Replace(string(b), `period_end: "2026-09-30"`, `period_end: "`+ttm+`"`, 1)
	writeFile(t, p, s[:strings.Index(s, "dividend_history:")])
	t.Setenv("PB_EP_DAILY_LIMIT", "2")
	out := run(t, data, "ep", "fetch", "TSTD=XX0000000011", "--gaps-only", "--estimate")
	var est struct {
		Would int       `json:"would_request"`
		Days  int       `json:"days_at_daily_limit"`
		Gaps  []gapPlan `json:"gaps"`
	}
	if err := json.Unmarshal([]byte(out), &est); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if est.Would != 3 || est.Days != 2 || len(est.Gaps) != 1 || !slices.Equal(est.Gaps[0].Sections, []string{eulerpool.SectionDividends}) {
		t.Errorf("%s", out)
	}
	// The cap is pb ep's: the flag beats the environment, which beats data/config.yaml.
	days := func(args ...string) int {
		t.Helper()
		out := run(t, data, append([]string{"ep", "fetch", "TSTD=XX0000000011", "--gaps-only", "--estimate"}, args...)...)
		var est struct {
			Days int `json:"days_at_daily_limit"`
		}
		if err := json.Unmarshal([]byte(out), &est); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return est.Days
	}
	if d := days("--daily-limit", "1"); d != 3 {
		t.Errorf("--daily-limit 1: %d days", d)
	}
	t.Setenv("PB_EP_DAILY_LIMIT", "")
	useEulerpoolConfig(t, pack.EulerpoolConfig{DailyLimit: intp(3)})
	if d := days(); d != 1 {
		t.Errorf("config daily_limit 3: %d days", d)
	}
	// Covered by a connector ledger: nothing to ask, no request and no key needed.
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), "as_of: \"2026-12-01\"\nsource: Test Broker\n"+tstdLedger(2004, 1))
	t.Setenv(eulerpool.KeyEnv, "")
	if out := run(t, data, "ep", "fetch", "TSTD=XX0000000011", "--gaps-only"); !strings.Contains(out, `"requests": 0`) || !strings.Contains(out, "nothing missing") {
		t.Errorf("%s", out)
	}
	t.Setenv(eulerpool.KeyEnv, "made-up-test-key")
	out = run(t, data, "ep", "fetch", "TSTD=XX0000000011", "--only", "equity/dividends,/api/1/equity/incomestatement/", "--estimate")
	if !strings.Contains(out, `"sections":["annual","dividends"]`) {
		t.Errorf("%s", out)
	}
	var buf strings.Builder
	root := NewRoot(&buf)
	root.SetArgs([]string{"--data", data, "ep", "fetch", "TSTD", "--only", "equity/profile"})
	root.SetErr(&buf)
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), `unknown route "equity/profile"`) {
		t.Errorf("%v", err)
	}
}
