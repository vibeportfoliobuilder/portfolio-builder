// stopwhen_test.go - a refusal named by StopWhen is handed back at once, another 429 keeps its
// retries, and BeforeAttempt sees every attempt and can end the call before one is sent.
package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// refuser answers 429 to the first `refusals` requests (with the given header), then 200.
func refuser(t *testing.T, refusals int32, header, value string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) <= refusals {
			if header != "" {
				w.Header().Set(header, value)
			}
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func get(srv *httptest.Server) func() (*http.Request, error) {
	return func() (*http.Request, error) { return http.NewRequest(http.MethodGet, srv.URL, nil) }
}

func TestStopWhenHandsBackAQuotaRefusalAtOnce(t *testing.T) {
	srv, n := refuser(t, 10, "X-RateLimit-Remaining", "0")
	stop := StopWhen(func(r *http.Response) bool { return r.Header.Get("X-RateLimit-Remaining") == "0" })
	resp, attempts, err := Do(context.Background(), srv.Client(), nil, []time.Duration{time.Millisecond, time.Millisecond}, get(srv), stop)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || attempts != 1 || n.Load() != 1 {
		t.Errorf("status %d after %d attempts, %d requests; want one 429 and no retry", resp.StatusCode, attempts, n.Load())
	}
}

func TestAPerSecondRefusalIsStillRetried(t *testing.T) {
	srv, n := refuser(t, 1, "X-RateLimit-Remaining", "12")
	stop := StopWhen(func(r *http.Response) bool { return r.Header.Get("X-RateLimit-Remaining") == "0" })
	var seen atomic.Int32
	before := BeforeAttempt(func() error { seen.Add(1); return nil })
	resp, attempts, err := Do(context.Background(), srv.Client(), nil, []time.Duration{time.Millisecond, time.Millisecond}, get(srv), stop, before)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || attempts != 2 || n.Load() != 2 || seen.Load() != 2 {
		t.Errorf("status %d after %d attempts, %d requests, %d seen; want 200 on the retry, both attempts seen", resp.StatusCode, attempts, n.Load(), seen.Load())
	}
}

func TestBeforeAttemptCanEndTheCallBeforeARetry(t *testing.T) {
	srv, n := refuser(t, 10, "", "")
	budget := errors.New("budget")
	var left atomic.Int32
	left.Store(1)
	before := BeforeAttempt(func() error {
		if left.Add(-1) < 0 {
			return budget
		}
		return nil
	})
	_, _, err := Do(context.Background(), srv.Client(), nil, []time.Duration{time.Millisecond, time.Millisecond}, get(srv), before)
	if !errors.Is(err, budget) || n.Load() != 1 {
		t.Errorf("err %v after %d requests; want the budget error after one", err, n.Load())
	}
}

func TestRetryAfterTooLong(t *testing.T) {
	for v, want := range map[string]bool{"": false, "5": false, "3600": true, "soon": false} {
		resp := &http.Response{Header: http.Header{}}
		if v != "" {
			resp.Header.Set("Retry-After", v)
		}
		if got := RetryAfterTooLong(resp); got != want {
			t.Errorf("Retry-After %q: %v, want %v", v, got, want)
		}
	}
}
