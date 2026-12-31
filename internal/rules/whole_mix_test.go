package rules

// whole_mix_test.go - every printed figure of the check on one made-up mix, against figures worked out
// apart from this code from the documented rules: the income split, the fees, the ten-year path and the
// switch to income. The weights add to 80, one line buys in another currency than it pays in, one pays nothing.

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
)

// useStrategy changes the test strategy for one test.
func useStrategy(t *testing.T, change func(*pack.Strategy)) {
	t.Helper()
	s := packtest.Set()
	change(&s.Strategy)
	pack.Use(s)
	t.Cleanup(packtest.Activate)
}

func wholeMix() Allocation {
	return Allocation{StartAmount: 500_000, Monthly: 4000, Years: 12, StartYear: 2031,
		Switch: &SwitchParams{Years: []int{8, 12}, BondCapPct: p(5), BondYieldsPct: []float64{3.5}, TargetMonthly: 6000, HigherMonthly: 6000},
		Lines: []Line{
			{Ticker: "USDS", Kind: KindStock, WeightPct: 24, YieldPct: p(4), DividendGrowthPct: p(6), PriceGrowthPct: p(5), Country: "US", DividendCurrency: "usd", TradingCurrency: "USD"},
			{Ticker: "HOMS", Kind: KindStock, WeightPct: 16, YieldPct: p(6), DividendGrowthPct: p(2), Country: "ZZ", DividendCurrency: "XTS", TradingCurrency: "XTS"},
			{Ticker: "INCF", Kind: KindETFDist, Bucket: "income", ISIN: "IE0000000021", WeightPct: 28, YieldPct: p(5), DividendGrowthPct: p(3), PriceGrowthPct: p(1), DividendCurrency: "USD", TradingCurrency: "EUR"},
			{Ticker: "ALLF", Kind: KindETFAcc, Bucket: "all_cap", WeightPct: 12, PriceGrowthPct: p(7), TradingCurrency: "eur"},
		}}
}

func TestEveryFigureOfTheCheck(t *testing.T) {
	r := CheckPortfolio(wholeMix(), homeFX)
	if got := fmt.Sprint(r.ETFPct, r.StockPct, *r.StartYieldPct, *r.StartNetYieldPct, *r.DividendGrowthPct, r.PriceGrowthPct, *r.MonthlyFeePct); got != "50 50 4.15 3.85 3.39 3.7 0.17" {
		t.Errorf("totals %s", got)
	}
	if got := fmt.Sprint(r.IncomeByCurrency, r.ETFCurrencies); got != "map[USD:68.83 XTS:31.17] [EUR]" {
		t.Errorf("currencies %s", got)
	}
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "weights add to 80.00%") {
		t.Errorf("notes %q", r.Notes)
	}
	var lines []string
	for _, l := range r.Lines {
		yield, share := "-", "-"
		if l.YieldPct != nil {
			yield = fmt.Sprint(*l.YieldPct)
		}
		if l.IncomeSharePct != nil {
			share = fmt.Sprint(*l.IncomeSharePct)
		}
		lines = append(lines, fmt.Sprint(l.Ticker, " ", l.Kind, " ", l.WeightPct, " yield ", yield, " wht ", l.WithholdingPct, " net ", *l.NetYieldPct, " income ", share, " ", l.Currency, " buy ", l.MonthlyBuy, " fee ", *l.FeePct))
	}
	want := []string{
		"USDS stock 30 yield 4 wht 25 net 3 income 23.38 usd buy 1200 fee 0.12",
		"HOMS stock 20 yield 6 wht 0 net 6 income 31.17 XTS buy 800 fee 0.68",
		"INCF etf_dist 35 yield 5 wht 0 net 5 income 45.45 USD buy 1400 fee 0",
		"ALLF etf_acc 15 yield - wht 0 net 0 income -  buy 600 fee 0",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("lines\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if n := strings.Join(r.Lines[2].Notes, " "); !strings.Contains(n, "pays USD, trades in EUR") {
		t.Errorf("INCF notes %q", n)
	}
	for _, i := range []int{0, 1, 3} {
		if len(r.Lines[i].Notes) != 0 {
			t.Errorf("%s notes %q", r.Lines[i].Ticker, r.Lines[i].Notes)
		}
	}
	// No fund trades in USD, so that income pays the FX cost; XTS goes back into its own stock at none.
	if !slices.Equal(r.Reinvest, []string{"USD dividends are reinvested into INCF after FX (0.40% cost): no line trades in USD", "XTS dividends are reinvested into HOMS"}) {
		t.Errorf("reinvest %q", r.Reinvest)
	}
}

