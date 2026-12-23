package eulerpool

// quota.go - living on a monthly quota and a daily limit: a 429 is classified (a moment's rate limit,
// or the day's or the month's quota used up), the quota headers and this machine's count of the UTC
// day are kept between runs, and a run can be capped (--max-requests, --reserve, --daily-limit) or
// priced before it spends anything (--estimate).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/httpx"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/store"
)

var (
	// ErrRateLimited is a 429 that survived the retries. A file whose data it cut short is kept, not
	// overwritten with a degraded one.
	ErrRateLimited = errors.New("eulerpool: rate limited (http 429)")
	// ErrQuotaExhausted is a 429 that means the month's quota is used up; it also matches
	// ErrRateLimited. After the first one the client asks nothing more in this run.
	ErrQuotaExhausted = errors.New("eulerpool: rate limited (http 429), the monthly request quota is used up")
	// ErrDailyLimit is a quota refusal for the day (daily_quota_exceeded); it also matches
	// ErrQuotaExhausted and ErrRateLimited. The day resets at 00:00 UTC.
	ErrDailyLimit = errors.New("eulerpool: rate limited (http 429), the daily limit is used up")
	// ErrBudget is the run's own cap (--max-requests, --reserve, --daily-limit), handled like
	// ErrQuotaExhausted.
	ErrBudget = errors.New("eulerpool: request budget reached")
	// ErrEstimated is a cache miss in estimate mode: counted, not asked.
	ErrEstimated = errors.New("eulerpool: not asked (estimate)")
)

// The machine fields of the vendor's quota refusals; their prose is never matched. Any other code
// ending in quotaSuffix is a quota refusal too.
const (
	quotaCode      = "monthly_quota_exceeded"
	dailyQuotaCode = "daily_quota_exceeded"
	quotaSuffix    = "_quota_exceeded"
)

// The windows a quota refusal can name.
const (
	WindowDaily   = "daily"
	WindowMonthly = "monthly"
)

// LimitError is a 429, as a rate limit or as a quota used up (the day's or the month's); it wraps
// the StatusError.
type LimitError struct {
	Quota bool
	// Window is WindowDaily or WindowMonthly for a quota refusal.
	Window string
	// At is when the refusal came, for the reset a daily one names.
	At  time.Time
	Err *StatusError
}

func (e *LimitError) head() string {
	switch {
	case !e.Quota:
		return ErrRateLimited.Error()
	case e.Window == WindowDaily:
		return ErrDailyLimit.Error() + "; " + DailyReset(e.At)
	}
	return ErrQuotaExhausted.Error()
}

func (e *LimitError) Error() string {
	return e.head() + ": " + e.Err.Path + ": " + httpx.Snippet(e.Err.Body)
}

func (e *LimitError) Unwrap() error { return e.Err }

// Is matches ErrRateLimited always, ErrQuotaExhausted for a quota refusal and ErrDailyLimit for
// the day's.
func (e *LimitError) Is(target error) bool {
	return target == ErrRateLimited || (e.Quota && target == ErrQuotaExhausted) ||
		(e.Quota && e.Window == WindowDaily && target == ErrDailyLimit)
}

// DailyReset says when the UTC day after at begins: "it resets at 00:00 UTC (19:00 EST)", the
// second time in the machine's own zone.
func DailyReset(at time.Time) string {
	next := NextUTCDay(at)
	return "it resets at 00:00 UTC (" + next.In(time.Local).Format("15:04 MST") + ")"
}

// NextUTCDay is 00:00 UTC of the day after t.
func NextUTCDay(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day()+1, 0, 0, 0, 0, time.UTC)
}

// utcDay is t's UTC date, the key of the daily count.
func utcDay(t time.Time) string { return t.UTC().Format("2006-01-02") }

// Limited reports an error that is a plan limit rather than a fault: a 429 or the run's budget.
// The data such an error cut short is kept as it was.
func Limited(err error) bool {
	return errors.Is(err, ErrRateLimited) || errors.Is(err, ErrBudget)
}

// LimitHeadline is the short reason for a Limited error, without the route: the rate limit, the
// used-up quota, or the budget with what reached it.
func LimitHeadline(err error) string {
	var le *LimitError
	switch {
	case errors.As(err, &le) && le.Quota:
		return le.head()
	case errors.Is(err, ErrQuotaExhausted):
		return ErrQuotaExhausted.Error()
	case errors.Is(err, ErrRateLimited):
		return ErrRateLimited.Error()
	case errors.Is(err, ErrBudget):
		var b *budgetError
		if errors.As(err, &b) {
			return b.Error()
		}
		return ErrBudget.Error()
	}
	return err.Error()
}

type budgetError struct{ why string }

