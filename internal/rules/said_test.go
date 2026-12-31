package rules

// said_test.go - the rates and money routes behind the figures, and what a report says when one could not
// be judged: a missing note reads as "all is well".

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
)

func says(notes []string, want string) bool {
	return want == "" && len(notes) == 0 || want != "" && strings.Contains(strings.Join(notes, "\n"), want)
}

func TestWhichCountryTaxesADividend(t *testing.T) {
	for _, tc := range []struct {
		country, isin string
		want          string
	}{
		{"US", "US0000000001", "US 25"},
		{"us", "", "US 25"},
		{"DE", "US0000000001", "DE 20"}, // an ADR: the issuer's country
		{" de ", "us0000000001", "DE 20"},
		{"United States", "US0000000001", "US 25"},
		{"US", "DE0000000001", "DE 20"}, // listed in the US: the ISIN's country
		{"DE", "", "DE 20"},
		{"", "GB0000000001", "GB 0"},
		{"QQ", "", ""},
	} {
		got := ""
		if w := WithholdingFor(tc.country, tc.isin, false); w != nil {
			got = fmt.Sprintf("%s %g", w.Country, w.RatePct)
		}
		if got != tc.want {
			t.Errorf("%q %q: %q, want %q", tc.country, tc.isin, got, tc.want)
		}
	}
	if w := FundWithholding("IE0000000001"); w == nil || w.Country != "IE" || w.RatePct != 0 {
		t.Errorf("an Irish fund: %+v", w)
	}
	if w := FundWithholding("DE0000000001"); w == nil || w.RatePct != 20 {
		t.Errorf("a German fund: %+v", w)
	}
	for _, isin := range []string{"", "I"} {
		if w := FundWithholding(isin); w != nil {
			t.Errorf("%q: %+v", isin, w)
		}
	}
}

