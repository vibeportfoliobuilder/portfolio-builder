package pbcli

// epdaily_test.go - the investor's Eulerpool settings: the reserve and the daily limit from a flag,
// the environment or data/config.yaml's eulerpool block (in that order), pb packs printing them,
// the day's count in pb ep quota and --estimate, the cache lifetimes from config, --refresh and the
// earnings-date expiry, and the fetched dates. A fake Eulerpool with made-up bodies; no network.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// useEulerpoolConfig makes c the active eulerpool block for one test, on the test packs.
func useEulerpoolConfig(t *testing.T, c pack.EulerpoolConfig) {
	t.Helper()
	s := packtest.Set()
	s.Eulerpool = c
	pack.Use(s)
	t.Cleanup(packtest.Activate)
}

func intp(n int) *int { return &n }

// clearEPEnv leaves the settings to the test.
func clearEPEnv(t *testing.T) {
	t.Setenv(reserveEnv, "")
	t.Setenv(dailyLimitEnv, "")
}

func TestTheReserveComesFromFlagEnvConfigOrDefault(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg     *int
		env     string
		args    []string
		asks    bool
		message string
	}{
		"default 50":          {asks: false, message: "reserve of 50"},
		"config 30":           {cfg: intp(30), asks: true},
		"config 0 spends all": {cfg: intp(0), asks: true},
		"env beats config":    {cfg: intp(30), env: "45", message: "reserve of 45"},
		"flag beats env":      {cfg: intp(60), env: "45", args: []string{"--reserve", "10"}, asks: true},
	} {
		f := &fakeEP{okFor: 1000}
		cache := useFakeEP(t, f)
		clearEPEnv(t)
		t.Setenv(reserveEnv, tc.env)
		useEulerpoolConfig(t, pack.EulerpoolConfig{Reserve: tc.cfg})
		if err := eulerpool.SaveQuota(filepath.Join(cache, eulerpool.QuotaFile), eulerpool.Quota{Limit: 1000, Remaining: 40, Reset: farReset(), AsOf: nowUTC()}); err != nil {
			t.Fatal(err)
		}
		data := t.TempDir()
		m := decode(t, run(t, data, append([]string{"ep", "fetch", "AAA=ZZ0000000001"}, tc.args...)...))
		if asked := f.hits.Load() > 0; asked != tc.asks {
			t.Errorf("%s: asked %v, want %v (%v)", name, asked, tc.asks, m)
		}
		if tc.message != "" && !strings.Contains(m["results"].([]any)[0].(map[string]any)["error"].(string), tc.message) {
			t.Errorf("%s: %v", name, m)
		}
	}
}

func TestTheReserveAtZeroStopsAtTheLastRequest(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	cache := useFakeEP(t, f)
	clearEPEnv(t)
	useEulerpoolConfig(t, pack.EulerpoolConfig{Reserve: intp(0)})
	if err := eulerpool.SaveQuota(filepath.Join(cache, eulerpool.QuotaFile), eulerpool.Quota{Limit: 1000, Remaining: 0, Reset: farReset(), AsOf: nowUTC()}); err != nil {
		t.Fatal(err)
	}
	run(t, t.TempDir(), "ep", "fetch", "AAA=ZZ0000000001")
	if f.hits.Load() != 0 {
		t.Errorf("a known remaining of 0 still asked %d", f.hits.Load())
	}
}

