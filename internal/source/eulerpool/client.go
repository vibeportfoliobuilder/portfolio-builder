package eulerpool

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/httpx"
)

// Host is the only origin this package talks to.
const Host = "api.eulerpool.com"

// DefaultBase is the API root; a variable so a test can point it at httptest.
var DefaultBase = "https://" + Host + "/api/1/"

// KeyEnv names the credential. It travels in the Authorization header, never a URL.
const KeyEnv = "EULERPOOL_API_KEY"

// DefaultPace is the gap between requests: the Free plan allows 5 a second (changelog 2025-01-30),
// so 220 ms keeps four workers under it. PaceEnv overrides it.
const DefaultPace = 220 * time.Millisecond

// PaceEnv names an override of DefaultPace in milliseconds.
const PaceEnv = "EULERPOOL_PACE_MS"

// TTLs per kind of route: how old a cached body may be and still answer.
const (
	TTLQuote     = 12 * time.Hour
	TTLNews      = 6 * time.Hour
	TTLFundament = 7 * 24 * time.Hour
	TTLMacro     = 12 * time.Hour
)

var (
	// ErrNoKey means KeyEnv is unset.
	ErrNoKey = errors.New("eulerpool: no API key (set " + KeyEnv + ")")
	// ErrUnauthorized is a 401 or 403: the key was refused or the tier does not cover the route.
	ErrUnauthorized = errors.New("eulerpool: the API key was refused")
	// ErrNotFound is a 404: the vendor has no such security or no such dataset for it.
	ErrNotFound = errors.New("eulerpool: not found")
)

// StatusError is any other refusal, carried with a clip of its body.
type StatusError = httpx.StatusError

// Client holds the transport, pacer, optional cache and key; safe for concurrent use.
type Client struct {
	HTTP    *http.Client
	Pacer   *httpx.Pacer
	Cache   Cache
	Now     func() time.Time
	Backoff []time.Duration
	Base    string

	// MaxRequests caps the network attempts of this client, retries included (0: no cap).
	MaxRequests int64
	// Reserve stops the client once the last known remaining quota is at or below it (negative: off).
	Reserve int
	// Estimate answers cache hits as usual and counts each miss instead of asking (ErrEstimated).
	Estimate bool
	// QuotaPath is where SaveQuota keeps the last known quota ("": not kept).
	QuotaPath string

	key       string
	requests  atomic.Int64
	attempts  atomic.Int64
	exhausted atomic.Bool

	mu         sync.Mutex
	quota      Quota
	quotaOK    bool
	quotaDirty bool
	would      map[string]bool
}

// NewClient builds a client with the key from the environment and no cache.
func NewClient() (*Client, error) {
	key := strings.TrimSpace(os.Getenv(KeyEnv))
	if key == "" {
		return nil, ErrNoKey
	}
	return &Client{HTTP: &http.Client{Timeout: 90 * time.Second}, Pacer: httpx.NewPacer(pace()), key: key}, nil
}

// NewClientWithKey builds a client around an explicit key; tests use it.
func NewClientWithKey(key string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 90 * time.Second}, Pacer: httpx.NewPacer(pace()), key: key}
}

// Requests is how many requests reached the network (cache hits excluded).
func (c *Client) Requests() int64 { return c.requests.Load() }

func (c *Client) base() string { return cmp.Or(c.Base, DefaultBase) }

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// cacheKey is the route and its sorted query; it never contains the credential.
func cacheKey(path string, q url.Values) string {
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

// get fetches one route relative to the base, serving from the cache when fresh within ttl.
func (c *Client) get(ctx context.Context, path string, q url.Values, ttl time.Duration) ([]byte, error) {
	key := cacheKey(path, q)
	if c.Cache != nil {
		if b, at, ok := c.Cache.Get(key); ok && c.now().Sub(at) < ttl {
			if string(b) == notFoundMarker {
				return nil, fmt.Errorf("%w: %s", ErrNotFound, path)
			}
			return b, nil
		}
	}
	if c.Estimate {
		c.countMiss(key)
		return nil, fmt.Errorf("%w: %s", ErrEstimated, path)
	}
	if c.exhausted.Load() {
		// Every refused call counts at the vendor, so after the first quota 429 nothing is asked.
		return nil, &LimitError{Quota: true, Err: &StatusError{Source: "eulerpool", Status: http.StatusTooManyRequests, Path: path,
			Body: "not asked: the monthly quota ran out earlier in this run"}}
	}
	u := c.base() + key
	build := func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.key)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", httpx.UserAgent)
		return req, nil
	}
	// The budget is checked before every attempt; its refusal is returned as itself, not as text.
	var budget error
	if err := c.take(); err != nil {
		return nil, err
	}
	first := true
	gate := httpx.BeforeAttempt(func() error {
		if first {
			first = false // counted by the take above
			return nil
		}
		budget = c.take()
		return budget
	})
	c.requests.Add(1)
	raw, err := httpx.Exchange(ctx, c.HTTP, c.Pacer, c.Backoff, "eulerpool", path, 64<<20, build, func(resp *http.Response, raw []byte) ([]byte, error) {
		c.observe(resp.Header)
		switch resp.StatusCode {
		case http.StatusOK:
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, fmt.Errorf("%w: %s: http %d", ErrUnauthorized, path, resp.StatusCode)
		case http.StatusNotFound:
			if c.Cache != nil {
				_ = c.Cache.Put(key, []byte(notFoundMarker), c.now())
			}
			return nil, fmt.Errorf("%w: %s", ErrNotFound, path)
		case http.StatusTooManyRequests:
			se := &StatusError{Source: "eulerpool", Status: resp.StatusCode, Path: path, Body: string(raw)}
			if quotaBody(raw) || strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) == "0" || httpx.RetryAfterTooLong(resp) {
				c.exhaust()
				return nil, &LimitError{Quota: true, Err: se}
			}
			return nil, &LimitError{Err: se}
		default:
			return nil, &StatusError{Source: "eulerpool", Status: resp.StatusCode, Path: path, Body: string(raw)}
		}
		if c.Cache != nil {
			// A failed cache write costs a re-download, not the answer.
			_ = c.Cache.Put(key, raw, c.now())
		}
		return raw, nil
	}, gate, httpx.StopWhen(quotaRefusal))
	if budget != nil {
		return nil, budget
	}
	return raw, err
}

// notFoundMarker is what the cache holds for a 404, so an absent dataset is not re-asked within its TTL.
const notFoundMarker = "eulerpool:404"

// seg escapes one path segment (an ISIN, a ticker such as VOW3.DE).
func seg(s string) string { return url.PathEscape(strings.TrimSpace(s)) }