func TestEveryFigureOfThePath(t *testing.T) {
	r := CheckPortfolio(wholeMix(), homeFX)
	for i, want := range map[int]string{ // year, paid in, value, real value, income, a month, forward, yields on cost: all money, start money, no reinvestment
		0:  "2031 548000 587483 569266 20161 1680 22861 4.17 4.19 3.98 20161",
		9:  "2040 980000 1755241 1280972 67815 5651 74962 7.65 8.99 5.43 67815",
		11: "2042 1076000 2143246 1468641 84854 7071 93674 8.71 10.7 5.83 84854",
	} {
		y := r.Path[i]
		if got := fmt.Sprintf("%d %.0f %.0f %.0f %.0f %.0f %.0f %v %v %v %.0f", y.Year, y.Contributed, y.Value, y.RealValue, y.NetIncome, y.MonthlyIncome, y.ForwardNet,
			y.YoCPct, y.CohortYoCPct, y.PlainYoCPct, y.Reinvested); got != want {
			t.Errorf("row %d\n%s\nwant\n%s", i, got, want)
		}
	}
	if c := ruleOf(t, r, "yoc_year_10"); c.Status != Pass || !strings.Contains(c.Detail, "year 2040 (year 10 of the path) net yield on the start money 8.99% (target 8%); on all money paid in 7.65%") {
		t.Errorf("%+v", c)
	}
}

func TestEveryFigureOfTheSwitch(t *testing.T) {
	a := wholeMix()
	for glide, want := range map[int][]string{ // monthly, after, year; paid in, value, real, sold, glided, bonds, stocks, funds, FX, a month before, after, after in today's money; yields; growth
		0: {
			"4000 8 2039: 884000 1422862 1105924 112902 0 71143 18791 22967 360 4955 5336 4147 7.24 8.14 3.29",
			"4000 12 2043: 1076000 2143246 1468641 166179 0 107162 26557 32459 535 7806 8375 5739 9.34 11.46 3.26",
			"6000 8 2039: 1076000 1684396 1309202 133915 0 84220 22363 27333 426 5857 6309 4903 7.04 8.14 3.3",
			"6000 12 2043: 1364000 2607964 1787085 202816 0 130398 32588 39830 652 9480 10175 6972 8.95 11.46 3.27",
		},
		2: {
			"4000 8 2039: 884000 1423354 1106306 29222 72269 29222 0 0 247 5294 5379 4181 7.3 8.23 3.36",
			"4000 12 2043: 1076000 2144364 1469407 42515 108253 42515 0 0 365 8339 8463 5799 9.44 11.6 3.33",
			"6000 8 2039: 1076000 1684969 1309647 34991 84469 34991 0 0 292 6253 6354 4939 7.09 8.23 3.36",
			"6000 12 2043: 1364000 2609316 1788011 52182 131005 52182 0 0 445 10125 10277 7042 9.04 11.6 3.34",
		},
	} {
		a.Switch.GlideYears = glide
		sw := CheckPortfolio(a, homeFX).Switch
		var got []string
		for _, x := range sw.Rows {
			got = append(got, fmt.Sprintf("%.0f %d %d: %.0f %.0f %.0f %.0f %.0f %.0f %.0f %.0f %.0f %.0f %.0f %.0f %v %v %v", x.Monthly, x.AfterYears, x.Year, x.Contributed, x.Value, x.RealValue,
				x.Sold, x.Glided, x.Bonds, x.ToStocks, x.ToIncomeFunds, x.FXCost, x.MonthlyBefore, x.MonthlyIncome, x.MonthlyIncomeReal, x.YoCPct, x.StartMoneyYoCPct, x.Growth10Pct))
			if x.GrowthStatus != Pass { // every row grows faster than the 3.2% inflation
				t.Errorf("growth %+v", x)
			}
			if gap := x.MonthlyIncome - 6000; x.TargetGap < gap-1 || x.TargetGap > gap+1 {
				t.Errorf("gap to the target %v, want %v", x.TargetGap, gap)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("glide %d\n%s\nwant\n%s", glide, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if has := strings.Contains(strings.Join(sw.Notes, " "), "at each of the 2 year ends before the switch and at the switch, 23.4% of the growth holdings is sold (55% in all)"); has != (glide > 0) {
			t.Errorf("glide %d notes %q", glide, sw.Notes)
		}
	}
}

// The first switch whose income reaches the target, in future and in today's money, and what is said
// when none does within the 40 years searched.
func TestWhenTheTargetIsReached(t *testing.T) {
	a := wholeMix()
	say := func(target float64) string {
		a.Switch.TargetMonthly = target
		var out []string
		for _, x := range CheckPortfolio(a, homeFX).Switch.Reach {
			s := fmt.Sprintf("%.0f at %v%%:", x.Monthly, x.BondYieldPct)
			if x.Year != nil {
				s += fmt.Sprintf(" %d after %d", *x.Year, *x.AfterYears)
			}
			if x.RealYear != nil {
				s += fmt.Sprintf(", real %d after %d", *x.RealYear, *x.RealAfterYears)
			}
			out = append(out, s+x.Note)
		}
		return strings.Join(out, "; ")
	}
	for target, want := range map[float64]string{
		6000:    "4000 at 3.5%: 2041 after 10, real 2044 after 13; 6000 at 3.5%: 2039 after 8, real 2042 after 11",
		999_999: "4000 at 3.5%:not reached within 40 years",
	} {
		if got := say(target); !strings.HasPrefix(got, want) {
			t.Errorf("target %v: %s, want %s", target, got, want)
		}
	}
	// 40 years reach 183,433 a month, which is 52,034 in today's money; the next year would reach 57,284.
	if got := say(54_000); !strings.Contains(got, "4000 at 3.5%: 2061 after 30in today's money not reached within 40 years") {
		t.Error(got)
	}
	if got := say(52_000); !strings.Contains(got, ", real 2071 after 40; 6000") {
		t.Error(got)
	}
}