func (e *budgetError) Error() string { return ErrBudget.Error() + " (" + e.why + ")" }
func (e *budgetError) Unwrap() error { return ErrBudget }

// Quota is the vendor's own count from the X-RateLimit-* headers. The account portal may count
// differently; the headers are what the API enforces.
type Quota struct {
	Limit     int       `json:"limit,omitempty"`
	Remaining int       `json:"remaining"`
	Reset     time.Time `json:"reset,omitzero"`
	Window    string    `json:"window,omitempty"`
	AsOf      time.Time `json:"as_of"`
}

// QuotaFile is the file under DefaultCacheDir that keeps the last known quota, the day's count and
// the latest refusal's machine fields (QuotaState): numbers, dates and codes only, never the key or
// an account id.
const QuotaFile = "quota.json"

// ParseQuota reads the quota headers; ok needs a readable X-RateLimit-Remaining. The reset is Unix
// seconds (2026-12: the 1st of the month, 00:00 UTC); a malformed field is left out.
func ParseQuota(h http.Header, now time.Time) (Quota, bool) {
	rem, err := strconv.Atoi(strings.TrimSpace(h.Get("X-RateLimit-Remaining")))
	if err != nil || rem < 0 {
		return Quota{}, false
	}
	q := Quota{Remaining: rem, Window: strings.TrimSpace(h.Get("X-RateLimit-Window")), AsOf: now.UTC()}
	if l, err := strconv.Atoi(strings.TrimSpace(h.Get("X-RateLimit-Limit"))); err == nil && l > 0 {
		q.Limit = l
	}
	if r, err := strconv.ParseInt(strings.TrimSpace(h.Get("X-RateLimit-Reset")), 10, 64); err == nil && r > 0 {
		q.Reset = time.Unix(r, 0).UTC()
	}
	return q, true
}

// Current reports whether the count still applies at now: before its reset, or with no reset
// known, in the same calendar month (UTC).
func (q Quota) Current(now time.Time) bool {
	if !q.Reset.IsZero() {
		return now.Before(q.Reset)
	}
	n, a := now.UTC(), q.AsOf.UTC()
	return n.Year() == a.Year() && n.Month() == a.Month()
}

// QuotaState is everything QuotaFile keeps: the vendor's count (the same keys as Quota), this
// machine's count of the UTC day, and the machine fields of the latest quota refusal.
type QuotaState struct {
	Quota
	// Today is this machine's network attempts on one UTC day, retries included; another tool on
	// the same key is not seen.
	Today *DayCount `json:"today,omitempty"`
	// LastRefusal is the latest quota 429: its machine fields only, kept so a later session can
	// tighten the classifier against what the vendor really sent.
	LastRefusal *Refusal `json:"last_refusal,omitempty"`
}

// DayCount is the requests counted on one UTC date.
type DayCount struct {
	Date  string `json:"date" yaml:"date"`
	Count int    `json:"count" yaml:"count"`
}

// Refusal is a quota 429 as the classifier saw it: the body's machine fields (code, window, limit,
// usage, plan), never its prose or the key, and the rule that classified it.
type Refusal struct {
	At     time.Time `json:"at" yaml:"at"`
	Window string    `json:"window" yaml:"window"`
	// Rule is what made it a quota refusal: code, limit_usage, remaining_0, retry_after or same_body.
	Rule  string `json:"rule" yaml:"rule"`
	Code  string `json:"code,omitempty" yaml:"code,omitempty"`
	Limit *int64 `json:"limit,omitempty" yaml:"limit,omitempty"`
	Usage *int64 `json:"usage,omitempty" yaml:"usage,omitempty"`
	Plan  string `json:"plan,omitempty" yaml:"plan,omitempty"`
}

// Today reports whether the refusal came on now's UTC day.
func (r *Refusal) Today(now time.Time) bool { return r != nil && utcDay(r.At) == utcDay(now) }

// LoadQuota reads a quota file; ok is false when there is none or it holds no vendor count.
func LoadQuota(path string) (Quota, bool) {
	st, ok := LoadState(path)
	if !ok || st.AsOf.IsZero() {
		return Quota{}, false
	}
	return st.Quota, true
}

// LoadState reads a quota file whole; ok is false when there is none or it does not parse.
func LoadState(path string) (QuotaState, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return QuotaState{}, false
	}
	var st QuotaState
	if json.Unmarshal(b, &st) != nil {
		return QuotaState{}, false
	}
	return st, true
}

// SaveQuota writes the vendor's count to a quota file, keeping the day's count and the refusal
// already there.
func SaveQuota(path string, q Quota) error {
	st, _ := LoadState(path)
	st.Quota = q
	return SaveState(path, st)
}

// SaveState writes a quota file, two-space JSON.
func SaveState(path string, st QuotaState) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFileAtomic(path, append(b, '\n'))
}

