package eulerpool

// quota_test.go - living on a monthly quota: a 429 never ends as a degraded document, the first
// quota refusal stops every later request, a per-second 429 is still retried, the X-RateLimit
// headers are read and kept, a budget stops the run, and an estimate counts without asking.
// Made-up bodies in the vendor's shape.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// quotaBodyJSON is a quota refusal in the shape the vendor's log showed, with made-up figures.
const quotaBodyJSON = `{"error":"Monthly request limit exceeded","code":"monthly_quota_exceeded","message":"You used 1003 of 1000 requests.","limit":1000,"usage":1003,"plan":"free"}`

// testProfile is a made-up equity/profile.
const testProfile = `{"isin":"ZZ0000000001","name":"Test Co","country":"US","currency":"XTS","shares":"100"}`

// vendor is a fake API: requests up to okFor answer 200 (the profile on equity/profile, [] or {}
// elsewhere) with the quota headers; the ones after answer with refuse. It counts every request.
type vendor struct {
	okFor  int32
	refuse func(w http.ResponseWriter)
	n      atomic.Int32
	mu     sync.Mutex
	paths  []string
}

func (v *vendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := v.n.Add(1)
	v.mu.Lock()
	v.paths = append(v.paths, r.URL.Path)
	v.mu.Unlock()
	if n > v.okFor && v.refuse != nil {
		v.refuse(w)
		return
	}
	w.Header().Set("X-RateLimit-Limit", "1000")
	w.Header().Set("X-RateLimit-Remaining", "900")
	w.Header().Set("X-RateLimit-Reset", "1798761600")
	w.Header().Set("X-RateLimit-Window", "month")
	p := strings.TrimPrefix(r.URL.Path, "/api/1/")
	switch {
	case strings.HasPrefix(p, "equity/profile/"):
		_, _ = w.Write([]byte(testProfile))
	case strings.HasPrefix(p, "equity/overview/"), strings.HasPrefix(p, "equity/metrics/"), strings.HasPrefix(p, "etf/profile/"):
		_, _ = w.Write([]byte(`{}`))
	case strings.HasPrefix(p, "charting/ohlcv/"):
		_, _ = w.Write([]byte(`{"t":[1790000000,1792600000],"c":[10.5,11.25]}`))
	case strings.HasPrefix(p, "etf/quotes/"):
		_, _ = w.Write([]byte(`[[1790000000000,50.5],[1792600000000,51.25]]`))
	default:
		_, _ = w.Write([]byte(`[]`))
	}
}

func quotaRefusalRemaining0(w http.ResponseWriter) {
	w.Header().Set("X-RateLimit-Remaining", "0")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(quotaBodyJSON))
}

func newVendorClient(t *testing.T, v *vendor) *Client {
	t.Helper()
	srv := httptest.NewServer(v)
	t.Cleanup(srv.Close)
	c := NewClientWithKey(fakeKey)
	c.Base, c.Pacer, c.Backoff = srv.URL+"/api/1/", nil, []time.Duration{time.Millisecond, time.Millisecond}
	c.Now = func() time.Time { return calNow }
	c.Reserve = -1
	return c
}

func TestAQuotaRefusalEndsTheDossierAndStopsEveryLaterRequest(t *testing.T) {
	v := &vendor{okFor: 3, refuse: quotaRefusalRemaining0}
	c := newVendorClient(t, v)
	d, err := c.Fetch(context.Background(), "ZZ0000000001")
	if d != nil || !errors.Is(err, ErrQuotaExhausted) || !errors.Is(err, ErrRateLimited) || !Limited(err) {
		t.Fatalf("Fetch = %v, %v; want no dossier and a quota error", d, err)
	}
	var se *StatusError
	if !errors.As(err, &se) || se.Status != http.StatusTooManyRequests {
		t.Errorf("the error does not wrap the StatusError: %v", err)
	}
	if got := v.n.Load(); got != 4 {
		t.Errorf("the server saw %d requests, want 4 (3 answered, 1 refused, none retried, nothing after)", got)
	}
	// A second name in the same run asks nothing.
	if _, err := c.Fetch(context.Background(), "ZZ0000000002"); !errors.Is(err, ErrQuotaExhausted) {
		t.Errorf("second Fetch: %v", err)
	}
	if got := v.n.Load(); got != 4 {
		t.Errorf("after exhaustion the server saw %d requests, want still 4", got)
	}
	if q, ok := c.Quota(); !ok || q.Remaining != 0 || q.Limit != 1000 {
		t.Errorf("quota %+v %v, want 0 left of 1000", q, ok)
	}
}

func TestTheQuotaCodeAloneMarksExhaustion(t *testing.T) {
	v := &vendor{okFor: 0, refuse: func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(quotaBodyJSON))
	}}
	c := newVendorClient(t, v)
	_, err := c.Profile(context.Background(), "ZZ0000000001")
	if !errors.Is(err, ErrQuotaExhausted) || v.n.Load() != 1 {
		t.Fatalf("err %v after %d requests; want a quota error and no retry", err, v.n.Load())
	}
}

