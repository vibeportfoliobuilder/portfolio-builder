package rules

// limits_test.go - each limit of the strategy at its own edge: on the limit passes, just past it fails,
// unset is skipped, unknown data needs a look. The status is the rule's, so a check that is computed and
// then not judged is caught too.

import (
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
)

// The mix of the limits: one home stock, one home fund, one accumulating fund; 100% together.
func limitMix(stock, dist, acc float64) Allocation {
	return Allocation{StartAmount: 1000, Monthly: 0, Years: 10, StartYear: 2031, Lines: []Line{
		{Ticker: "STK", Kind: KindStock, WeightPct: stock, YieldPct: p(4), DividendGrowthPct: p(5), Country: "ZZ", DividendCurrency: "XTS", TradingCurrency: "XTS"},
		{Ticker: "DST", Kind: KindETFDist, ISIN: "IE0000000021", WeightPct: dist, YieldPct: p(4), DividendGrowthPct: p(5), DividendCurrency: "XTS", TradingCurrency: "XTS"},
		{Ticker: "ACC", Kind: KindETFAcc, WeightPct: acc, TradingCurrency: "XTS"},
	}}
}

func TestEachPortfolioLimitAtItsEdge(t *testing.T) {
	for _, tc := range []struct {
		name   string
		rule   string
		change func(*pack.Strategy, *Allocation)
		want   string
		says   string
	}{
		{"funds at the lower end of the band", "etf_share", func(s *pack.Strategy, a *Allocation) { s.ETFMinPct, s.ETFMaxPct = p(60), p(70) }, Pass, "ETFs 60.0%, stocks 40.0%"},
		{"funds at the upper end", "etf_share", func(s *pack.Strategy, a *Allocation) { s.ETFMinPct, s.ETFMaxPct = p(50), p(60) }, Pass, ""},
		{"too few funds", "etf_share", func(s *pack.Strategy, a *Allocation) { s.ETFMinPct, s.ETFMaxPct = p(60.1), p(70) }, Fail, ""},
		{"too many funds", "etf_share", func(s *pack.Strategy, a *Allocation) { s.ETFMinPct, s.ETFMaxPct = p(50), p(59.9) }, Fail, ""},
		{"half a band is no band", "etf_share", func(s *pack.Strategy, a *Allocation) { s.ETFMinPct = nil }, Skipped, pack.StrategyFile},
		{"half a band is no band either", "etf_share", func(s *pack.Strategy, a *Allocation) { s.ETFMaxPct = nil }, Skipped, pack.StrategyFile},

		{"a stock on the weight cap", "weight_cap", func(s *pack.Strategy, a *Allocation) { s.WeightCapPct = p(40) }, Pass, "stock weight <= 40%"},
		{"a stock over it; a fund as heavy is exempt", "weight_cap", func(s *pack.Strategy, a *Allocation) { s.WeightCapPct = p(39.9) }, Fail, "breached: STK 40.0%"},

		// Stock and fund pay alike: 50% of the income each.
		{"a stock on the income cap", "income_cap", func(s *pack.Strategy, a *Allocation) { s.IncomeCapPct, s.ETFIncomeCapPct = p(50), p(50) }, Pass, ""},
		{"a stock over it", "income_cap", func(s *pack.Strategy, a *Allocation) { s.IncomeCapPct, s.ETFIncomeCapPct = p(49.9), p(50) }, Fail, "breached: STK 50.0% (cap 49.9%)"},
		{"a fund over its own", "income_cap", func(s *pack.Strategy, a *Allocation) { s.IncomeCapPct, s.ETFIncomeCapPct = nil, p(49.9) }, Fail, "breached: DST 50.0% (cap 49.9%)"},
		{"only the stock cap set", "income_cap", func(s *pack.Strategy, a *Allocation) { s.IncomeCapPct, s.ETFIncomeCapPct = p(49.9), nil }, Fail, "breached: STK 50.0% (cap 49.9%)"},
		{"a moonshot has its own cap only", "income_cap", func(s *pack.Strategy, a *Allocation) {
			s.IncomeCapPct, s.ETFIncomeCapPct = p(49.9), p(50)
			a.Lines[0].Moonshot = true
		}, Pass, ""},
		{"a moonshot on its cap", "moonshot_income_cap", func(s *pack.Strategy, a *Allocation) { s.MoonshotIncomeCapPct, a.Lines[0].Moonshot = p(50), true }, Pass, ""},
		{"a moonshot over it", "moonshot_income_cap", func(s *pack.Strategy, a *Allocation) { s.MoonshotIncomeCapPct, a.Lines[0].Moonshot = p(49.9), true }, Fail, "breached: STK 50.0%"},
		{"no moonshot in the mix", "moonshot_income_cap", func(s *pack.Strategy, a *Allocation) { s.MoonshotIncomeCapPct = p(8) }, Pass, "<= 8%"},

		{"a currency on its cap", "xts_income", func(s *pack.Strategy, a *Allocation) { s.CurrencyIncomeCapPct = map[string]float64{"xts": 100} }, Pass, "XTS income 100.0% (<= 100%)"},
		{"a currency over it", "xts_income", func(s *pack.Strategy, a *Allocation) { s.CurrencyIncomeCapPct = map[string]float64{"xts": 99.9} }, Fail, ""},

		{"income reinvested into its own stocks needs no fund", "currency_match", func(s *pack.Strategy, a *Allocation) {
			a.Lines[1].TradingCurrency, a.Lines[2].TradingCurrency = "EUR", "EUR"
		}, Pass, "(XTS reinvested into its own stocks: stock_reinvest_currencies)"},
		{"income with no fund in its currency", "currency_match", func(s *pack.Strategy, a *Allocation) { a.Lines[1].DividendCurrency = "GBP" }, Fail, "breached: GBP"},
		{"income in an unknown currency", "currency_match", func(s *pack.Strategy, a *Allocation) { a.Lines[1].DividendCurrency = "" }, NeedsLook, "breached: unknown"},

		{"price growth at the tolerance", "price_growth", func(s *pack.Strategy, a *Allocation) {
			s.PriceGrowthPct, s.PriceGrowthTolerancePct = p(4), p(0.5)
			a.PriceGrowthPct = 3.5
		}, Pass, "3.50% (target 4%, at most 0.5 below)"},
		{"price growth below it", "price_growth", func(s *pack.Strategy, a *Allocation) {
			s.PriceGrowthPct, s.PriceGrowthTolerancePct = p(4), p(0.5)
			a.PriceGrowthPct = 3.49
		}, Fail, ""},
		{"no tolerance set", "price_growth", func(s *pack.Strategy, a *Allocation) {
			s.PriceGrowthPct, s.PriceGrowthTolerancePct = p(4), nil
			a.PriceGrowthPct = 3.99
		}, Fail, ""},

		{"growth no higher than inflation", "growth_after_10", func(s *pack.Strategy, a *Allocation) { a.InflationPct = 5 }, Fail, "5.00% (> 5% inflation)"},
		{"growth above it", "growth_after_10", func(s *pack.Strategy, a *Allocation) { a.InflationPct = 4.99 }, Pass, ""},
		{"no growth known at all", "growth_after_10", func(s *pack.Strategy, a *Allocation) {
			a.Lines[0].DividendGrowthPct, a.Lines[1].DividendGrowthPct = nil, nil
		}, NeedsLook, "dividend growth unknown"},
		{"growth unknown for one line", "yoc_year_10", func(s *pack.Strategy, a *Allocation) { s.YoCYear10Pct, a.Lines[1].DividendGrowthPct = p(1), nil }, NeedsLook, "projected at 0% dividend growth for DST"},
		{"a path too short to judge", "yoc_year_10", func(s *pack.Strategy, a *Allocation) { s.YoCYear10Pct, a.Years = p(99), 9 }, Skipped, "runs only 9 years"},

		{"nothing bought monthly", "fees", func(s *pack.Strategy, a *Allocation) {}, Skipped, "no monthly contribution"},
		{"excluded names unset", "excluded_in_funds", func(s *pack.Strategy, a *Allocation) { s.ExcludedTickers = nil }, Skipped, "no excluded_tickers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := limitMix(40, 40, 20)
			useStrategy(t, func(s *pack.Strategy) { tc.change(s, &a) })
			var got []Rule
			for _, x := range CheckPortfolio(a, homeFX).Rules {
				if x.Name == tc.rule {
					got = append(got, x)
				}
			}
			if len(got) != 1 || got[0].Status != tc.want || !strings.Contains(got[0].Detail, tc.says) {
				t.Errorf("%s: %+v, want one %s saying %q", tc.rule, got, tc.want, tc.says)
			}
		})
	}
}

