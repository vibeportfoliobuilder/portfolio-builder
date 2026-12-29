package eulerpool

// addon_test.go - a route the plan lacks is a data gap, never the end of a dossier.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAMissingAddonIsAGapNotAStop(t *testing.T) {
	c := newVendorClient(t, &vendor{okFor: 1 << 30})
	inner := c.Base
	refused := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "price-target") || strings.Contains(r.URL.Path, "estimates") {
			refused++
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"addon_required","addon":"analyst_estimates"}`))
			return
		}
		http.Redirect(w, r, strings.TrimSuffix(inner, "/api/1/")+r.URL.RequestURI(), http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	c.Base = srv.URL + "/api/1/"
	d, err := c.Fetch(context.Background(), "ZZ0000000001")
	if err != nil || d == nil {
		t.Fatalf("Fetch = %v, %v; want a dossier", d, err)
	}
	if refused != 1 || !strings.Contains(strings.Join(d.DataGaps, "\n"), "needs the analyst estimates add-on") {
		t.Errorf("%d refused requests, gaps %q", refused, d.DataGaps)
	}
	if _, err := c.PriceTarget(context.Background(), "ZZ0000000001"); !errors.Is(err, ErrAddonRequired) || errors.Is(err, ErrUnauthorized) {
		t.Errorf("price target: %v", err)
	}
}
