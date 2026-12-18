package pbcli

// epquota_test.go - a 429 or a reached budget never overwrites a data file: the previous file stays
// byte-identical and the report names it under "kept"; a per-second 429 that then answers is
// written; --estimate asks and writes nothing; the quota is reported and kept for pb ep quota.
// A fake Eulerpool with made-up bodies; no key, no network.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

const fakeQuotaBody = `{"error":"Monthly request limit exceeded","code":"monthly_quota_exceeded","limit":1000,"usage":1001,"plan":"free"}`

// fakeEP is a fake Eulerpool: the first okFor requests answer 200 with quota headers (a profile, a
// price series, [] or {}), the rest answer refuse. hits counts every request.
type fakeEP struct {
	okFor  int32
	refuse func(w http.ResponseWriter)
	hits   atomic.Int32
}

func (f *fakeEP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.hits.Add(1) > f.okFor && f.refuse != nil {
		f.refuse(w)
		return
	}
	w.Header().Set("X-RateLimit-Limit", "1000")
	w.Header().Set("X-RateLimit-Remaining", "700")
	w.Header().Set("X-RateLimit-Reset", "1798761600")
	w.Header().Set("X-RateLimit-Window", "month")
	p := strings.TrimPrefix(r.URL.Path, "/api/1/")
	switch {
	case strings.HasPrefix(p, "equity/profile/"):
		_, _ = w.Write([]byte(`{"isin":"ZZ0000000001","name":"Test Co","country":"US","currency":"XTS"}`))
	case strings.HasPrefix(p, "charting/ohlcv/"):
		_, _ = w.Write([]byte(`{"t":[1790000000,1792600000],"c":[10.5,11.25]}`))
	case strings.HasPrefix(p, "etf/quotes/"):
		_, _ = w.Write([]byte(`[[1790000000000,50.5],[1792600000000,51.25]]`))
	case strings.HasPrefix(p, "equity/overview/"), strings.HasPrefix(p, "equity/metrics/"), strings.HasPrefix(p, "etf/profile/"):
		_, _ = w.Write([]byte(`{}`))
	default:
		_, _ = w.Write([]byte(`[]`))
	}
}

func quotaRefused(w http.ResponseWriter) {
	w.Header().Set("X-RateLimit-Remaining", "0")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(fakeQuotaBody))
}

// useFakeEP points pb's Eulerpool client at f, with a made-up key, an empty cache in a temporary
// home and no pacing. It returns the cache folder.
func useFakeEP(t *testing.T, f *fakeEP) string {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	old := eulerpool.DefaultBase
	eulerpool.DefaultBase = srv.URL + "/api/1/"
	t.Cleanup(func() { eulerpool.DefaultBase = old })
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData"))
	t.Setenv(eulerpool.KeyEnv, "made-up-test-key")
	t.Setenv(eulerpool.PaceEnv, "0")
	t.Setenv(maxRequestsEnv, "")
	d, err := eulerpool.DefaultCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// runAny runs pb in-process and returns its output and error.
func runAny(t *testing.T, data string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := NewRoot(&out)
	root.SetArgs(append([]string{"--data", data}, args...))
	root.SetErr(&out)
	err := root.Execute()
	return out.String(), err
}

// seed writes a file under data and returns its bytes.
func seed(t *testing.T, data, rel, body string) []byte {
	t.Helper()
	p := filepath.Join(data, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return []byte(body)
}

func sameFile(t *testing.T, data, rel string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(data, rel))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s changed:\n%s", rel, got)
	}
}

func decode(t *testing.T, out string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return m
}

const oldDossier = "as_of: \"2026-11-01\"\nsource: eulerpool\nisin: ZZ0000000001\nticker: AAA\nidentity:\n  name: Test Co\n  country: US\n"