// The monthly cost: 1000 of a US stock costs 0.12%, a venue nobody offers or knows cannot be priced.
func TestTheFeeLimitAndWhatCannotBePriced(t *testing.T) {
	buy := func(market, ccy string) Allocation {
		return Allocation{StartAmount: 1000, Monthly: 2000, Years: 1, Lines: []Line{
			{Ticker: "USA", Kind: KindStock, WeightPct: 50, YieldPct: p(4), Country: "US", DividendCurrency: "USD", TradingCurrency: "USD"},
			{Ticker: "ODD", Kind: KindStock, WeightPct: 50, YieldPct: p(4), Country: "ZZ", DividendCurrency: ccy, TradingCurrency: ccy, Market: market},
		}}
	}
	for _, tc := range []struct {
		name, market string
		limit        *float64
		want, note   string
	}{
		{"on the limit", "etf-xetra", p(0.06), Pass, ""},
		{"over it", "etf-xetra", p(0.0599), Fail, ""},
		{"no limit", "etf-xetra", nil, Skipped, ""},
		{"a venue the broker does not offer", "oslo", p(0.06), NeedsLook, "does not offer this market"},
		{"a venue nobody knows", "moon", p(0.06), NeedsLook, "fee market moon unknown"},
		{"no exchange rate", "six", p(0.06), NeedsLook, "no FX rate to CHF"},
	} {
		useStrategy(t, func(s *pack.Strategy) { s.FeeMaxPct = tc.limit })
		fx := func(v float64, to string) (float64, bool) {
			if to == "NOK" {
				return v * 7, true
			}
			return homeFX(v, to)
		}
		r := CheckPortfolio(buy(tc.market, "XTS"), fx)
		c := ruleOf(t, r, "fees")
		if c.Status != tc.want || !strings.Contains(c.Detail, "monthly trading cost 0.060% of XTS 2000 at Test Broker") || *r.MonthlyFeePct != 0.06 {
			t.Errorf("%s: %+v (%v)", tc.name, c, *r.MonthlyFeePct)
		}
		if n := strings.Join(r.Lines[1].Notes, " "); !strings.Contains(n, tc.note) || tc.note == "" && strings.Contains(n, "fee") {
			t.Errorf("%s: notes %q", tc.name, n)
		}
		if (r.Lines[1].FeePct == nil) != (tc.note != "") || *r.Lines[0].FeePct != 0.12 {
			t.Errorf("%s: a fee for a venue with no price, or none for one with", tc.name)
		}
	}
}