// Quota is the last known quota: from this run's responses, else the file the client was given.
func (c *Client) Quota() (Quota, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.quota, c.quotaOK
}

// SetQuota seeds the last known quota (from QuotaFile) without marking it new.
func (c *Client) SetQuota(q Quota) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.quota, c.quotaOK = q, true
}

// SetState seeds the client from QuotaFile: the vendor's count, the day's count and the latest
// refusal, none marked new.
func (c *Client) SetState(st QuotaState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !st.AsOf.IsZero() {
		c.quota, c.quotaOK = st.Quota, true
	}
	if st.Today != nil {
		c.day, c.dayBase, c.dayN, c.daySaved = st.Today.Date, st.Today.Count, 0, 0
	}
	c.refusal = st.LastRefusal
}

// Today is the day's count at now: the requests counted on this UTC date, by this client and by
// the runs before it on this machine.
func (c *Client) Today() DayCount {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := utcDay(c.now())
	if c.day != d {
		return DayCount{Date: d}
	}
	return DayCount{Date: d, Count: c.dayBase + c.dayN}
}

// LastRefusal is the latest quota refusal known: this run's, else the file's.
func (c *Client) LastRefusal() *Refusal {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refusal
}

// SaveQuota writes QuotaPath when this run learnt something new: the vendor's count, requests to
// add to the day's count (added to the file's, so two runs on one machine both count), or a refusal.
func (c *Client) SaveQuota() error {
	if c.QuotaPath == "" {
		return nil
	}
	c.mu.Lock()
	q, dirty := c.quota, c.quotaDirty
	day, delta := c.day, c.dayN-c.daySaved
	ref, refDirty := c.refusal, c.refusalDirty
	c.mu.Unlock()
	if !dirty && delta == 0 && !refDirty {
		return nil
	}
	st, _ := LoadState(c.QuotaPath)
	if dirty {
		st.Quota = q
	}
	if delta > 0 {
		if st.Today == nil || st.Today.Date < day {
			st.Today = &DayCount{Date: day}
		}
		if st.Today.Date == day {
			st.Today.Count += delta
		}
	}
	if refDirty {
		st.LastRefusal = ref
	}
	if err := SaveState(c.QuotaPath, st); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.quotaDirty = c.quotaDirty && c.quota != q
	c.refusalDirty = c.refusalDirty && c.refusal != ref
	if c.day == day {
		c.daySaved += delta
		if st.Today != nil && st.Today.Date == day {
			// Another run's requests on this machine, saved meanwhile, now count here too.
			c.dayBase = st.Today.Count - c.daySaved
		}
	}
	return nil
}

// observe keeps the quota a response states.
func (c *Client) observe(h http.Header) {
	q, ok := ParseQuota(h, c.now())
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// A refusal may state only what is left; the limit, reset and window already known still hold.
	if c.quotaOK {
		if q.Limit == 0 {
			q.Limit = c.quota.Limit
		}
		if q.Reset.IsZero() {
			q.Reset = c.quota.Reset
		}
		if q.Window == "" {
			q.Window = c.quota.Window
		}
	}
	c.quota, c.quotaOK, c.quotaDirty = q, true, true
}

// exhaust records a quota refusal: no request is sent again in this run, the refusal is kept, and
// for the month's the kept count says 0 left until its reset (a day's leaves the month's count).
func (c *Client) exhaust(r Refusal) {
	c.exhausted.Store(true)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.window = r.Window
	c.refusal, c.refusalDirty = &r, true
	if r.Window == WindowDaily {
		return
	}
	if !c.quotaOK || c.quota.Remaining != 0 {
		c.quota.Remaining, c.quota.AsOf = 0, c.now().UTC()
		c.quotaOK, c.quotaDirty = true, true
	}
}

// exhaustedWindow is the window of the refusal that stopped this run.
func (c *Client) exhaustedWindow() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.window
}

// refusalWatch classifies the 429s of one request and its retries. Its stop is the retry rule's:
// a 429 that is "not today" or "not this month" is handed back at once. A 429 whose body is the
// same on the second retry as on the two attempts before is taken for a quota refusal too.
type refusalWatch struct {
	bodies [][]byte
	same   bool
}

// stop reports a quota refusal: the vendor's quota body, no requests remaining, a Retry-After
// beyond what a run waits for, or the same body three times. It may read the body, and puts it back.
func (w *refusalWatch) stop(resp *http.Response) bool {
	if resp.StatusCode != http.StatusTooManyRequests {
		return false
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(b))
	if _, ok := classify(resp, b, false); ok {
		return true
	}
	b = bytes.TrimSpace(b)
	if len(b) > 0 && len(w.bodies) == 2 && bytes.Equal(w.bodies[0], b) && bytes.Equal(w.bodies[1], b) {
		w.same = true
		return true
	}
	w.bodies = append(w.bodies, b)
	return false
}