func TestAPlain429IsRetriedThenRateLimited(t *testing.T) {
	v := &vendor{okFor: 0, refuse: func(w http.ResponseWriter) {
		w.Header().Set("X-RateLimit-Remaining", "500")
		w.WriteHeader(http.StatusTooManyRequests)
	}}
	c := newVendorClient(t, v)
	_, err := c.Profile(context.Background(), "ZZ0000000001")
	if !errors.Is(err, ErrRateLimited) || errors.Is(err, ErrQuotaExhausted) {
		t.Fatalf("err %v; want a rate limit that is not the quota", err)
	}
	if v.n.Load() != 3 || c.Attempts() != 3 || c.Requests() != 1 {
		t.Errorf("%d requests, %d attempts counted, %d first requests; want 3, 3, 1", v.n.Load(), c.Attempts(), c.Requests())
	}
	// Not the month's quota: the next route is still asked.
	_, _ = c.Overview(context.Background(), "ZZ0000000001")
	if v.n.Load() != 6 {
		t.Errorf("after a per-second 429 the next route was not asked (%d requests)", v.n.Load())
	}
}

func TestAPerSecond429ThenOKIsAnAnswer(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("X-RateLimit-Remaining", "500")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(testProfile))
	}))
	t.Cleanup(srv.Close)
	c := NewClientWithKey(fakeKey)
	c.Base, c.Pacer, c.Backoff, c.Reserve = srv.URL+"/api/1/", nil, []time.Duration{time.Millisecond}, -1
	p, err := c.Profile(context.Background(), "ZZ0000000001")
	if err != nil || p.Name != "Test Co" {
		t.Fatalf("Profile = %+v, %v", p, err)
	}
}

func TestEveryFetcherStopsOnALimitInsteadOfAGap(t *testing.T) {
	ctx := context.Background()
	// routes is how many requests each makes, so the 429 can land on every one of them.
	for name, tc := range map[string]struct {
		routes int32
		call   func(*Client) error
	}{
		"ETFLine": {5, func(c *Client) error { _, err := c.ETFLine(ctx, "ZZ0000000003", Line{Symbol: "TEST.L"}); return err }},
		"Macro": {5, func(c *Client) error {
			_, err := c.Macro(ctx, []string{"US"}, MacroOptions{BaseAreas: []string{"US"}})
			return err
		}},
		"Stock":     {2, func(c *Client) error { _, err := c.StockSeries(ctx, "ZZ0000000001", 1); return err }},
		"ETFSeries": {2, func(c *Client) error { _, err := c.ETFSeries(ctx, "ZZ0000000003"); return err }},
		"Facts":     {2, func(c *Client) error { _, err := c.Facts(ctx, "ZZ0000000003"); return err }},
	} {
		call := tc.call
		for ok := int32(0); ok < tc.routes; ok++ {
			v := &vendor{okFor: ok, refuse: quotaRefusalRemaining0}
			if err := call(newVendorClient(t, v)); !errors.Is(err, ErrRateLimited) {
				t.Errorf("%s with %d answers before the 429: %v, want a rate-limit error", name, ok, err)
			}
		}
	}
}

func TestQuotaHeaders(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	h := http.Header{}
	h.Set("x-ratelimit-limit", "1000")
	h.Set("x-ratelimit-remaining", "999")
	h.Set("x-ratelimit-reset", "1798761600")
	h.Set("x-ratelimit-window", "month")
	q, ok := ParseQuota(h, now)
	want := Quota{Limit: 1000, Remaining: 999, Reset: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Window: "month", AsOf: now}
	if !ok || q != want {
		t.Errorf("present: %+v %v, want %+v", q, ok, want)
	}
	if !q.Current(now) || q.Current(want.Reset) {
		t.Error("the count should apply before the reset and not from it on")
	}
	if _, ok := ParseQuota(http.Header{}, now); ok {
		t.Error("absent headers gave a quota")
	}
	bad := http.Header{}
	bad.Set("X-RateLimit-Remaining", "lots")
	if _, ok := ParseQuota(bad, now); ok {
		t.Error("a malformed remaining gave a quota")
	}
	bad.Set("X-RateLimit-Remaining", "12")
	bad.Set("X-RateLimit-Limit", "-")
	bad.Set("X-RateLimit-Reset", "2027-01-01")
	if q, ok := ParseQuota(bad, now); !ok || q.Remaining != 12 || q.Limit != 0 || !q.Reset.IsZero() {
		t.Errorf("malformed limit and reset: %+v %v, want only remaining", q, ok)
	}
	// No reset known: the count applies within its calendar month.
	q = Quota{Remaining: 3, AsOf: now}
	if !q.Current(now.AddDate(0, 0, 5)) || q.Current(now.AddDate(0, 1, 0)) {
		t.Error("a count without a reset should apply within its month only")
	}
}