func TestAMixWithMissingYieldsIsPartial(t *testing.T) {
	a := limitMix(40, 40, 20)
	a.Lines[0].YieldPct = nil
	r := CheckPortfolio(a, homeFX)
	notes := strings.Join(r.Notes, "\n")
	if *r.StartYieldPct != 1.6 || !strings.Contains(notes, "some yields are unknown, so the starting yield and income shares are partial") || !strings.Contains(notes, "STK: no yield, so it is projected as paying nothing") {
		t.Errorf("%v %q", *r.StartYieldPct, notes)
	}
	if strings.Contains(notes, "DST:") || strings.Contains(notes, "ACC:") || !strings.Contains(strings.Join(r.Lines[0].Notes, ""), "yield unknown: needs a look") {
		t.Errorf("%q %q", notes, r.Lines[0].Notes)
	}
	// No weights at all: the check says so and computes nothing.
	for i := range a.Lines {
		a.Lines[i].WeightPct = 0
	}
	if r := CheckPortfolio(a, homeFX); len(r.Rules) != 1 || r.Rules[0].Status != Fail || r.Rules[0].Name != "weights" {
		t.Errorf("%+v", r.Rules)
	}
}

// A mix that states nothing takes the strategy's amounts and the country's inflation; a mix that states
// one amount keeps it alone.
func TestWhatAMixTakesFromTheStrategy(t *testing.T) {
	a := withDefaults(Allocation{Lines: []Line{{Ticker: "A"}, {Ticker: "B", PriceGrowthPct: p(1)}}})
	if a.Currency != "XTS" || a.Years != 10 || a.PriceGrowthPct != 4 || a.InflationPct != 3.2 || a.StartAmount != 100_000 || a.Monthly != 20_000 || *a.Lines[0].PriceGrowthPct != 4 || *a.Lines[1].PriceGrowthPct != 1 {
		t.Errorf("%+v", a)
	}
	b := withDefaults(Allocation{Currency: "EUR", Years: 3, PriceGrowthPct: 2, InflationPct: 1, Monthly: 50, StartYear: 2040})
	if b.Currency != "EUR" || b.Years != 3 || b.PriceGrowthPct != 2 || b.InflationPct != 1 || b.StartAmount != 0 || b.Monthly != 50 || b.StartYear != 2040 {
		t.Errorf("%+v", b)
	}
	in := Allocation{Lines: []Line{{Ticker: "A"}}}
	if withDefaults(in); in.Lines[0].PriceGrowthPct != nil {
		t.Error("the caller's mix was changed")
	}
}

