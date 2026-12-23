package pack

// eulerpool.go - data/config.yaml's eulerpool block: how much of the Eulerpool quota a run keeps
// back, the daily limit counted on this machine, and how long cached answers last. Every key is
// optional; pb's flags beat the environment, which beats this block.

import "fmt"

// EulerpoolConfig is the eulerpool block of data/config.yaml.
type EulerpoolConfig struct {
	// Reserve stops a run once the vendor's remaining count is at or below it (unset: 50; 0 spends
	// to the last request; -1 turns the check off).
	Reserve *int `yaml:"reserve,omitempty" json:"reserve,omitempty"`
	// DailyLimit refuses a request once this machine counted that many today, UTC (unset or 0: no cap).
	DailyLimit *int `yaml:"daily_limit,omitempty" json:"daily_limit,omitempty"`
	// Cache sets how long a cached answer lasts.
	Cache EulerpoolCache `yaml:"cache,omitempty" json:"cache,omitzero"`
}

// EulerpoolCache are the cache lifetimes; unset keeps pb's defaults (12 hours, 7 days, 30 days).
type EulerpoolCache struct {
	// QuoteHours is the lifetime of ohlcv, etf/quotes and the overview.
	QuoteHours *int `yaml:"quote_hours,omitempty" json:"quote_hours,omitempty"`
	// FundamentDays is the lifetime of statements, dividends, the profile, estimates and holdings.
	FundamentDays *int `yaml:"fundament_days,omitempty" json:"fundament_days,omitempty"`
	// MaxAgeDays is when the disk cache prunes a body, whatever its route.
	MaxAgeDays *int `yaml:"max_age_days,omitempty" json:"max_age_days,omitempty"`
}

func (c EulerpoolConfig) check() error {
	bad := func(key string, v *int, min int) error {
		if v != nil && *v < min {
			return fmt.Errorf("data/config.yaml: eulerpool.%s is %d; it must be %d or more", key, *v, min)
		}
		return nil
	}
	for _, e := range []error{
		bad("reserve", c.Reserve, -1),
		bad("daily_limit", c.DailyLimit, 0),
		bad("cache.quote_hours", c.Cache.QuoteHours, 1),
		bad("cache.fundament_days", c.Cache.FundamentDays, 1),
		bad("cache.max_age_days", c.Cache.MaxAgeDays, 1),
	} {
		if e != nil {
			return e
		}
	}
	return nil
}
