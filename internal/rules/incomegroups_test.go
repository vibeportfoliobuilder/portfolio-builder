package rules

// incomegroups_test.go - income_groups: a named group's share of the net income, one rule per
// bound; unset, the rule is skipped and the key is listed as unset.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
)

func withIncomeGroups(t *testing.T, g map[string]pack.IncomeGroup) {
	t.Helper()
	s := packtest.Set()
	s.Strategy.IncomeGroups = g
	pack.Use(s)
	t.Cleanup(packtest.Activate)
}

func TestIncomeGroupsBoundTheirShareOfIncome(t *testing.T) {
	// Net income per 100: A 4×10=0.40 (US, withholding from the pack), B 0.40, F 0.60 (fund, domicile XX
	// unknown: gross). The test pack's US rate decides A's net; the group shares are read back from
	// the check's own line shares.
	a := Allocation{Lines: []Line{
		{Ticker: "TSTA", Kind: KindStock, WeightPct: 10, YieldPct: p(4), Country: "US", DividendCurrency: "USD"},
		{Ticker: "TSTB", Kind: KindStock, WeightPct: 10, YieldPct: p(4), Country: "ZZ", DividendCurrency: "XTS"},
		{Ticker: "TSTF", Kind: KindETFDist, ISIN: "XX0000000001", WeightPct: 20, YieldPct: p(3), DividendCurrency: "USD"},
		{Ticker: "TSTC", Kind: KindETFAcc, ISIN: "XX0000000002", WeightPct: 60, Country: "US"},
	}}
	withIncomeGroups(t, map[string]pack.IncomeGroup{
		"us_source": {Countries: []string{"us"}, MaxPct: p(10)},
		"picked":    {Tickers: []string{"tstb", "TSTF"}, MinPct: p(50), MaxPct: p(99)},
		"empty":     {Tickers: []string{"NONE"}, MinPct: p(1)},
		"nobound":   {Tickers: []string{"TSTA"}},
	})
	r := CheckPortfolio(a, homeFX)
	share := func(tk ...string) float64 {
		var s float64
		for _, l := range r.Lines {
			if slices.Contains(tk, l.Ticker) && l.IncomeSharePct != nil {
				s += *l.IncomeSharePct
			}
		}
		return s
	}
	if share("TSTA") <= 10 {
		t.Fatalf("fixture: TSTA share %v", share("TSTA"))
	}
	us := ruleOf(t, r, "income_group_us_source_max")
	if us.Status != Fail || !strings.Contains(us.Detail, "members TSTA") || strings.Contains(us.Detail, "TSTC") {
		t.Errorf("us_source: %+v (the accumulating US fund pays nothing and a fund's country is its domicile)", us)
	}
	if c := ruleOf(t, r, "income_group_picked_min"); c.Status != Pass || !strings.Contains(c.Detail, "TSTB, TSTF") {
		t.Errorf("picked min: %+v (share %v)", c, share("TSTB", "TSTF"))
	}
	if c := ruleOf(t, r, "income_group_picked_max"); c.Status != Pass {
		t.Errorf("picked max: %+v", c)
	}
	if c := ruleOf(t, r, "income_group_empty_min"); c.Status != Fail || !strings.Contains(c.Detail, "no line matches") {
		t.Errorf("empty: %+v", c)
	}
	if c := ruleOf(t, r, "income_group_nobound"); c.Status != Skipped {
		t.Errorf("nobound: %+v", c)
	}
	// By withholding: every line taxed at source at least 1% (TSTA through the test pack).
	withIncomeGroups(t, map[string]pack.IncomeGroup{"taxed": {MinWithholdingPct: p(1), MaxPct: p(100)}})
	if c := ruleOf(t, CheckPortfolio(a, homeFX), "income_group_taxed_max"); !strings.Contains(c.Detail, "TSTA") || strings.Contains(c.Detail, "TSTF") {
		t.Errorf("taxed: %+v", c)
	}
}

func TestIncomeGroupsUnsetIsSkippedAndListed(t *testing.T) {
	withEmptyStrategy(t)
	if c := ruleOf(t, CheckPortfolio(sample(), homeFX), "income_groups"); c.Status != Skipped || !strings.Contains(c.Detail, pack.StrategyFile) {
		t.Errorf("%+v", c)
	}
	if !slices.Contains(pack.Active().Strategy.Unset(), "income_groups") {
		t.Errorf("unset %v", pack.Active().Strategy.Unset())
	}
}

func TestIncomeGroupsLoadStrictly(t *testing.T) {
	dir := t.TempDir()
	write := func(body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, "profile"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, pack.StrategyFile), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("income_groups:\n  high_tax: {min_withholding_pct: 25, max_pct: 30}\n  home: {countries: [ZZ], currencies: [XTS], tickers: [TSTC], min_pct: 10}\n")
	s, err := pack.LoadStrategy(dir)
	if err != nil || *s.IncomeGroups["high_tax"].MaxPct != 30 || s.IncomeGroups["home"].Countries[0] != "ZZ" || slices.Contains(s.Unset(), "income_groups") {
		t.Fatalf("%+v %v", s.IncomeGroups, err)
	}
	write("income_groups:\n  high_tax: {max_share_pct: 30}\n")
	if _, err := pack.LoadStrategy(dir); err == nil || !strings.Contains(err.Error(), "max_share_pct") {
		t.Errorf("a misspelled group key was accepted: %v", err)
	}
}