func TestTheDailyLimitStopsTheRunAndIsShown(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	cache := useFakeEP(t, f)
	clearEPEnv(t)
	useEulerpoolConfig(t, pack.EulerpoolConfig{DailyLimit: intp(50)})
	t.Setenv(dailyLimitEnv, "6") // env beats config
	data := t.TempDir()
	want := seed(t, data, "stocks/AAA/financial_data.yaml", oldDossier)
	m := decode(t, run(t, data, "ep", "fetch", "AAA=ZZ0000000001"))
	sameFile(t, data, "stocks/AAA/financial_data.yaml", want)
	if f.hits.Load() != 6 || m["rate_limited"] != true {
		t.Errorf("%d requests, report %v", f.hits.Load(), m)
	}
	if e := m["results"].([]any)[0].(map[string]any)["error"].(string); !strings.Contains(e, "daily limit of 6") {
		t.Errorf("error %q", e)
	}
	today, _ := m["today"].(map[string]any)
	if today["requests"] != float64(6) || today["daily_limit"] != float64(6) || today["room"] != float64(0) {
		t.Errorf("today %v", m["today"])
	}
	st, ok := eulerpool.LoadState(filepath.Join(cache, eulerpool.QuotaFile))
	if !ok || st.Today == nil || st.Today.Count != 6 || st.Today.Date != time.Now().UTC().Format("2006-01-02") {
		t.Errorf("quota.json %+v", st)
	}
	// The next command asks nothing more today; the flag can lift the cap for one run.
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001")
	if f.hits.Load() != 6 {
		t.Errorf("the next run asked %d more", f.hits.Load()-6)
	}
	q := decode(t, run(t, data, "ep", "quota"))
	line, _ := q["today"].(map[string]any)["line"].(string)
	if !strings.Contains(line, "today 6 of 6 (counted here: another tool on the same key is not seen)") || q["quota"] == nil {
		t.Errorf("pb ep quota %v", q)
	}
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--daily-limit", "0")
	if f.hits.Load() <= 6 {
		t.Error("--daily-limit 0 did not lift the cap")
	}
}

