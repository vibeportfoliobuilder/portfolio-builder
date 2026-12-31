package pack_test

// figures_test.go - what an order costs, what a country withholds, and what a wrong pack or settings
// file says. The packs are written here; every figure is made up.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

const country = `code: ZZ
name: Testland
currency: xts
inflation_pct: 3
withholding: {US: 30, GB: 0, DE: 26}
reit_withholding: {GB: 20, US: 25}
transaction_tax: {market: home, rate_pct: 0.5, cap: 40, exempt_up_to: 100}
`

const broker = `name: Test Broker
fx_cost_pct: 0.3
withholding_overrides: {US: 15}
reit_withholding: {US: 27}
markets:
  flat: {currency: EUR, fixed: 2, pct_fee: 0.1}
  bounded: {currency: USD, pct_fee: 0.1, min: 1, max: 5}
  taxed: {currency: GBP, fixed: 1, tax_pct: 0.5}
  named: {currency: GBP, tax_pct: 1, tax_label: stamp duty}
  shut: {currency: NOK, offered: false}
  open: {offered: true}
`

// packs writes files (path: body) into a data folder.
func packs(t *testing.T, files map[string]string) string {
	t.Helper()
	d := t.TempDir()
	for p, body := range files {
		p = filepath.Join(d, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func with(over map[string]string) map[string]string {
	fs := map[string]string{"config.yaml": "country: Mine\nbroker: ' MINE '\n", "packs/country/mine.yaml": country, "packs/broker/mine.yaml": broker}
	for k, v := range over {
		fs[k] = v
	}
	return fs
}

func TestWhatAnOrderCosts(t *testing.T) {
	s, err := pack.Load(packs(t, with(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if s.Broker.Key != "mine" || s.Language != "en" {
		t.Errorf("key %q, language %q", s.Broker.Key, s.Language)
	}
	for _, tc := range []struct {
		market string
		amount float64
		want   string
	}{
		{"flat", 1000, "true 3 commission 3"},
		{"bounded", 500, "true 1 commission 1"},
		{"bounded", 3000, "true 3 commission 3"},
		{"bounded", 9000, "true 5 commission 5"},
		{"taxed", 1000, "true 6 commission 1 transaction tax 0.5% 5"},
		{"named", 1000, "true 10 commission 0 stamp duty 10"},
		{"open", 10, "true 0 commission 0"},
		{"shut", 10, "false 0 Test Broker does not offer this market"},
		{"mars", 10, "false 0 market mars is not in the broker pack"},
	} {
		q := s.Broker.Quote(tc.market, tc.amount)
		got := fmt.Sprintf("%v %g", q.Offered, q.Total)
		for _, p := range q.Parts {
			got += fmt.Sprintf(" %s %g", p.Label, p.Amount)
		}
		if q.Why != "" {
			got += " " + q.Why
		}
		if got != tc.want {
			t.Errorf("%s %v: %q, want %q", tc.market, tc.amount, got, tc.want)
		}
	}
	for m, want := range map[string]string{"flat": "EUR true", "open": " false", "mars": " false"} {
		if c, ok := s.Broker.Currency(m); fmt.Sprintf("%s %v", c, ok) != want {
			t.Errorf("currency of %s: %q %v", m, c, ok)
		}
	}
}

func TestTheHomeTransactionTax(t *testing.T) {
	s, err := pack.Load(packs(t, with(nil)))
	if err != nil {
		t.Fatal(err)
	}
	levy := func(market string, amount float64) string { return fmt.Sprint(s.Levy(market, amount)) }
	for _, tc := range []struct {
		market string
		amount float64
		want   string
	}{
		{"home", 100, "[]"}, // exempt up to and including 100
		{"home", 101, "[{transaction tax 0.5% 0.505}]"},
		{"home", 8000, "[{transaction tax 0.5% 40}]"},
		{"home", 8001, "[{transaction tax 0.5% 40}]"}, // the cap
		{"flat", 8000, "[]"},
	} {
		if got := levy(tc.market, tc.amount); got != tc.want {
			t.Errorf("%s %v: %s, want %s", tc.market, tc.amount, got, tc.want)
		}
	}
	s.Broker.LevyNoExemption = true
	s.Country.TransactionTax.Label, s.Country.TransactionTax.Cap = "levy", 0
	if levy("home", 100) != "[{levy 0.5}]" || levy("home", 100000) != "[{levy 500}]" || levy("home", 0) != "[]" {
		t.Error(levy("home", 100), levy("home", 100000), levy("home", 0))
	}
	s.Country.TransactionTax = nil
	if levy("home", 100) != "[]" {
		t.Error("a country with no such tax")
	}
}

func TestWhoWithholdsWhat(t *testing.T) {
	s, err := pack.Load(packs(t, with(nil)))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		country string
		reit    bool
		want    string
	}{
		{" us ", false, "15 true"}, // the broker's override
		{"US", true, "27 true"},    // the broker's REIT rate
		{"GB", true, "20 true"},    // the country's REIT rate
		{"GB", false, "0 true"},    // a stated zero is a rate
		{"DE", true, "26 true"},    // no REIT rate: the country's
		{"FR", false, "0 false"},   // not stated
	} {
		r, ok := s.Rate(tc.country, tc.reit)
		if got := fmt.Sprintf("%g %v", r, ok); got != tc.want || s.Rated(tc.country) != ok {
			t.Errorf("%q reit %v: %s, want %s", tc.country, tc.reit, got, tc.want)
		}
	}
	pack.Use(s)
	if pack.Home() != "XTS" {
		t.Errorf("home %q", pack.Home())
	}
}

// A wrong file stops the run and names itself; it never falls back to another pack's figures.
func TestAWrongFileIsNamed(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"no such pack":             {map[string]string{"config.yaml": "country: narnia\n"}, `no country pack "narnia"`},
		"no such broker":           {map[string]string{"config.yaml": "broker: narnia\n"}, `no broker pack "narnia"`},
		"config is no yaml":        {map[string]string{"config.yaml": "country: [\n"}, "config.yaml"},
		"pack is no yaml":          {with(map[string]string{"packs/country/mine.yaml": "code: [\n"}), "mine.yaml"},
		"no currency":              {with(map[string]string{"packs/country/mine.yaml": "name: X\ninflation_pct: 2\n"}), "no currency"},
		"no inflation":             {with(map[string]string{"packs/country/mine.yaml": "name: X\ncurrency: XTS\n"}), "no inflation_pct"},
		"no market":                {with(map[string]string{"packs/broker/mine.yaml": "name: X\n"}), "prices no market"},
		"a misspelled key":         {with(map[string]string{pack.StrategyFile: "weight_cap: 12\n"}), "weight_cap"},
		"an unknown veto":          {with(map[string]string{pack.StrategyFile: "veto: [bad_mood]\n"}), "bad_mood"},
		"a reserve under -1":       {with(map[string]string{"config.yaml": "eulerpool: {reserve: -2}\n"}), "eulerpool.reserve is -2; it must be -1 or more"},
		"a negative daily limit":   {with(map[string]string{"config.yaml": "eulerpool: {daily_limit: -1}\n"}), "daily_limit is -1"},
		"a quote for no hours":     {with(map[string]string{"config.yaml": "eulerpool: {cache: {quote_hours: 0}}\n"}), "quote_hours is 0"},
		"fundamentals for no days": {with(map[string]string{"config.yaml": "eulerpool: {cache: {fundament_days: 0}}\n"}), "fundament_days is 0"},
		"a cache of no days":       {with(map[string]string{"config.yaml": "eulerpool: {cache: {max_age_days: 0}}\n"}), "max_age_days is 0"},
	} {
		if _, err := pack.Load(packs(t, tc.files)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
	for _, fine := range []map[string]string{
		{},
		{"config.yaml": "language: ''\n"},
		with(map[string]string{"config.yaml": "country: mine\nlanguage: de\neulerpool: {reserve: -1, daily_limit: 0, cache: {quote_hours: 1, fundament_days: 1, max_age_days: 1}}\n"}),
		with(map[string]string{pack.StrategyFile: ""}),
	} {
		s, err := pack.Load(packs(t, fine))
		if want := map[bool]string{true: "de", false: "en"}[strings.Contains(fine["config.yaml"], "de\n")]; err != nil || s.Language != want || s.Country.Name == "" {
			t.Errorf("%v: %v, language %q", fine, err, s.Language)
		}
	}
	if n := pack.Names("country"); len(n) == 0 || n[0] != pack.DefaultCountry {
		t.Errorf("built-in countries %v", n)
	}
}

func TestTheRunSettings(t *testing.T) {
	load := func(body string) (pack.RunConfig, error) {
		return pack.LoadRun(packs(t, map[string]string{"config.yaml": body}))
	}
	r, err := load("run: {batch_size: 1, parallel_batches: ' MAX ', ask_before: ' None '}\n")
	if err != nil || *r.BatchSize != 1 || r.ParallelBatches != "max" || r.AskBefore != pack.AskNone {
		t.Errorf("%+v %v", r, err)
	}
	if m := r.Means(); !strings.HasPrefix(m["batch_size"], "1 names") || !strings.HasPrefix(m["parallel_batches"], "max") || !strings.HasPrefix(m["ask_before"], "none") {
		t.Errorf("%v", m)
	}
	for _, body := range []string{"run: {batch_size: 0}\n", "run: {parallel_batches: 0}\n", "run: {parallel_batches: many}\n", "run: {ask_before: never}\n", "run: [\n"} {
		if _, err := load(body); err == nil {
			t.Errorf("%q was accepted", body)
		}
	}
	if r, err := pack.LoadRun(t.TempDir()); err != nil || r.BatchSize != nil {
		t.Errorf("no file: %+v %v", r, err)
	}
	if r, err := load("run: {parallel_batches: 1}\n"); err != nil || !strings.HasPrefix(r.Means()["parallel_batches"], "unset or 1") {
		t.Errorf("%+v %v", r, err)
	}
}