// The verdict on one name: each limit at its edge, and the word for what is missing.
func TestEachNameLimitAtItsEdge(t *testing.T) {
	good := func() Input {
		return Input{Ticker: "TST", Country: "US", ISIN: "US0000000001", YieldPct: p(4), Growth1y: p(0), Growth3y: p(1), Growth5y: p(1), PayoutPct: p(74.9),
			FCFPayoutPct: p(80), OCFPayoutPct: p(50), DebtToFCF: p(3.9), MarketCapUSDm: p(5000), HasDividendHistory: true}
	}
	for _, tc := range []struct {
		name   string
		change func(*Input)
		check  string
		status string
		safe   string
		note   string
	}{
		{"everything holds", func(in *Input) {}, "payout", Pass, Pass, ""},
		{"a cut", func(in *Input) { in.Growth3y = p(-0.1) }, "growth_3y", Fail, Fail, "no negative dividend growth"},
		{"growth unknown", func(in *Input) { in.Growth5y = nil }, "growth_5y", NeedsLook, NeedsLook, ""},
		{"payout on the limit", func(in *Input) { in.PayoutPct = p(75) }, "payout", Fail, Fail, ""},
		{"payout unknown", func(in *Input) { in.PayoutPct = nil }, "payout", NeedsLook, NeedsLook, ""},
		{"debt on the limit", func(in *Input) { in.DebtToFCF = p(4) }, "debt_to_fcf", Fail, Fail, ""},
		{"negative cash flow is no low debt", func(in *Input) { in.DebtToFCF = p(-2) }, "debt_to_fcf", Fail, Fail, "free cash flow below zero"},
		{"size unknown, debt too high", func(in *Input) { in.DebtToFCF, in.MarketCapUSDm = p(9), nil }, "debt_to_fcf", NeedsLook, NeedsLook, "cap band unknown"},
		{"size unknown, debt low", func(in *Input) { in.MarketCapUSDm = nil }, "debt_to_fcf", Pass, Pass, ""},
		{"a large cap may owe more", func(in *Input) { in.DebtToFCF, in.MarketCapUSDm = p(9), p(10_000) }, "debt_to_fcf", Skipped, Pass, "large cap is exempt"},
		{"a mega cap too", func(in *Input) { in.DebtToFCF, in.MarketCapUSDm = p(9), p(200_000) }, "debt_to_fcf", Skipped, Pass, "mega cap is exempt"},
		{"just under a large cap", func(in *Input) { in.DebtToFCF, in.MarketCapUSDm = p(9), p(9999) }, "debt_to_fcf", Fail, Fail, ""},
		{"cover on the minimum", func(in *Input) { in.FCFPayoutPct = p(83.33) }, "cover", Pass, Pass, ""}, // 1.20x
		{"cover below it", func(in *Input) { in.FCFPayoutPct = p(84) }, "cover", Fail, Fail, "dividend covered by free cash flow"},
		{"no cash flow known", func(in *Input) { in.FCFPayoutPct = nil }, "cover", NeedsLook, NeedsLook, "no free cash flow payout"},
		{"a payout of exactly 0", func(in *Input) { in.FCFPayoutPct = p(0) }, "cover", NeedsLook, NeedsLook, "no free cash flow payout"},
		{"cash flow below zero", func(in *Input) { in.FCFPayoutPct = p(-0.5) }, "cover", Fail, Fail, "free cash flow is negative"},
		{"a loss, no cash flow either", func(in *Input) { in.EarningsLoss, in.FCFPayoutPct, in.OCFPayoutPct = true, p(-3), p(-4) }, "payout", NeedsLook, Fail, "no positive cash-flow payout"},
		{"no dividend", func(in *Input) { in.YieldPct = p(0) }, "safe_dividend", Skipped, Skipped, "no dividend"},
	} {
		in := good()
		tc.change(&in)
		v := Evaluate(in)
		if c := checkOf(t, v, tc.check); c.Status != tc.status || v.Safe != tc.safe || !strings.Contains(c.Note, tc.note) {
			t.Errorf("%s: %+v, safe %s; want %s, %s (%q)", tc.name, c, v.Safe, tc.status, tc.safe, tc.note)
		}
	}
}

