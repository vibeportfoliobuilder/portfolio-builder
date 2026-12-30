package pbcli

// portfolio_order_test.go - the same command on the same data prints the same bytes every time: a Go
// map gives its keys in a random order, so every printed row and every float sum needs a sorted one.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortfolioCheckPrintsTheSameEveryTime(t *testing.T) {
	data := t.TempDir()
	mix := filepath.Join(data, "mix.yaml")
	writeFile(t, mix, `lines:
  - {ticker: TAAA, kind: stock, weight_pct: 20, yield_pct: 3.1, dividend_currency: XTS, trading_currency: XTS}
  - {ticker: TBBB, kind: stock, weight_pct: 20, yield_pct: 4.7, dividend_currency: EUR, trading_currency: EUR}
  - {ticker: TCCC, kind: stock, weight_pct: 20, yield_pct: 2.9, dividend_currency: USD, trading_currency: USD}
  - {ticker: TDDD, kind: stock, weight_pct: 20, yield_pct: 5.3, dividend_currency: GBP, trading_currency: GBP}
  - {ticker: TEEE, kind: etf_dist, weight_pct: 20, yield_pct: 3.7, dividend_currency: CAD, trading_currency: CAD}
`)
	args := []string{"portfolio", "check", mix, "--md", "--out", os.DevNull}
	first := run(t, data, args...)
	var at []int
	for _, c := range []string{"CAD", "EUR", "GBP", "USD", "XTS"} {
		at = append(at, strings.Index(first, "\n| "+c+" | "))
	}
	for i, p := range at {
		if p < 0 || i > 0 && p < at[i-1] {
			t.Fatalf("income currencies are not in alphabetical order (%v):\n%s", at, first)
		}
	}
	for i := range 50 {
		if again := run(t, data, args...); again != first {
			t.Fatalf("run %d differs:\n%s\nfirst:\n%s", i+2, again, first)
		}
	}
}

// Names only a table holds come in one order.
func TestFileLabelsKeepOneOrder(t *testing.T) {
	md := "## Summary\n| Ticker | Result |\n|---|---|\n| TDDD | CONSISTENT |\n| TBBB | CONSISTENT |\n| TCCC | CONSISTENT |\n| TAAA | CONSISTENT |\n"
	tick := map[string]bool{"TAAA": true, "TBBB": true, "TCCC": true, "TDDD": true}
	for range 50 {
		if _, order := fileLabels("moat", md, tick); strings.Join(order, ",") != "TAAA,TBBB,TCCC,TDDD" {
			t.Fatalf("order %v", order)
		}
	}
}
