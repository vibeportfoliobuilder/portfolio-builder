package pbcli

// macrocountries_test.go - pb ep macro --watchlist asks for both the watchlist's country and the
// dossier's: an ADR's dossier says US (its listing), but its home country's macro still matters.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWatchCountriesKeepsTheWatchlistsAndTheDossiers(t *testing.T) {
	data := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(data, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Made-up names: a receipt of a Taiwanese issuer the vendor files under US, a company whose
	// dossier names another country than its watchlist row, and a plain US stock with no dossier.
	write("watchlist.yaml", `as_of: "2026-12-01"
source: test
items:
  - {ticker: TWRX, kind: stock, issue_type: ADR, country: TW}
  - {ticker: MOVD, kind: stock, country: us}
  - {ticker: PLNU, kind: stock, country: US}
`)
	write("stocks/TWRX/financial_data.yaml", "identity:\n  country: US\n")
	write("stocks/MOVD/financial_data.yaml", "identity:\n  country: PE\n")
	e := &env{data: data, now: time.Now}
	cs, err := e.watchCountries([]string{"DE"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cs, ","); got != "DE,TW,US,PE" {
		t.Errorf("countries %s, want DE,TW,US,PE (watchlist first, each once, order kept)", got)
	}
}