func TestARateLimitedFetchKeepsTheFile(t *testing.T) {
	f := &fakeEP{okFor: 3, refuse: quotaRefused}
	useFakeEP(t, f)
	data := t.TempDir()
	want := seed(t, data, "stocks/AAA/financial_data.yaml", oldDossier)
	m := decode(t, run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "BBB=ZZ0000000002"))
	sameFile(t, data, "stocks/AAA/financial_data.yaml", want)
	if _, err := os.Stat(filepath.Join(data, "stocks/BBB/financial_data.yaml")); err == nil {
		t.Error("a stub was written for BBB")
	}
	if m["rate_limited"] != true {
		t.Errorf("no rate_limited: %v", m)
	}
	res := m["results"].([]any)
	var aaa map[string]any
	for _, r := range res {
		if r.(map[string]any)["ticker"] == "AAA" {
			aaa = r.(map[string]any)
		}
	}
	if aaa["kept"] == nil || !strings.Contains(aaa["error"].(string), "kept the file from 2026-11-01") {
		t.Errorf("AAA's line: %v", aaa)
	}
	if got := f.hits.Load(); got != 4 {
		t.Errorf("the vendor saw %d requests, want 4 (nothing after the quota refusal)", got)
	}
	q, ok := m["quota"].(map[string]any)
	if !ok || q["remaining"] != float64(0) || q["limit"] != float64(1000) || q["reset"] != "2027-01-01T00:00:00Z" {
		t.Errorf("quota %v", m["quota"])
	}
}

func TestAPerSecond429ThenAnAnswerIsWritten(t *testing.T) {
	var n atomic.Int32
	inner := &fakeEP{okFor: 1000}
	srv := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("X-RateLimit-Remaining", "500")
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		inner.ServeHTTP(w, r)
	})
	useFakeEP(t, &fakeEP{okFor: 1000})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	eulerpool.DefaultBase = ts.URL + "/api/1/"
	data := t.TempDir()
	old := seed(t, data, "stocks/AAA/financial_data.yaml", oldDossier)
	m := decode(t, run(t, data, "ep", "fetch", "AAA=ZZ0000000001"))
	if m["rate_limited"] != nil {
		t.Errorf("rate_limited on a retried 429: %v", m)
	}
	got, _ := os.ReadFile(filepath.Join(data, "stocks/AAA/financial_data.yaml"))
	if bytes.Equal(got, old) || !strings.Contains(string(got), "Test Co") {
		t.Errorf("the dossier was not refreshed:\n%s", got)
	}
}

func TestARateLimitedETFMacroAndNewsKeepTheirFiles(t *testing.T) {
	useFakeEP(t, &fakeEP{okFor: 2, refuse: quotaRefused})
	data := t.TempDir()
	etf := seed(t, data, "etfs/FFF/financial_data.yaml", "as_of: \"2026-10-02\"\nsource: eulerpool\nisin: ZZ0000000003\n")
	m := decode(t, run(t, data, "ep", "etf", "FFF=ZZ0000000003"))
	sameFile(t, data, "etfs/FFF/financial_data.yaml", etf)
	if m["rate_limited"] != true || !strings.Contains(m["results"].([]any)[0].(map[string]any)["error"].(string), "kept the file from 2026-10-02") {
		t.Errorf("etf report %v", m)
	}

	useFakeEP(t, &fakeEP{okFor: 2, refuse: quotaRefused})
	macro := seed(t, data, "macro.yaml", "as_of: \"2026-10-03\"\nsource: eulerpool\ncountries: [US]\n")
	out, err := runAny(t, data, "ep", "macro", "--countries", "US")
	if err == nil || !strings.Contains(err.Error(), "kept the file from 2026-10-03") {
		t.Errorf("macro: %v\n%s", err, out)
	}
	sameFile(t, data, "macro.yaml", macro)

	useFakeEP(t, &fakeEP{okFor: 0, refuse: quotaRefused})
	if _, err := runAny(t, data, "ep", "news", "AAA"); err == nil {
		t.Error("news under a 429 succeeded")
	}
	if _, err := runAny(t, data, "ep", "news", "--market"); err == nil {
		t.Error("market news under a 429 succeeded")
	}
	for _, p := range []string{"stocks/AAA/news_eulerpool.yaml", "market_news.yaml"} {
		if _, err := os.Stat(filepath.Join(data, p)); err == nil {
			t.Errorf("%s was written", p)
		}
	}
}

