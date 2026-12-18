package eulerpool

// quota.go - living on a monthly request quota: a 429 is classified (a moment's rate limit or the
// month's quota used up), the quota headers are read and kept between runs, and a run can be capped
// (--max-requests, --reserve) or priced before it spends anything (--estimate).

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
	// ErrBudget is the run's own cap (--max-requests, --reserve), handled like ErrQuotaExhausted.
	ErrBudget = errors.New("eulerpool: request budget reached")
	// ErrEstimated is a cache miss in estimate mode: counted, not asked.
	ErrEstimated = errors.New("eulerpool: not asked (estimate)")
)

// quotaCode is the machine field of the vendor's quota refusal; its prose is never matched.
const quotaCode = "monthly_quota_exceeded"

// LimitError is a 429, as a rate limit or as the month's quota; it wraps the StatusError.
type LimitError struct {
	Quota bool
	Err   *StatusError
}

func (e *LimitError) Error() string {
	head := ErrRateLimited.Error()
	if e.Quota {
		head = ErrQuotaExhausted.Error()
	}
	return head + ": " + e.Err.Path + ": " + httpx.Snippet(e.Err.Body)
}

func (e *LimitError) Unwrap() error { return e.Err }

// Is matches ErrRateLimited always and ErrQuotaExhausted for a quota refusal.
func (e *LimitError) Is(target error) bool {
	return target == ErrRateLimited || (e.Quota && target == ErrQuotaExhausted)
}

// Limited reports an error that is a plan limit rather than a fault: a 429 or the run's budget.
// The data such an error cut short is kept as it was.
func Limited(err error) bool {
	return errors.Is(err, ErrRateLimited) || errors.Is(err, ErrBudget)
}

// LimitHeadline is the short reason for a Limited error, without the route: the rate limit, the
// used-up quota, or the budget with what reached it.
func LimitHeadline(err error) string {
	switch {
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

// QuotaFile is the file under DefaultCacheDir that keeps the last known quota: numbers and times
// only, never the key or an account id.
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

// LoadQuota reads a quota file; ok is false when there is none or it does not parse.
func LoadQuota(path string) (Quota, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Quota{}, false
	}
	var q Quota
	if json.Unmarshal(b, &q) != nil || q.AsOf.IsZero() {
		return Quota{}, false
	}
	return q, true
}

// SaveQuota writes a quota file, two-space JSON.
func SaveQuota(path string, q Quota) error {
	b, err := json.MarshalIndent(q, "", "  ")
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

// SaveQuota writes the quota to QuotaPath when this run learnt something new.
func (c *Client) SaveQuota() error {
	c.mu.Lock()
	q, dirty := c.quota, c.quotaDirty
	c.quotaDirty = false
	c.mu.Unlock()
	if !dirty || c.QuotaPath == "" {
		return nil
	}
	return SaveQuota(c.QuotaPath, q)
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

// exhaust records that the month's quota is used up: no request is sent again in this run, and the
// kept count says 0 left until its reset.
func (c *Client) exhaust() {
	c.exhausted.Store(true)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.quotaOK || c.quota.Remaining != 0 {
		c.quota.Remaining, c.quota.AsOf = 0, c.now().UTC()
		c.quotaOK, c.quotaDirty = true, true
	}
}

// quotaRefusal reports a 429 that is "not this month": the vendor's quota code, no requests
// remaining, or a Retry-After beyond what a run waits for. It may read the body, and puts it back.
func quotaRefusal(resp *http.Response) bool {
	if resp.StatusCode != http.StatusTooManyRequests {
		return false
	}
	if strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) == "0" || httpx.RetryAfterTooLong(resp) {
		return true
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(b))
	return quotaBody(b)
}

// quotaBody reports the vendor's quota refusal by its machine field.
func quotaBody(b []byte) bool {
	var v struct {
		Code string `json:"code"`
	}
	return json.Unmarshal(b, &v) == nil && v.Code == quotaCode
}

// take is the budget check before one network attempt, retries included: it counts the attempt or
// says why there is none.
func (c *Client) take() error {
	if q, ok := c.Quota(); ok && c.Reserve >= 0 && q.Current(c.now()) && q.Remaining <= c.Reserve {
		return &budgetError{fmt.Sprintf("%d requests left this %s, at or below the reserve of %d", q.Remaining, windowName(q), c.Reserve)}
	}
	for {
		n := c.attempts.Load()
		if c.MaxRequests > 0 && n >= c.MaxRequests {
			return &budgetError{fmt.Sprintf("%d network requests, the most this run may make", c.MaxRequests)}
		}
		if c.attempts.CompareAndSwap(n, n+1) {
			return nil
		}
	}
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
	_, err := c.get(ctx, "ecb/key-rates", url.Values{"limit": {"1"}}, 0)
	return err
}
