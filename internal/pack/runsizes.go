package pack

// runsizes.go - the run's process sizes as strategy keys: how many rows the screen drafts, how many
// get vendor data, how many names each gate takes. Unlike every other key, unset is not a skipped
// rule: it is today's value (DefaultRunSizes), and pb packs says which values are defaults.

import "fmt"

// SizeRange is a gate's {min, max}; an unset side is unbounded.
type SizeRange struct {
	Min *int `yaml:"min,omitempty" json:"min,omitempty"`
	Max *int `yaml:"max,omitempty" json:"max,omitempty"`
}

// Bounds are the range's sides, 0 for an unbounded one.
func (r *SizeRange) Bounds() (lo, hi int) {
	if r == nil {
		return 0, 0
	}
	if r.Min != nil {
		lo = *r.Min
	}
	if r.Max != nil {
		hi = *r.Max
	}
	return lo, hi
}

// String is "25-35", "at least 25", "at most 35" or "not bounded".
func (r *SizeRange) String() string {
	lo, hi := r.Bounds()
	switch {
	case lo > 0 && hi > 0:
		return fmt.Sprintf("%d-%d", lo, hi)
	case lo > 0:
		return fmt.Sprintf("at least %d", lo)
	case hi > 0:
		return fmt.Sprintf("at most %d", hi)
	}
	return "not bounded"
}

func ip(n int) *int { return &n }

// The values the run used before these keys existed; an unset key keeps them.
var (
	DefaultScreenStocks    = 100
	DefaultScreenFunds     = 30
	DefaultWatchlistStocks = SizeRange{Min: ip(25), Max: ip(35)}
	DefaultFinalNames      = SizeRange{Min: ip(10), Max: ip(15)}
)

// runSizeKeys are the process-size keys, in file order.
var runSizeKeys = []string{"screen_stocks", "screen_funds", "screen_deep_stocks", "screen_deep_funds",
	"screen_deep_peers_per_sector", "watchlist_stocks", "watchlist_funds", "final_names"}

func isRunSize(key string) bool {
	for _, k := range runSizeKeys {
		if k == key {
			return true
		}
	}
	return false
}

func intOr(p *int, def int) int {
	if p != nil {
		return *p
	}
	return def
}

// ScreenStocksN is the stage-1 draft size for stocks (unset: 100).
func (s Strategy) ScreenStocksN() int { return intOr(s.ScreenStocks, DefaultScreenStocks) }

// ScreenFundsN is the stage-1 draft size for funds (unset: 30).
func (s Strategy) ScreenFundsN() int { return intOr(s.ScreenFunds, DefaultScreenFunds) }

// ScreenDeepStocksN is how many stock rows go on to stage 2; -1 (unset) is every drafted row.
func (s Strategy) ScreenDeepStocksN() int { return intOr(s.ScreenDeepStocks, -1) }

// ScreenDeepFundsN is how many fund rows go on to stage 2; -1 (unset) is every drafted row.
func (s Strategy) ScreenDeepFundsN() int { return intOr(s.ScreenDeepFunds, -1) }

// PeersPerSector is the per-sector room pb screen deep keeps for peers (unset: none).
func (s Strategy) PeersPerSector() int { return intOr(s.ScreenDeepPeersPerSector, 0) }

// WatchlistStocksRange is gate 1's stock count (unset: 25-35).
func (s Strategy) WatchlistStocksRange() SizeRange {
	if s.WatchlistStocks != nil {
		return *s.WatchlistStocks
	}
	return DefaultWatchlistStocks
}

// WatchlistFundsRange is gate 1's fund count (unset: not bounded).
func (s Strategy) WatchlistFundsRange() SizeRange {
	if s.WatchlistFunds != nil {
		return *s.WatchlistFunds
	}
	return SizeRange{}
}

// FinalNamesRange is gate 2's name count (unset: 10-15).
func (s Strategy) FinalNamesRange() SizeRange {
	if s.FinalNames != nil {
		return *s.FinalNames
	}
	return DefaultFinalNames
}

// RunSize is one process-size key as pb packs prints it.
type RunSize struct {
	Value any    `json:"value"`
	Set   bool   `json:"set"`
	Note  string `json:"note,omitempty"`
}

// RunSizeDefaultNote is what an unset process-size key says.
const RunSizeDefaultNote = "not set in your strategy: today's value, not a skipped rule"

// RunSizes is every process-size key with the value a run uses and whether the strategy set it.
func (s Strategy) RunSizes() map[string]RunSize {
	one := func(p *int, v any) RunSize {
		if p != nil {
			return RunSize{Value: *p, Set: true}
		}
		return RunSize{Value: v, Note: RunSizeDefaultNote}
	}
	rng := func(p *SizeRange, def SizeRange) RunSize {
		if p != nil {
			return RunSize{Value: p.String(), Set: true}
		}
		return RunSize{Value: def.String(), Note: RunSizeDefaultNote}
	}
	return map[string]RunSize{
		"screen_stocks":                one(s.ScreenStocks, DefaultScreenStocks),
		"screen_funds":                 one(s.ScreenFunds, DefaultScreenFunds),
		"screen_deep_stocks":           one(s.ScreenDeepStocks, "every drafted row (one stage)"),
		"screen_deep_funds":            one(s.ScreenDeepFunds, "every drafted row (one stage)"),
		"screen_deep_peers_per_sector": one(s.ScreenDeepPeersPerSector, "none kept"),
		"watchlist_stocks":             rng(s.WatchlistStocks, DefaultWatchlistStocks),
		"watchlist_funds":              rng(s.WatchlistFunds, SizeRange{}),
		"final_names":                  rng(s.FinalNames, DefaultFinalNames),
	}
}

// TwoStage reports a strategy that cuts the screen before vendor data (a screen_deep_* key set).
func (s Strategy) TwoStage() bool { return s.ScreenDeepStocks != nil || s.ScreenDeepFunds != nil }