func TestARateLimitedReturnsRunKeepsEveryFile(t *testing.T) {
	useFakeEP(t, &fakeEP{okFor: 0, refuse: quotaRefused})
	data := t.TempDir()
	ret := seed(t, data, "stocks/AAA/returns.yaml", "as_of: \"2026-10-04\"\nprice_cagr_pct:\n  1y: 5\ntotal_return_pct: {}\ndividend_growth_pct: {}\n")
	bench := seed(t, data, "benchmark.yaml", "as_of: \"2026-10-04\"\nsource: eulerpool\nname: S&P 500 (SPY)\nisin: US78462F1030\nmonthly_closes:\n  2026-09: 600\n")
	y := 7.5
	block := &returns.Figures{AsOf: "2026-10-04", YieldPct: &y, PriceCAGR: map[string]*float64{"1y": &y}}
	doc := ScreenDoc{Stocks: []ScreenCandidate{{Ticker: "CCC", ISIN: "ZZ0000000004", Returns: block}}}
	b, err := docfmt.MarshalYAML(doc)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, data, "runs/2026-12-01/screen.yaml", string(b))

	m := decode(t, run(t, data, "ep", "returns", "AAA=ZZ0000000001", "--screen", "--run", "2026-12-01"))
	sameFile(t, data, "stocks/AAA/returns.yaml", ret)
	sameFile(t, data, "benchmark.yaml", bench)
	if m["rate_limited"] != true {
		t.Errorf("no rate_limited: %v", m)
	}
	var after ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs/2026-12-01/screen.yaml"), &after)
	got := after.Stocks[0].Returns
	if got == nil || got.YieldPct == nil || *got.YieldPct != 7.5 || got.AsOf != "2026-10-04" {
		t.Errorf("the screen's returns block was not kept: %+v", got)
	}
}

func TestARateLimitedEnrichClearsNothing(t *testing.T) {
	useFakeEP(t, &fakeEP{okFor: 0, refuse: quotaRefused})
	data := t.TempDir()
	ter, aum := 0.2, 1500.0
	doc := ScreenDoc{
		Stocks: []ScreenCandidate{{Ticker: "CCC", ISIN: "ZZ0000000004"}},
		Funds:  []FundCandidate{{Ticker: "FFF", ISIN: "ZZ0000000003", Facts: &FundFacts{TERPct: &ter, AUMMillions: &aum}}},
	}
	b, _ := docfmt.MarshalYAML(doc)
	seed(t, data, "runs/2026-12-01/screen.yaml", string(b))
	m := decode(t, run(t, data, "screen", "enrich", "--run", "2026-12-01"))
	lim, _ := m["eulerpool_rate_limited"].([]any)
	if len(lim) != 2 || m["rate_limited"] != true {
		t.Errorf("report %v", m)
	}
	var after ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs/2026-12-01/screen.yaml"), &after)
	if f := after.Funds[0].Facts; f == nil || f.TERPct == nil || *f.TERPct != 0.2 || f.AUMMillions == nil || len(after.Stocks[0].Flags) != 0 {
		t.Errorf("a field was cleared or flagged: %+v %+v", after.Funds[0].Facts, after.Stocks[0])
	}
}

