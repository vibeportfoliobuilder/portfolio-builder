package rules

// runsizes_test.go - the run's process sizes are strategy keys: unset is today's value (never a
// skipped rule, so never under strategy_unset), set is the investor's, and a misspelled one is an error.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

func TestUnsetRunSizesAreTodaysValues(t *testing.T) {
	var s pack.Strategy
	if s.ScreenStocksN() != 100 || s.ScreenFundsN() != 30 || s.ScreenDeepStocksN() != -1 || s.ScreenDeepFundsN() != -1 || s.PeersPerSector() != 0 {
		t.Errorf("defaults %d %d %d %d %d", s.ScreenStocksN(), s.ScreenFundsN(), s.ScreenDeepStocksN(), s.ScreenDeepFundsN(), s.PeersPerSector())
	}
	if lo, hi := func() (int, int) { r := s.WatchlistStocksRange(); return r.Bounds() }(); lo != 25 || hi != 35 {
		t.Errorf("watchlist_stocks %d-%d", lo, hi)
	}
	if r := s.FinalNamesRange(); r.String() != "10-15" {
		t.Errorf("final_names %s", r.String())
	}
	if r := s.WatchlistFundsRange(); r.String() != "not bounded" {
		t.Errorf("watchlist_funds %s", r.String())
	}
	if s.TwoStage() {
		t.Error("an empty strategy is a two-stage screen")
	}
	for _, k := range s.Unset() {
		if strings.HasPrefix(k, "screen_") || strings.HasPrefix(k, "watchlist_") || k == "final_names" {
			t.Errorf("%s is listed as a skipped rule", k)
		}
	}
	rs := s.RunSizes()
	if len(rs) != 8 || rs["screen_stocks"].Value != 100 || rs["screen_stocks"].Set || rs["watchlist_stocks"].Value != "25-35" || !strings.Contains(rs["final_names"].Note, "today's value") {
		t.Errorf("run sizes %+v", rs)
	}
}

func TestRunSizesLoadFromTheStrategyFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "profile"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "screen_stocks: 400\nscreen_funds: 60\nscreen_deep_stocks: 120\nscreen_deep_funds: 20\nscreen_deep_peers_per_sector: 3\n" +
		"watchlist_stocks: {min: 45, max: 55}\nwatchlist_funds: {max: 8}\nfinal_names: {min: 12, max: 20}\n"
	if err := os.WriteFile(filepath.Join(dir, pack.StrategyFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := pack.LoadStrategy(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.ScreenStocksN() != 400 || s.ScreenFundsN() != 60 || s.ScreenDeepStocksN() != 120 || s.ScreenDeepFundsN() != 20 || s.PeersPerSector() != 3 || !s.TwoStage() {
		t.Errorf("%+v", s)
	}
	if r := s.WatchlistStocksRange(); r.String() != "45-55" {
		t.Errorf("watchlist_stocks %s", r.String())
	}
	if r := s.WatchlistFundsRange(); r.String() != "at most 8" {
		t.Errorf("watchlist_funds %s", r.String())
	}
	if rs := s.RunSizes(); !rs["final_names"].Set || rs["final_names"].Value != "12-20" || rs["final_names"].Note != "" {
		t.Errorf("final_names %+v", rs["final_names"])
	}
	if err := os.WriteFile(filepath.Join(dir, pack.StrategyFile), []byte("watchlist_stocks: {min: 45, most: 55}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := pack.LoadStrategy(dir); err == nil || !strings.Contains(err.Error(), "most") {
		t.Errorf("a misspelled range side: %v", err)
	}
	if slices.Contains(pack.Strategy{}.Unset(), "screen_stocks") {
		t.Error("screen_stocks under strategy_unset")
	}
}
