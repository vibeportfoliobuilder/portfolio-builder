package livetool

// news_ratelimit_test.go - a 429 from Eulerpool reaches the agent as an error, never as "no news"
// and never as an empty ledger.

import (
	"errors"
	"net/http"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

func TestAnEulerpoolRateLimitIsAnErrorNotEmptyNews(t *testing.T) {
	dir := t.TempDir()
	n := NewNewsroom(nil, "", "NETW", dir, day("2026-11-06")).WithEulerpool(stubEulerpool(t, http.StatusTooManyRequests))
	out, err := n.Search(t.Context(), NewsArgs{})
	if err == nil || !errors.Is(err, eulerpool.ErrRateLimited) {
		t.Fatalf("want a rate-limit error, got %q, %v", out, err)
	}
	if l, err := ReadNewsLedger(dir); err == nil && len(l.Items) > 0 {
		t.Errorf("the ledger has %d rows", len(l.Items))
	}
}
