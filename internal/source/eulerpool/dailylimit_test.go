package eulerpool

// dailylimit_test.go - the daily limit: a daily refusal, an unknown *_quota_exceeded code, a body with
// limit and usage only, and the same body on the second retry each stop at once and keep their
// machine fields; the day's count rolls over at 00:00 UTC, is added to the file and stops at the
// limit; the cache lifetimes, the refresh and earnings expiry, and the fetched dates. Made-up bodies.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Made-up refusal bodies in shapes the vendor documents or might send.
const (
	dailyBodyJSON   = `{"error":"Daily request limit exceeded","code":"daily_quota_exceeded","message":"Made-up prose: try again tomorrow.","limit":100,"usage":100,"plan":"free"}`
	unknownBodyJSON = `{"error":"Some limit","code":"burst_quota_exceeded","message":"made-up prose"}`
	limitUsageJSON  = `{"limit":"100","usage":101}`
)

func refuseWith(body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("X-RateLimit-Remaining", "640") // the month's count is not what ran out
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(body))
	}
}

func TestEveryQuotaShapeStopsAtOnceWithItsWindow(t *testing.T) {
	for name, tc := range map[string]struct {
		body, window, rule string
		daily              bool
	}{
		"daily code":          {dailyBodyJSON, WindowDaily, "code", true},
		"unknown code":        {unknownBodyJSON, WindowMonthly, "code", false},
		"unknown, daily":      {`{"code":"x_quota_exceeded","window":"day"}`, WindowDaily, "code", true},
		"limit and usage":     {limitUsageJSON, WindowMonthly, "limit_usage", false},
		"limit, usage, daily": {`{"limit":100,"usage":100,"window":"daily"}`, WindowDaily, "limit_usage", true},
	} {
		v := &vendor{okFor: 1, refuse: refuseWith(tc.body)}
		c := newVendorClient(t, v)
		if _, err := c.Profile(context.Background(), "ZZ0000000001"); err != nil {
			t.Fatalf("%s: first request: %v", name, err)
		}
		_, err := c.Overview(context.Background(), "ZZ0000000001")
		if !errors.Is(err, ErrQuotaExhausted) || errors.Is(err, ErrDailyLimit) != tc.daily || v.n.Load() != 2 {
			t.Errorf("%s: %v after %d requests; want a quota refusal, daily %v, no retry", name, err, v.n.Load(), tc.daily)
		}
		if tc.daily && !strings.Contains(LimitHeadline(err), "the daily limit is used up; it resets at 00:00 UTC (") {
			t.Errorf("%s: headline %q", name, LimitHeadline(err))
		}
		// Later routes ask nothing.
		if _, err := c.Metrics(context.Background(), "ZZ0000000001"); !errors.Is(err, ErrQuotaExhausted) || v.n.Load() != 2 {
			t.Errorf("%s: after the refusal: %v, %d requests", name, err, v.n.Load())
		}
		r := c.LastRefusal()
		if r == nil || r.Window != tc.window || r.Rule != tc.rule || !r.At.Equal(calNow) {
			t.Errorf("%s: refusal %+v", name, r)
		}
		// A day's refusal leaves the month's count as the headers said it.
		if q, _ := c.Quota(); tc.daily && q.Remaining != 640 {
			t.Errorf("%s: the daily refusal zeroed the month: %+v", name, q)
		}
	}
}