func TestAnEstimateSaysHowManyDaysAStepTakes(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	useFakeEP(t, f)
	clearEPEnv(t)
	data := t.TempDir()
	m := decode(t, run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--estimate", "--daily-limit", "8"))
	if m["would_request"] != float64(20) || m["days_at_daily_limit"] != float64(3) || m["today_room"] != float64(8) || m["over_today"] != true {
		t.Errorf("estimate %v", m)
	}
	m = decode(t, run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--estimate"))
	if m["days_at_daily_limit"] != nil || m["today"] == nil {
		t.Errorf("estimate without a daily limit %v", m)
	}
}

func TestPacksPrintsTheEulerpoolSettings(t *testing.T) {
	clearEPEnv(t)
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	seed(t, data, "config.yaml", "country: exampleland\nbroker: examplebroker\nlanguage: en\neulerpool:\n  reserve: 0\n  daily_limit: 100\n  cache: {quote_hours: 168, fundament_days: 30, max_age_days: 45}\n")
	t.Setenv(dailyLimitEnv, "90")
	m := decode(t, run(t, data, "packs"))
	ep, _ := m["eulerpool"].(map[string]any)
	get := func(k string) map[string]any { v, _ := ep[k].(map[string]any); return v }
	if r := get("reserve"); r["value"] != float64(0) || r["from"] != "data/config.yaml eulerpool.reserve" {
		t.Errorf("reserve %v", ep)
	}
	if d := get("daily_limit"); d["value"] != float64(90) || d["from"] != "env "+dailyLimitEnv {
		t.Errorf("daily_limit %v", ep)
	}
	if q, f, a := get("quote_hours"), get("fundament_days"), get("max_age_days"); q["value"] != float64(168) || f["value"] != float64(30) || a["value"] != float64(45) {
		t.Errorf("cache %v", ep)
	}
	// Unset: the defaults, and no daily cap.
	seed(t, data, "config.yaml", "country: exampleland\nbroker: examplebroker\n")
	t.Setenv(dailyLimitEnv, "")
	m = decode(t, run(t, data, "packs"))
	ep, _ = m["eulerpool"].(map[string]any)
	if r := get("reserve"); r["value"] != float64(50) || r["from"] != "default" || ep["daily_limit"] != nil || get("quote_hours")["value"] != float64(12) || get("fundament_days")["value"] != float64(7) || get("max_age_days")["value"] != float64(30) {
		t.Errorf("defaults %v", ep)
	}
	seed(t, data, "config.yaml", "country: exampleland\nbroker: examplebroker\neulerpool:\n  cache: {quote_hours: 0}\n")
	if _, err := runAny(t, data, "packs"); err == nil || !strings.Contains(err.Error(), "eulerpool.cache.quote_hours") {
		t.Errorf("a zero lifetime was accepted: %v", err)
	}
}

// seedCache stores a made-up body in pb's Eulerpool cache, fetched at at.
func seedCache(t *testing.T, dir, key, body string, at time.Time) {
	t.Helper()
	if err := eulerpool.NewDiskCache(dir).Put(key, []byte(body), at); err != nil {
		t.Fatal(err)
	}
}

func TestSectionsAskAgainAndAnEarningsDateExpiresTheCache(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	cache := useFakeEP(t, f)
	clearEPEnv(t)
	data := t.TempDir()
	twoDays := time.Now().UTC().AddDate(0, 0, -2)
	seedCache(t, cache, "equity/sec-form4/ZZ0000000001", `[]`, twoDays)
	seed(t, data, "stocks/AAA/financial_data.yaml", dossierYAML("2026-11-01", "2026-09-30", "2025-12-31", ""))

	// --refresh=false: the two-day-old body is within its 7 days and answers.
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--sections", "insider", "--refresh=false")
	if f.hits.Load() != 0 {
		t.Fatalf("--refresh=false asked %d", f.hits.Load())
	}
	var d eulerpool.Dossier
	readYAMLFile(t, filepath.Join(data, "stocks/AAA/financial_data.yaml"), &d)
	if d.SectionsFetched["insider"] != twoDays.Format("2006-01-02") || d.SectionsAsOf["insider"] != time.Now().UTC().Format("2006-01-02") {
		t.Errorf("sections_as_of %v, sections_fetched %v", d.SectionsAsOf, d.SectionsFetched)
	}
	// By default --sections asks again for a body from before today.
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--sections", "insider")
	if f.hits.Load() != 1 {
		t.Errorf("--sections asked %d, want 1", f.hits.Load())
	}
	// ...but not for one from today.
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--sections", "insider")
	if f.hits.Load() != 1 {
		t.Errorf("a body from today was asked again (%d)", f.hits.Load())
	}

	// An EARNINGS date after the body expires it, even without the refresh.
	seedCache(t, cache, "equity/sec-form4/ZZ0000000001", `[]`, twoDays)
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	seed(t, data, "stocks/AAA/broker.yaml", earnings(yesterday))
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--sections", "insider", "--refresh=false")
	if f.hits.Load() != 2 {
		t.Errorf("a body from before the earnings date answered (%d requests)", f.hits.Load())
	}
}

func TestTheCacheLifetimesComeFromConfig(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	cache := useFakeEP(t, f)
	clearEPEnv(t)
	data := t.TempDir()
	tenDays := time.Now().UTC().AddDate(0, 0, -10)
	seedCache(t, cache, "equity/sec-form4/ZZ0000000001", `[]`, tenDays)
	seed(t, data, "stocks/AAA/financial_data.yaml", dossierYAML("2026-11-01", "2026-09-30", "2025-12-31", ""))
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--sections", "insider", "--refresh=false")
	if f.hits.Load() != 1 {
		t.Fatalf("a 10-day body answered under the 7-day default (%d)", f.hits.Load())
	}
	seedCache(t, cache, "equity/sec-form4/ZZ0000000001", `[]`, tenDays)
	useEulerpoolConfig(t, pack.EulerpoolConfig{Cache: pack.EulerpoolCache{FundamentDays: intp(30)}})
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--sections", "insider", "--refresh=false")
	if f.hits.Load() != 1 {
		t.Errorf("fundament_days 30 asked again for a 10-day body (%d)", f.hits.Load())
	}
	// --max-age beats the lifetimes for one run.
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--sections", "insider", "--refresh=false", "--max-age", "5")
	if f.hits.Load() != 2 {
		t.Errorf("--max-age 5 let a 10-day body answer (%d)", f.hits.Load())
	}
}

func TestReturnsAndDossiersSayWhenTheirDataWasFetched(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	useFakeEP(t, f)
	clearEPEnv(t)
	data := t.TempDir()
	today := time.Now().UTC().Format("2006-01-02")
	run(t, data, "ep", "returns", "AAA=ZZ0000000001")
	var r returns.Figures
	readYAMLFile(t, filepath.Join(data, "stocks/AAA/returns.yaml"), &r)
	if r.Fetched != today {
		t.Errorf("returns fetched %q, want %s", r.Fetched, today)
	}
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001")
	var d eulerpool.Dossier
	readYAMLFile(t, filepath.Join(data, "stocks/AAA/financial_data.yaml"), &d)
	if d.Fetched != today || d.AsOf != today {
		t.Errorf("dossier as_of %s fetched %s", d.AsOf, d.Fetched)
	}
	if _, err := os.Stat(filepath.Join(data, "stocks/AAA/financial_data.yaml")); err != nil {
		t.Fatal(err)
	}
}
