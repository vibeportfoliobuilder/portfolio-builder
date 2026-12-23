package pbcli

// portfoliokind_test.go - pb portfolio check takes fund or stock from the data (watchlist kind,
// data/etfs vs data/stocks), not from the word the mix uses; --out /dev/null writes nothing.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
)

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPortfolioCheckReadsTheKindFromTheData(t *testing.T) {
	data := t.TempDir()
	// TFND has only a fund folder; TWAT is a fund on the watchlist; TSTK has only a stock folder.
	writeFile(t, filepath.Join(data, "etfs", "TFND", "broker.yaml"), "instrument: {symbol: TFND, currency: XTS}\nfund: {isin: XX0000000001, distribution_policy: Distributing, yield_pct: 3, dividend_currency: XTS}\n")
	writeFile(t, filepath.Join(data, "etfs", "TACC", "broker.yaml"), "instrument: {symbol: TACC, currency: XTS}\nfund: {isin: XX0000000002, distribution_policy: Accumulating}\n")
	writeFile(t, filepath.Join(data, "stocks", "TSTK", "derived.yaml"), "ticker: TSTK\nyield_pct: 4\ncountry: ZZ\ndividend_currency: XTS\n")
	writeFile(t, filepath.Join(data, "watchlist.yaml"), "items:\n  - {ticker: TWAT, kind: etf, currency: XTS}\n")
	mix := filepath.Join(data, "mix.yaml")
	writeFile(t, mix, `lines:
  - {ticker: TFND, kind: stock, weight_pct: 20}
  - {ticker: TACC, kind: etf, weight_pct: 20}
  - {ticker: TWAT, weight_pct: 20, yield_pct: 2}
  - {ticker: TSTK, kind: etf_dist, weight_pct: 20}
  - {ticker: TNON, kind: fund, weight_pct: 10, yield_pct: 1}
  - {ticker: TUNK, weight_pct: 10, yield_pct: 1}
`)
	var r rules.Report
	if err := json.Unmarshal([]byte(run(t, data, "portfolio", "check", mix, "--out", os.DevNull)), &r); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"TFND": rules.KindETFDist, "TACC": rules.KindETFAcc, "TWAT": rules.KindETFDist, "TSTK": rules.KindStock, "TNON": rules.KindETFDist, "TUNK": rules.KindStock}
	notes := map[string]string{}
	for _, l := range r.Lines {
		if l.Kind != want[l.Ticker] {
			t.Errorf("%s: kind %q, want %q", l.Ticker, l.Kind, want[l.Ticker])
		}
		notes[l.Ticker] = strings.Join(l.Notes, "; ")
	}
	for tk, frag := range map[string]string{"TFND": "only data/etfs/TFND holds it: checked as a fund", "TSTK": "checked as a stock", "TUNK": "no watchlist entry or data folder decides"} {
		if !strings.Contains(notes[tk], frag) {
			t.Errorf("%s notes %q, want %q", tk, notes[tk], frag)
		}
	}
	if notes["TACC"] != "" && strings.Contains(notes["TACC"], "checked as") {
		t.Errorf("TACC: a fund stated as etf needs no note: %q", notes["TACC"])
	}
	if r.ETFPct != 70 {
		t.Errorf("ETF share %v, want 70", r.ETFPct)
	}
	// --out /dev/null: nothing beside the mix.
	if _, err := os.Stat(filepath.Join(data, "check_mix.yaml")); err == nil {
		t.Error("--out /dev/null still wrote check_mix.yaml")
	}
	ents, _ := os.ReadDir(data)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
}