// quotaFields are the machine fields of a refusal body; limit and usage may come as numbers or
// numeric strings, and their presence alone marks a quota refusal.
type quotaFields struct {
	Code   string          `json:"code"`
	Window string          `json:"window"`
	Limit  json.RawMessage `json:"limit"`
	Usage  json.RawMessage `json:"usage"`
	Plan   string          `json:"plan"`
}

// classify reads a 429: ok is a quota refusal, with its window and the rule that said so. same is
// the refusalWatch's verdict on a body repeated through the retries.
func classify(resp *http.Response, body []byte, same bool) (Refusal, bool) {
	var f quotaFields
	parsed := json.Unmarshal(body, &f) == nil
	code := strings.ToLower(strings.TrimSpace(f.Code))
	r := Refusal{Code: clipField(code), Plan: clipField(f.Plan), Limit: numField(f.Limit), Usage: numField(f.Usage), Window: WindowMonthly}
	if w := strings.ToLower(strings.TrimSpace(f.Window)); strings.HasPrefix(code, "daily_") || w == "day" || w == "daily" {
		r.Window = WindowDaily
	}
	switch {
	case parsed && (code == quotaCode || code == dailyQuotaCode || strings.HasSuffix(code, quotaSuffix)):
		r.Rule = "code"
	case parsed && present(f.Limit) && present(f.Usage):
		r.Rule = "limit_usage"
	case strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) == "0":
		r.Rule = "remaining_0"
	case httpx.RetryAfterTooLong(resp):
		r.Rule = "retry_after"
	case same:
		r.Rule = "same_body"
	default:
		return Refusal{}, false
	}
	return r, true
}

func present(m json.RawMessage) bool {
	s := strings.TrimSpace(string(m))
	return s != "" && s != "null"
}

// numField is a whole number given as a number or a numeric string; anything else is left out.
func numField(m json.RawMessage) *int64 {
	s := strings.Trim(strings.TrimSpace(string(m)), `"`)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return &n
	}
	return nil
}

// clipField keeps a machine field short and on one line; a code or a plan name is a token.
func clipField(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}

// take is the budget check before one network attempt, retries included: it counts the attempt,
// for the run and for the UTC day, or says why there is none.
func (c *Client) take() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.Reserve >= 0 {
		if q := c.quota; c.quotaOK && q.Current(now) && q.Remaining <= c.Reserve {
			return &budgetError{fmt.Sprintf("%d requests left this %s, at or below the reserve of %d", q.Remaining, windowName(q), c.Reserve)}
		}
		if r := c.refusal; r != nil && r.Window == WindowDaily && r.Today(now) {
			return &budgetError{"the vendor refused at " + r.At.UTC().Format("15:04") + " UTC today: the daily limit is used up; " + DailyReset(now)}
		}
	}
	if d := utcDay(now); c.day != d {
		c.day, c.dayBase, c.dayN, c.daySaved = d, 0, 0, 0
	}
	n := c.attempts.Load()
	if c.MaxRequests > 0 && n >= c.MaxRequests {
		return &budgetError{fmt.Sprintf("%d network requests, the most this run may make", c.MaxRequests)}
	}
	if today := c.dayBase + c.dayN; c.DailyLimit > 0 && today >= c.DailyLimit {
		return &budgetError{fmt.Sprintf("%d requests counted on this machine today (UTC), the daily limit of %d; %s", today, c.DailyLimit, DailyReset(now))}
	}
	c.attempts.Add(1)
	c.dayN++
	return nil
}

func windowName(q Quota) string {
	if q.Window != "" {
		return q.Window
	}
	return "month"
}

// Attempts is every network attempt this client made, retries included: what the budget counts.
func (c *Client) Attempts() int64 { return c.attempts.Load() }

// countMiss records one route an estimate would ask for, each key once.
func (c *Client) countMiss(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.would == nil {
		c.would = map[string]bool{}
	}
	c.would[key] = true
}

// WouldRequest is how many distinct routes an estimate found missing from the cache.
func (c *Client) WouldRequest() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.would)
}

// pace is DefaultPace unless EULERPOOL_PACE_MS names another gap in milliseconds.
func pace() time.Duration {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(PaceEnv))); err == nil && v >= 0 {
		return time.Duration(v) * time.Millisecond
	}
	return DefaultPace
}

// ProbeQuota spends one request on a small route (the latest ECB key rate), past the cache, to read
// the quota headers now.
func (c *Client) ProbeQuota(ctx context.Context) error {
	_, err := c.get(WithRefresh(ctx), "ecb/key-rates", url.Values{"limit": {"1"}}, 0)
	return err
}