func TestEachGroupAtItsEdge(t *testing.T) {
	for _, tc := range []struct {
		name         string
		in           Input
		want, groups string
		note         string
	}{
		{"high yield and growth on both limits", Input{YieldPct: p(5), Growth5y: p(5)}, GOAT, "GOAT,Yielder", ""},
		{"growth just short", Input{YieldPct: p(5), Growth5y: p(4.99)}, Yielder, "Yielder", ""},
		{"yield just short", Input{YieldPct: p(4.99), Growth5y: p(8), MarketCapUSDm: p(10_000)}, Grower, "Grower", ""},
		{"no growth known", Input{YieldPct: p(5)}, Yielder, "Yielder", "GOAT and Grower need a look"},
		{"too small to be a Grower", Input{YieldPct: p(4), Growth5y: p(8), MarketCapUSDm: p(9999)}, "none", "", "Grower needs a mega or large cap (is mid)"},
		{"size unknown", Input{YieldPct: p(4), Growth5y: p(8)}, "none", "", "Grower needs a mega or large cap (cap unknown: needs a look)"},
		{"years on both limits", Input{YieldPct: p(4), Growth5y: p(1), IncreaseYears: 12, NoCutYears: 15, MarketCapUSDm: p(20_000)}, StableGrower, "Stable Grower,Stable Payer", ""},
		{"a year short of both", Input{YieldPct: p(4), Growth5y: p(1), IncreaseYears: 11, NoCutYears: 14, MarketCapUSDm: p(20_000)}, "none", "", ""},
		{"a year short, the ledger starts late", Input{YieldPct: p(4), Growth5y: p(1), IncreaseYears: 11, IncreaseAtLeast: true, MarketCapUSDm: p(20_000)}, "none", "", "the increase streak is at least 11 years"},
		{"a low yield in no group", Input{YieldPct: p(1.49), Growth5y: p(1)}, Growth, "Growth", ""},
		{"a yield on the low limit", Input{YieldPct: p(1.5), Growth5y: p(1)}, "none", "", ""},
		{"a low yield that grows fast keeps its group", Input{YieldPct: p(1), Growth5y: p(9), MarketCapUSDm: p(20_000)}, Grower, "Grower", ""},
		{"no dividend", Input{YieldPct: p(0), Growth5y: p(9)}, Growth, "Growth", ""},
	} {
		v := Evaluate(tc.in)
		if v.Group != tc.want || strings.Join(v.Groups, ",") != tc.groups || !strings.Contains(strings.Join(v.GroupNotes, "; "), tc.note) {
			t.Errorf("%s: %s %v %q; want %s %s %q", tc.name, v.Group, v.Groups, v.GroupNotes, tc.want, tc.groups, tc.note)
		}
	}
	// One group limit set, whichever it is, is enough to sort names into groups.
	years := 3
	for name, st := range map[string]pack.Strategy{"yield": {GroupYieldPct: p(1)}, "growth": {GrowerGrowthPct: p(1)}, "increases": {StableGrowerYears: &years}, "no cuts": {StablePayerYears: &years}, "low yield": {LowYieldPct: p(9)}} {
		useStrategy(t, func(s *pack.Strategy) { *s = st })
		if v := Evaluate(Input{YieldPct: p(4), Growth5y: p(4), IncreaseYears: 5, NoCutYears: 5}); v.Group == "none" {
			t.Errorf("only the %s limit set: %+v", name, v)
		}
	}
}