func TestTheRefusalKeepsMachineFieldsOnly(t *testing.T) {
	p := filepath.Join(t.TempDir(), QuotaFile)
	v := &vendor{okFor: 0, refuse: refuseWith(dailyBodyJSON)}
	c := newVendorClient(t, v)
	c.QuotaPath = p
	_, _ = c.Profile(context.Background(), "ZZ0000000001")
	if err := c.SaveQuota(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, prose := range []string{"Made-up prose", "Daily request limit", fakeKey} {
		if strings.Contains(string(b), prose) {
			t.Errorf("quota.json keeps %q:\n%s", prose, b)
		}
	}
	st, ok := LoadState(p)
	r := st.LastRefusal
	if !ok || r == nil || r.Code != dailyQuotaCode || r.Plan != "free" || r.Limit == nil || *r.Limit != 100 || r.Usage == nil || *r.Usage != 100 {
		t.Errorf("state %+v, refusal %+v", st, r)
	}
	if st.Today == nil || st.Today.Count != 1 || st.Today.Date != "2026-11-03" {
		t.Errorf("today %+v, want the refused attempt counted", st.Today)
	}
	// The next run on the same UTC day asks nothing; the day after, it asks again.
	c2 := newVendorClient(t, v)
	c2.Reserve = 0
	c2.SetState(st)
	if _, err := c2.Profile(context.Background(), "ZZ0000000001"); !errors.Is(err, ErrBudget) || v.n.Load() != 1 {
		t.Errorf("same day: %v after %d requests", err, v.n.Load())
	} else if !strings.Contains(err.Error(), "the daily limit is used up; it resets at 00:00 UTC") {
		t.Errorf("same day: %v", err)
	}
	c3 := newVendorClient(t, &vendor{okFor: 5})
	c3.Reserve = 0
	c3.Now = func() time.Time { return calNow.Add(13 * time.Hour) } // 01:00 UTC the next day
	c3.SetState(st)
	if _, err := c3.Profile(context.Background(), "ZZ0000000001"); err != nil {
		t.Errorf("the next day: %v", err)
	}
}

func TestTheSameBodyOnTheSecondRetryIsAQuotaRefusal(t *testing.T) {
	v := &vendor{okFor: 0, refuse: refuseWith(`{"error":"made-up"}`)}
	c := newVendorClient(t, v)
	_, err := c.Profile(context.Background(), "ZZ0000000001")
	if !errors.Is(err, ErrQuotaExhausted) || v.n.Load() != 3 {
		t.Fatalf("%v after %d requests; want a quota refusal after the second retry", err, v.n.Load())
	}
	if r := c.LastRefusal(); r == nil || r.Rule != "same_body" || r.Window != WindowMonthly {
		t.Errorf("refusal %+v", r)
	}
	if _, err := c.Overview(context.Background(), "ZZ0000000001"); !errors.Is(err, ErrQuotaExhausted) || v.n.Load() != 3 {
		t.Errorf("a later route: %v, %d requests", err, v.n.Load())
	}
	// Bodies that differ are a moment's rate limit.
	var n atomic.Int32
	v2 := &vendor{okFor: 0, refuse: func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"made-up","n":` + string(rune('0'+n.Add(1))) + `}`))
	}}
	c2 := newVendorClient(t, v2)
	if _, err := c2.Profile(context.Background(), "ZZ0000000001"); !errors.Is(err, ErrRateLimited) || errors.Is(err, ErrQuotaExhausted) {
		t.Errorf("differing bodies: %v", err)
	}
}

func TestTheDayIsCountedAndStopsAtTheLimit(t *testing.T) {
	p := filepath.Join(t.TempDir(), QuotaFile)
	if err := SaveState(p, QuotaState{Today: &DayCount{Date: "2026-11-03", Count: 7}}); err != nil {
		t.Fatal(err)
	}
	st, _ := LoadState(p)
	v := &vendor{okFor: 1000}
	c := newVendorClient(t, v)
	c.QuotaPath, c.DailyLimit = p, 10
	c.SetState(st)
	_, err := c.Fetch(context.Background(), "ZZ0000000001")
	if !errors.Is(err, ErrBudget) || v.n.Load() != 3 {
		t.Fatalf("%v after %d requests; want the daily limit after 3 (7 counted before)", err, v.n.Load())
	}
	if !strings.Contains(LimitHeadline(err), "daily limit of 10") || !strings.Contains(LimitHeadline(err), "00:00 UTC") {
		t.Errorf("headline %q", LimitHeadline(err))
	}
	// Another run on this machine saved 2 meanwhile: both count.
	if err := SaveState(p, QuotaState{Today: &DayCount{Date: "2026-11-03", Count: 9}}); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveQuota(); err != nil {
		t.Fatal(err)
	}
	if st, _ := LoadState(p); st.Today == nil || st.Today.Count != 12 || st.AsOf.IsZero() {
		t.Errorf("saved %+v, want 9 + 3 and the vendor's count", st)
	}
	if d := c.Today(); d.Count != 12 {
		t.Errorf("today %+v after the save", d)
	}
	// Saving again adds nothing.
	_ = c.SaveQuota()
	if st, _ := LoadState(p); st.Today.Count != 12 {
		t.Errorf("a second save added again: %+v", st.Today)
	}
	// At 00:00 UTC the count starts again.
	c.Now = func() time.Time { return time.Date(2026, 11, 4, 0, 0, 1, 0, time.UTC) }
	if d := c.Today(); d.Date != "2026-11-04" || d.Count != 0 {
		t.Errorf("after midnight %+v", d)
	}
	if _, err := c.Profile(context.Background(), "ZZ0000000001"); err != nil {
		t.Errorf("the new day: %v", err)
	}
	_ = c.SaveQuota()
	if st, _ := LoadState(p); st.Today.Date != "2026-11-04" || st.Today.Count != 1 {
		t.Errorf("the new day saved %+v", st.Today)
	}
}

func TestRetriesCountAgainstTheDay(t *testing.T) {
	v := &vendor{okFor: 0, refuse: func(w http.ResponseWriter) { w.WriteHeader(http.StatusTooManyRequests) }}
	c := newVendorClient(t, v)
	_, _ = c.Profile(context.Background(), "ZZ0000000001")
	if d := c.Today(); d.Count != 3 {
		t.Errorf("today %+v, want 3 (one request, two retries)", d)
	}
}

func TestTheDefaultLifetimesAreUnchanged(t *testing.T) {
	if TTLQuote != 12*time.Hour || TTLFundament != 7*24*time.Hour || TTLNews != 6*time.Hour || TTLMacro != 12*time.Hour || DefaultCacheMaxAge != 30*24*time.Hour || DefaultCacheBytes != 200<<20 {
		t.Error("a default lifetime changed")
	}
	c := NewClientWithKey(fakeKey)
	if c.quoteTTL() != TTLQuote || c.fundamentTTL() != TTLFundament {
		t.Error("an unset lifetime is not the default")
	}
}

// agedCache answers every key with a body fetched at its own age.
type agedCache struct {
	at   map[string]time.Time
	body map[string][]byte
}

func (a *agedCache) Get(k string) ([]byte, time.Time, bool) {
	b, ok := a.body[k]
	return b, a.at[k], ok
}
func (a *agedCache) Put(k string, b []byte, at time.Time) error {
	a.body[k], a.at[k] = b, at
	return nil
}

func TestTheLifetimesDecideWhatTheCacheAnswers(t *testing.T) {
	key := "equity/profile/ZZ0000000001"
	seeded := func(age time.Duration) *agedCache {
		return &agedCache{at: map[string]time.Time{key: calNow.Add(-age)}, body: map[string][]byte{key: []byte(testProfile)}}
	}
	ask := func(c *Client, ctx context.Context) int32 {
		v := &vendor{okFor: 1000}
		srv := newVendorClient(t, v)
		c.Base = srv.Base
		_, _ = c.Profile(ctx, "ZZ0000000001")
		return v.n.Load()
	}
	mk := func(age time.Duration) *Client {
		c := NewClientWithKey(fakeKey)
		c.Pacer, c.Backoff, c.Reserve, c.Cache = nil, []time.Duration{}, -1, seeded(age)
		c.Now = func() time.Time { return calNow }
		return c
	}
	bg := context.Background()
	if ask(mk(10*24*time.Hour), bg) != 1 {
		t.Error("a 10-day body answered under the 7-day default")
	}
	c := mk(10 * 24 * time.Hour)
	c.Lifetimes.Fundament = 30 * 24 * time.Hour
	if ask(c, bg) != 0 {
		t.Error("a 10-day body was asked again under fundament_days 30")
	}
	c = mk(2 * 24 * time.Hour)
	one := 24 * time.Hour
	c.MaxAge = &one
	if ask(c, bg) != 1 {
		t.Error("--max-age 1 let a 2-day body answer")
	}
	if ask(mk(time.Hour), WithRefresh(bg)) != 1 {
		t.Error("a refresh was answered from the cache")
	}
	if ask(mk(48*time.Hour), WithNotBefore(bg, calNow.Add(-24*time.Hour))) != 1 {
		t.Error("a body from before the earnings date answered")
	}
	if ask(mk(12*time.Hour), WithNotBefore(bg, calNow.Add(-24*time.Hour))) != 0 {
		t.Error("a body from after the earnings date was asked again")
	}
}

func TestFetchedIsTheOldestBodyUsed(t *testing.T) {
	v := &vendor{okFor: 1000}
	c := newVendorClient(t, v)
	cache := &agedCache{at: map[string]time.Time{}, body: map[string][]byte{}}
	c.Cache, c.Lifetimes.Fundament = cache, 30*24*time.Hour
	if _, err := c.Fetch(context.Background(), "ZZ0000000001"); err != nil {
		t.Fatal(err)
	}
	// The dividends were cached 20 days ago; everything else is asked now.
	cache.at["equity/dividends/ZZ0000000001"] = calNow.AddDate(0, 0, -20)
	d, err := c.Fetch(context.Background(), "ZZ0000000001")
	if err != nil {
		t.Fatal(err)
	}
	if d.AsOf != "2026-11-03" || d.Fetched != "2026-10-14" {
		t.Errorf("as_of %s fetched %s, want 2026-11-03 and 2026-10-14", d.AsOf, d.Fetched)
	}
	r, err := c.Refresh(context.Background(), d, []string{SectionDividends, SectionInsider})
	if err != nil {
		t.Fatal(err)
	}
	if r.SectionsFetched[SectionDividends] != "2026-10-14" || r.SectionsFetched[SectionInsider] != "2026-11-03" || r.Fetched != d.Fetched {
		t.Errorf("sections_fetched %v, fetched %s", r.SectionsFetched, r.Fetched)
	}
}

func TestTheOHLCVKeyHoldsAcrossDays(t *testing.T) {
	keys := map[string]bool{}
	for _, now := range []time.Time{calNow, calNow.AddDate(0, 0, 3), time.Date(2028, 12, 31, 23, 0, 0, 0, time.UTC)} {
		c := NewClientWithKey(fakeKey)
		c.Estimate, c.Now = true, func() time.Time { return now }
		_, _ = c.StockSeries(context.Background(), "ZZ0000000001", 1)
		for k := range c.would {
			if strings.HasPrefix(k, "equity/candles/") { // the daily prices' route since v0.2.8
				keys[k] = true
			}
		}
	}
	if len(keys) != 1 {
		t.Errorf("ohlcv keys %v, want one", keys)
	}
	for k := range keys {
		if u, _ := url.Parse("x?" + strings.SplitN(k, "?", 2)[1]); u.Query().Get("span") != "11y" {
			t.Errorf("key %s", k)
		}
	}
}