func TestTheBudgetKeepsTheFile(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	useFakeEP(t, f)
	data := t.TempDir()
	want := seed(t, data, "stocks/AAA/financial_data.yaml", oldDossier)
	m := decode(t, run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--max-requests", "4"))
	sameFile(t, data, "stocks/AAA/financial_data.yaml", want)
	if f.hits.Load() != 4 || m["rate_limited"] != true {
		t.Errorf("%d requests, report %v", f.hits.Load(), m)
	}
	if e := m["results"].([]any)[0].(map[string]any)["error"].(string); !strings.Contains(e, "request budget reached") {
		t.Errorf("error %q", e)
	}
	// The environment sets the same cap.
	f2 := &fakeEP{okFor: 1000}
	useFakeEP(t, f2)
	t.Setenv(maxRequestsEnv, "2")
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001")
	if f2.hits.Load() != 2 {
		t.Errorf("%s=2 let %d requests through", maxRequestsEnv, f2.hits.Load())
	}
}

func TestTheReserveStopsAtTheKeptQuota(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	cache := useFakeEP(t, f)
	if err := eulerpool.SaveQuota(filepath.Join(cache, eulerpool.QuotaFile), eulerpool.Quota{Limit: 1000, Remaining: 40, Reset: farReset(), AsOf: nowUTC()}); err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	want := seed(t, data, "stocks/AAA/financial_data.yaml", oldDossier)
	m := decode(t, run(t, data, "ep", "fetch", "AAA=ZZ0000000001"))
	sameFile(t, data, "stocks/AAA/financial_data.yaml", want)
	if f.hits.Load() != 0 || !strings.Contains(m["results"].([]any)[0].(map[string]any)["error"].(string), "reserve of 50") {
		t.Errorf("%d requests, report %v", f.hits.Load(), m)
	}
	// --reserve -1 turns it off.
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001", "--reserve", "-1")
	if f.hits.Load() == 0 {
		t.Error("--reserve -1 still stopped the run")
	}
}

func TestAnEstimateAsksAndWritesNothing(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	useFakeEP(t, f)
	data := t.TempDir()
	seed(t, data, "watchlist.yaml", "items:\n  - ticker: AAA\n    isin: ZZ0000000001\n    kind: stock\n")
	m := decode(t, run(t, data, "ep", "fetch", "--watchlist", "--estimate"))
	if m["would_request"] != float64(20) || f.hits.Load() != 0 {
		t.Errorf("estimate %v after %d requests; want 20 and none", m, f.hits.Load())
	}
	if _, err := os.Stat(filepath.Join(data, "stocks/AAA/financial_data.yaml")); err == nil {
		t.Error("the estimate wrote a dossier")
	}
	m = decode(t, run(t, data, "ep", "returns", "AAA=ZZ0000000001", "--estimate"))
	// 3 for the stock, 2 for the benchmark fund.
	if m["would_request"] != float64(5) || f.hits.Load() != 0 {
		t.Errorf("returns estimate %v", m)
	}
	for _, p := range []string{"stocks/AAA/returns.yaml", "benchmark.yaml"} {
		if _, err := os.Stat(filepath.Join(data, p)); err == nil {
			t.Errorf("the estimate wrote %s", p)
		}
	}
	m = decode(t, run(t, data, "ep", "etf", "FFF=ZZ0000000003", "--estimate"))
	if m["would_request"] != float64(5) {
		t.Errorf("etf estimate %v", m)
	}
}

func TestTheQuotaIsKeptForPbEpQuota(t *testing.T) {
	f := &fakeEP{okFor: 1000}
	useFakeEP(t, f)
	data := t.TempDir()
	m := decode(t, run(t, data, "ep", "quota"))
	if m["quota"] != nil {
		t.Errorf("a quota before any request: %v", m)
	}
	run(t, data, "ep", "fetch", "AAA=ZZ0000000001")
	n := f.hits.Load()
	m = decode(t, run(t, data, "ep", "quota"))
	q, _ := m["quota"].(map[string]any)
	if q["remaining"] != float64(700) || q["window"] != "month" || m["age"] == nil || f.hits.Load() != n {
		t.Errorf("pb ep quota %v (requests %d -> %d)", m, n, f.hits.Load())
	}
	m = decode(t, run(t, data, "ep", "quota", "--live"))
	if f.hits.Load() != n+1 || m["requests"] != float64(1) {
		t.Errorf("--live spent %d requests: %v", f.hits.Load()-n, m)
	}
}

func nowUTC() time.Time   { return time.Now().UTC() }
func farReset() time.Time { return time.Now().UTC().AddDate(0, 1, 0) }