// With no payout, debt or cover limit nothing says a dividend is safe; with one of them set it is judged.
func TestOneSafetyLimitIsEnoughToJudge(t *testing.T) {
	in := Input{YieldPct: p(4), Growth1y: p(1), Growth3y: p(1), Growth5y: p(1), PayoutPct: p(10), FCFPayoutPct: p(10), DebtToFCF: p(1), MarketCapUSDm: p(5000)}
	for name, tc := range map[string]struct {
		st   pack.Strategy
		want string
	}{"none": {pack.Strategy{}, Skipped}, "payout": {pack.Strategy{MaxPayoutPct: p(75)}, Pass}, "reit": {pack.Strategy{MaxREITPayoutPct: p(85)}, Pass}, "debt": {pack.Strategy{MaxDebtToFCF: p(4)}, Pass}, "cover": {pack.Strategy{MinCover: p(1.2)}, Pass}} {
		useStrategy(t, func(s *pack.Strategy) { *s = tc.st })
		v := Evaluate(in)
		if v.Safe != tc.want {
			t.Errorf("%s: %s, want %s (%+v)", name, v.Safe, tc.want, v.Checks)
		}
		unset := 0
		for _, c := range v.Checks {
			if c.Status == Skipped && c.Name != "" && strings.Contains(c.Note, pack.StrategyFile) {
				unset++
			}
		}
		if want := map[bool]int{true: 1, false: 2}[name == "none"]; name != "reit" && unset != want || name == "reit" && unset != 3 {
			t.Errorf("%s: %d checks say what is not set: %+v", name, unset, v.Checks)
		}
	}
}

// The verdict carries the withholding and the yield left after it; an ADR is taxed at the issuer's country.
func TestTheVerdictsNetYield(t *testing.T) {
	for _, tc := range []struct {
		country, isin string
		country2      string
		rate, net     float64
	}{{"US", "US0000000001", "US", 25, 3}, {"DE", "US0000000002", "DE", 20, 3.2}, {"DE", "DE0000000003", "DE", 20, 3.2}, {"US", "", "US", 25, 3}, {"ZZ", "ZZ0000000004", "ZZ", 0, 4}} {
		v := Evaluate(Input{Country: tc.country, ISIN: tc.isin, YieldPct: p(4)})
		if v.Withholding == nil || v.Withholding.Country != tc.country2 || v.Withholding.RatePct != tc.rate || v.NetYieldPct == nil || *v.NetYieldPct != tc.net {
			t.Errorf("%s %s: %+v %v", tc.country, tc.isin, v.Withholding, v.NetYieldPct)
		}
	}
}

// A private rule sees every name and every mix, and what it adds is in the report.
func TestARegisteredRuleRuns(t *testing.T) {
	names, mixes := nameChecks, portfolioChecks
	t.Cleanup(func() { nameChecks, portfolioChecks = names, mixes; packtest.Activate() })
	RegisterNameCheck(func(in Input, v *Verdict) { v.GroupNotes = append(v.GroupNotes, "own rule for "+in.Ticker) })
	RegisterPortfolioCheck(func(a Allocation, r *Report) { r.Add("own_rule", NeedsLook, a.Lines[0].Ticker) })
	if v := Evaluate(Input{Ticker: "TST"}); len(v.GroupNotes) != 1 || v.GroupNotes[0] != "own rule for TST" {
		t.Errorf("%q", v.GroupNotes)
	}
	if c := ruleOf(t, CheckPortfolio(limitMix(40, 40, 20), homeFX), "own_rule"); c.Status != NeedsLook || c.Detail != "STK" {
		t.Errorf("%+v", c)
	}
}