func TestWhereEachCurrencysIncomeGoes(t *testing.T) {
	stock := func(ccy string) YoCLine { return YoCLine{Weight: 10, YieldPct: 4, Currency: ccy, BuyCurrency: ccy} }
	fund := func(ccy string) YoCLine { return YoCLine{Weight: 30, Fund: true, BuyCurrency: ccy} }
	acc := func(ccy string) YoCLine { return YoCLine{Weight: 30, Fund: true, Acc: true, BuyCurrency: ccy} }
	for _, tc := range []struct {
		name  string
		lines []YoCLine
		ccy   string
		want  string // line:share%, * after FX
	}{
		{"its own stocks, not a fund, when the strategy says so", []YoCLine{stock("XTS"), fund("XTS")}, "xts", "0:100"},
		{"else its own fund", []YoCLine{stock("USD"), fund("USD"), fund("EUR")}, "USD", "1:100"},
		{"a mix with no fund: its own stocks", []YoCLine{stock("USD"), stock("EUR")}, "USD", "0:100"},
		{"a mix with a fund elsewhere: that fund, not the stock", []YoCLine{stock("USD"), fund("EUR")}, "USD", "1:100*"},
		{"no fund and no stock of its own: every line", []YoCLine{stock("EUR"), stock("EUR")}, "USD", "0:50* 1:50*"},
		{"only accumulating funds elsewhere: the stocks", []YoCLine{stock("USD"), acc("EUR")}, "USD", "0:100"},
		{"a line with no known currency costs no FX", []YoCLine{fund("")}, "USD", "0:100"},
		{"no currency: every fund by weight", []YoCLine{stock("USD"), fund("EUR"), {Weight: 10, Fund: true}}, "", "1:75 2:25"},
		{"no currency and no fund: every line", []YoCLine{stock("USD"), stock("EUR")}, "", "0:50 1:50"},
		{"a fund with no weight is no fund", []YoCLine{stock("USD"), {Fund: true, BuyCurrency: "USD"}}, "USD", "0:100"},
		{"nothing to buy", []YoCLine{{BuyCurrency: "USD"}, acc("EUR")}, "USD", ""},
	} {
		var got []string
		for _, x := range ReinvestTargets(tc.lines, tc.ccy) {
			s := fmt.Sprintf("%d:%.0f", x.Line, x.Share*100)
			if x.FXCostPct == 0.4 {
				s += "*"
			} else if x.FXCostPct != 0 {
				s += "?"
			}
			got = append(got, s)
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTheTotalReturnFlagsAtTheirLimits(t *testing.T) {
	// The test strategy: 5% and more needs a price growth of -2% or better; net yield + growth of 7.
	st := pack.Active().Strategy
	hi, lo, sum := *st.HighYieldFlagPct, *st.HighYieldMinPriceCAGRPct, *st.MinYieldPlusGrowthPct
	for _, tc := range []struct {
		y, net, price, growth *float64
		r1b, r3               string
		value                 *float64
	}{
		{p(hi), p(hi), p(lo), p(sum - hi), Pass, Pass, p(lo)},
		{p(hi), p(hi), p(lo - 0.01), p(sum - hi - 0.01), Flagged, Flagged, p(lo - 0.01)},
		{p(hi - 0.01), p(1), p(lo - 5), p(sum), Skipped, Pass, nil},
		{p(hi), nil, nil, p(1), NeedsLook, NeedsLook, nil},
		{nil, p(1), p(1), p(sum), NeedsLook, NeedsLook, nil},
	} {
		c := TotalReturnFlags(tc.y, tc.net, tc.price, tc.growth)
		if c[0].Status != tc.r1b || c[1].Status != tc.r3 || (c[0].Value == nil) != (tc.value == nil) || c[0].Value != nil && *c[0].Value != *tc.value {
			t.Errorf("%+v, want %s %s", c, tc.r1b, tc.r3)
		}
		if c[0].Limit != fmt.Sprintf("yield >= %g%% needs a 10y price CAGR >= %g%%", hi, lo) || c[1].Limit == "" {
			t.Errorf("limits %q %q", c[0].Limit, c[1].Limit)
		}
	}
	for name, unset := range map[string]func(*pack.Strategy){"yield": func(s *pack.Strategy) { s.HighYieldFlagPct = nil }, "price": func(s *pack.Strategy) { s.HighYieldMinPriceCAGRPct = nil }, "sum": func(s *pack.Strategy) { s.MinYieldPlusGrowthPct = nil }} {
		useStrategy(t, unset)
		c := TotalReturnFlags(p(20), p(1), p(-20), p(0))
		i := 0
		if name == "sum" {
			i = 1
		}
		if c[i].Status != Skipped || !strings.Contains(c[i].Note, pack.StrategyFile) || c[1-i].Status != Flagged {
			t.Errorf("%s unset: %+v", name, c)
		}
	}
}

func TestWhichLinesAreInAnIncomeGroup(t *testing.T) {
	a := Allocation{Lines: []Line{
		{Ticker: "USA", Kind: KindStock, WeightPct: 40, YieldPct: p(4), Country: "US", DividendCurrency: "usd"}, // 3 net, 120
		{Ticker: "GER", Kind: KindStock, WeightPct: 20, YieldPct: p(5), Country: "DE", DividendCurrency: "EUR"}, // 4 net, 80
		{Ticker: "ODD", Kind: KindStock, WeightPct: 40, YieldPct: p(5), Country: "QQ"},                          // no rate: 5, 200
		{Ticker: "NON", Kind: KindStock, WeightPct: 60, Country: "US"},                                          // yield unknown
	}}
	for _, tc := range []struct {
		g      pack.IncomeGroup
		status string
		detail string
	}{
		{pack.IncomeGroup{Currencies: []string{" USD "}, MaxPct: p(30)}, Pass, "income 30.00% of the net income (<= 30%; members USA)"},
		{pack.IncomeGroup{Currencies: []string{"USD"}, MaxPct: p(29.99)}, Fail, "members USA)"},
		{pack.IncomeGroup{MinWithholdingPct: p(20), MaxPct: p(50)}, Pass, "income 50.00% of the net income (<= 50%; members USA, GER, NON)"},
		{pack.IncomeGroup{MinWithholdingPct: p(20.1), MaxPct: p(50)}, Pass, "members USA, NON)"},
		{pack.IncomeGroup{MinWithholdingPct: p(0), MaxPct: p(50)}, Pass, "members USA, GER, NON)"}, // an unknown rate is in no group
		{pack.IncomeGroup{Currencies: []string{""}, MaxPct: p(50)}, Pass, "no line matches"},
	} {
		useStrategy(t, func(s *pack.Strategy) { s.IncomeGroups = map[string]pack.IncomeGroup{"g": tc.g} })
		if c := ruleOf(t, CheckPortfolio(a, homeFX), "income_group_g_max"); c.Status != tc.status || !strings.Contains(c.Detail, tc.detail) {
			t.Errorf("%+v, want %s %q", c, tc.status, tc.detail)
		}
	}
	a.Lines = a.Lines[3:]
	if c := ruleOf(t, CheckPortfolio(a, homeFX), "income_group_g_max"); c.Status != NeedsLook || !strings.Contains(c.Detail, "cannot be judged") {
		t.Errorf("no income: %+v", c)
	}
}

func TestTheSwitchSettingsAreKeptInRange(t *testing.T) {
	x := SwitchParams{Years: []int{3}, SellPct: p(120), BondCapPct: p(-5), StockSharePct: p(101), GlideYears: 9, TargetMonthly: 7, HigherMonthly: 8, BondYieldsPct: []float64{1}}.Resolved()
	if *x.SellPct != 100 || *x.BondCapPct != 0 || *x.StockSharePct != 100 || x.GlideYears != 5 || x.TargetMonthly != 7 || x.HigherMonthly != 8 || x.Years[0] != 3 || x.BondYieldsPct[0] != 1 {
		t.Errorf("%+v", x)
	}
	x = SwitchParams{SellPct: p(0), BondCapPct: p(100), StockSharePct: p(-1), GlideYears: -1}.Resolved()
	if *x.SellPct != 0 || *x.BondCapPct != 100 || *x.StockSharePct != 0 || x.GlideYears != 0 {
		t.Errorf("%+v", x)
	}
	x = SwitchParams{}.Resolved() // the strategy's own
	if *x.SellPct != 55 || *x.BondCapPct != 20 || *x.StockSharePct != 45 || !slices.Equal(x.Years, []int{8, 12, 16}) {
		t.Errorf("%+v", x)
	}
}

func TestWhatTheSwitchCannotBuy(t *testing.T) {
	line := func(ticker, kind, bucket string, y float64) Line {
		return Line{Ticker: ticker, Kind: kind, Bucket: bucket, WeightPct: 50, YieldPct: p(y), WithholdingPct: p(0), DividendGrowthPct: p(3), DividendCurrency: "XTS", TradingCurrency: "XTS"}
	}
	grow, pay, inc := line("GRW", KindETFAcc, "", 0), line("PAY", KindStock, "", 5), line("INC", KindETFDist, "income", 8)
	grow.WeightPct = 200 // so that more is sold than the bonds may take
	for _, tc := range []struct {
		name     string
		lines    []Line
		note     string
		allBonds bool
	}{
		{"both", []Line{grow, pay, inc}, "", false},
		{"nothing sold", []Line{pay, inc}, "nothing is sold", false},
		{"nothing to buy", []Line{grow}, "all the proceeds go to bonds", true},
		{"no stock", []Line{grow, inc}, "all buy the income funds", false},
		{"no income fund", []Line{grow, pay}, "all buy the dividend stocks", false},
	} {
		r := CheckPortfolio(Allocation{StartAmount: 1000, Years: 10, StartYear: 2031, Lines: tc.lines}, homeFX)
		s := r.Switch
		if s == nil || len(s.Rows) == 0 {
			t.Fatalf("%s: no switch", tc.name)
		}
		var about []string
		for _, n := range s.Notes {
			if strings.Contains(n, "nothing is sold") || strings.Contains(n, "proceeds") {
				about = append(about, n)
			}
		}
		if !says(about, tc.note) {
			t.Errorf("%s: notes %q, want %q", tc.name, about, tc.note)
		}
		for _, row := range s.Rows {
			if (row.Sold > 0) != (tc.name != "nothing sold") || (row.Bonds == row.Sold && row.Sold > 0) != tc.allBonds {
				t.Errorf("%s: sold %v, bonds %v", tc.name, row.Sold, row.Bonds)
			}
		}
	}
	c := pack.Active()
	c.Country.Bonds.YieldsPct = nil
	pack.Use(c)
	t.Cleanup(packtest.Activate)
	r := CheckPortfolio(Allocation{StartAmount: 1000, Years: 10, Lines: []Line{grow, pay}}, homeFX)
	if !says(r.Switch.Notes, "with the bonds paying 0%") || len(r.Switch.Rows) == 0 || r.Path[0].Year != time.Now().Year()+1 {
		t.Errorf("no bond yields: %q, first year %d", r.Switch.Notes, r.Path[0].Year)
	}
}

func TestWhatALineSays(t *testing.T) {
	a := Allocation{StartAmount: 1000, Years: 10, StartYear: 2031, Lines: []Line{
		{Ticker: "CAP", Kind: KindStock, WeightPct: 20, YieldPct: p(4), Country: "ZZ", DividendCurrency: "XTS", GrowthBasis: "capped at 10%", CurrencyBasis: "currency from the ISIN", DividendGrowthPct: p(4)},
		{Ticker: "ODD", Kind: KindStock, WeightPct: 20, YieldPct: p(4), Country: "QQ", DividendCurrency: "XTS", GrowthBasis: "5-year average", DividendGrowthPct: p(4)},
		{Ticker: "FCC", Kind: KindETFDist, WeightPct: 20, YieldPct: p(4), WithholdingPct: p(0), DividendCurrency: "usd", TradingCurrency: "gbp", ExcludedPct: p(10), DividendGrowthPct: p(4)},
		{Ticker: "NOC", Kind: KindETFDist, WeightPct: 39.4, YieldPct: p(4), WithholdingPct: p(0), DividendCurrency: "USD"},
	}}
	useStrategy(t, func(s *pack.Strategy) { s.ExcludedTickers = map[string]string{"BAD": "why"} })
	r := CheckPortfolio(a, homeFX)
	for i, want := range [][]string{
		{"dividend growth capped at 10%", "currency from the ISIN"},
		{"withholding unknown: no rate in the packs for QQ, projected gross"},
		{"pays USD, trades in GBP: its income is reinvested as USD, and it is the reinvestment line for GBP income"},
		{"trading currency unknown: cannot match income currencies", "dividend growth unknown (no source): projected at 0%"},
	} {
		var got []string
		for _, n := range r.Lines[i].Notes {
			if !strings.Contains(n, "fee") {
				got = append(got, n)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: %q", a.Lines[i].Ticker, got)
			continue
		}
		for _, w := range want {
			if !says(got, w) {
				t.Errorf("%s: %q, want %q", a.Lines[i].Ticker, got, w)
			}
		}
	}
	if !says(r.Notes, "weights add to 99.40%; they are normalised to 100%") {
		t.Errorf("notes %q", r.Notes)
	}
	// 20 of 99.4 in a fund that holds 10% of excluded names.
	if *r.ExcludedInFundsPct != 2.01 || r.ExcludedInFundsNote != "look-through from the funds' published top holdings only; holdings unknown for NOC" || ruleOf(t, r, "excluded_in_funds").Status != Pass {
		t.Errorf("excluded %v %q", *r.ExcludedInFundsPct, r.ExcludedInFundsNote)
	}
	// Half a percent off is rounding, and is not remarked on.
	a.Lines[3].WeightPct, a.Lines[3].ExcludedPct = 39.5, p(0)
	if r := CheckPortfolio(a, homeFX); says(r.Notes, "weights add to") || strings.Contains(r.ExcludedInFundsNote, "unknown") {
		t.Errorf("%q %q", r.Notes, r.ExcludedInFundsNote)
	}
}

func TestAPayoutOfNothing(t *testing.T) {
	loss := func(fcf, ocf *float64) Input {
		return Input{YieldPct: p(4), MarketCapUSDm: p(5000), EarningsLoss: true, FCFPayoutPct: fcf, OCFPayoutPct: ocf, DebtToFCF: p(1)}
	}
	for _, tc := range []struct {
		fcf, ocf *float64
		payout   string
		cover    string
	}{
		{p(74), p(10), Pass, Pass}, {p(75), p(10), Fail, Pass}, {p(0), p(74), Pass, NeedsLook}, {nil, p(80), Fail, NeedsLook},
		{p(-1), p(0), NeedsLook, Fail}, {nil, nil, NeedsLook, NeedsLook},
	} {
		v := Evaluate(loss(tc.fcf, tc.ocf))
		for name, want := range map[string]string{"payout": tc.payout, "cover": tc.cover} {
			c := checkOf(t, v, name)
			if c.Status != want || c.Limit == "" {
				t.Errorf("fcf %v ocf %v: %+v, want %s", tc.fcf, tc.ocf, c, want)
			}
		}
	}
}