func TestTheQuotaFileRoundTrips(t *testing.T) {
	p := filepath.Join(t.TempDir(), QuotaFile)
	v := &vendor{okFor: 5}
	c := newVendorClient(t, v)
	c.QuotaPath = p
	if _, err := c.Profile(context.Background(), "ZZ0000000001"); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveQuota(); err != nil {
		t.Fatal(err)
	}
	got, ok := LoadQuota(p)
	want, _ := c.Quota()
	if !ok || got != want || got.Remaining != 900 || got.Window != "month" {
		t.Errorf("loaded %+v %v, want %+v", got, ok, want)
	}
	if _, ok := LoadQuota(filepath.Join(t.TempDir(), "none.json")); ok {
		t.Error("a missing file loaded")
	}
}

func TestTheBudgetStopsAtN(t *testing.T) {
	v := &vendor{okFor: 1000}
	c := newVendorClient(t, v)
	c.MaxRequests = 5
	d, err := c.Fetch(context.Background(), "ZZ0000000001")
	if d != nil || !errors.Is(err, ErrBudget) || !Limited(err) {
		t.Fatalf("Fetch = %v, %v; want the budget error", d, err)
	}
	if v.n.Load() != 5 {
		t.Errorf("the server saw %d requests, want 5", v.n.Load())
	}
	if !strings.Contains(LimitHeadline(err), "5 network requests") {
		t.Errorf("headline %q", LimitHeadline(err))
	}
}

func TestTheReserveStopsBeforeTheLastRequests(t *testing.T) {
	v := &vendor{okFor: 1000}
	c := newVendorClient(t, v)
	c.Reserve = 900 // the fake answers "900 remaining"
	if _, err := c.Profile(context.Background(), "ZZ0000000001"); err != nil {
		t.Fatalf("the first request, with no quota known yet: %v", err)
	}
	_, err := c.Overview(context.Background(), "ZZ0000000001")
	if !errors.Is(err, ErrBudget) || v.n.Load() != 1 {
		t.Fatalf("err %v after %d requests; want the reserve to stop the second", err, v.n.Load())
	}
	// A count from before its reset does not hold the run back.
	c2 := newVendorClient(t, v)
	c2.Reserve = 50
	c2.SetQuota(Quota{Remaining: 0, Reset: calNow.Add(-time.Hour), AsOf: calNow.Add(-48 * time.Hour)})
	if _, err := c2.Profile(context.Background(), "ZZ0000000001"); err != nil {
		t.Errorf("a stale count stopped the run: %v", err)
	}
}

type mapCache map[string][]byte

func (m mapCache) Get(k string) ([]byte, time.Time, bool) {
	b, ok := m[k]
	return b, calNow, ok
}
func (m mapCache) Put(k string, b []byte, _ time.Time) error { m[k] = b; return nil }

func TestAnEstimateCountsMissesAndAsksNothing(t *testing.T) {
	v := &vendor{okFor: 1000}
	c := newVendorClient(t, v)
	cache := mapCache{"equity/profile/ZZ0000000001": []byte(testProfile)}
	c.Cache, c.Estimate = cache, true
	d, err := c.Fetch(context.Background(), "ZZ0000000001")
	if err != nil || d == nil {
		t.Fatalf("Fetch in estimate mode: %v, %v", d, err)
	}
	if v.n.Load() != 0 {
		t.Errorf("an estimate sent %d requests", v.n.Load())
	}
	// 20 routes on a cold US name; the cached profile is not counted.
	if got := c.WouldRequest(); got != 19 {
		t.Errorf("would request %d, want 19", got)
	}
	c2 := newVendorClient(t, v)
	c2.Estimate = true
	if _, err := c2.StockSeries(context.Background(), "ZZ0000000001", 1); !errors.Is(err, ErrEstimated) || c2.WouldRequest() != 3 {
		t.Errorf("StockSeries estimate: %v, %d; want 3", err, c2.WouldRequest())
	}
	c3 := newVendorClient(t, v)
	c3.Estimate = true
	_, _ = c3.ETFLine(context.Background(), "ZZ0000000003", Line{})
	if c3.WouldRequest() != 5 {
		t.Errorf("ETF estimate %d, want 5", c3.WouldRequest())
	}
}

func TestThePaceIsFreeTierSafeAndOverridable(t *testing.T) {
	t.Setenv(PaceEnv, "")
	if pace() != 220*time.Millisecond {
		t.Errorf("default pace %v", pace())
	}
	t.Setenv(PaceEnv, "0")
	if pace() != 0 {
		t.Errorf("override %v", pace())
	}
}
