package eulerpool

// ohlcv_test.go - a request carries its own query, whatever key the cache holds its body under.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOHLCVAsksForItsWindow(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClientWithKey(fakeKey)
	c.Base, c.Pacer, c.Reserve = srv.URL+"/", nil, -1
	_, _ = c.OHLCV(context.Background(), "ZZ0000000001", time.Unix(1000, 0), time.Unix(2000, 0))
	if query != "from=1000&resolution=D&to=2000" {
		t.Errorf("asked with %q", query)
	}
}
