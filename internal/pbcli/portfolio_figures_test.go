package pbcli

// portfolio_figures_test.go - what pb portfolio check and solve read into a line before any rule
// runs: which file a figure comes from, that a stated figure is never replaced, the fees in another
// currency, the switch flags, and the two tables the investor reads. All names and numbers are made up.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
)

// lineText is the part of a filled line that comes from data/.
func lineText(l rules.Line) string {
	return strings.Join([]string{l.Kind, opt(l.YieldPct), opt(l.DividendGrowthPct), opt(l.PriceGrowthPct), l.Country, l.ISIN,
		l.DividendCurrency, l.TradingCurrency, l.Name, l.Group, fmt.Sprint(l.REIT), opt(l.ExcludedPct)}, "|")
}

func TestALineIsFilledFromTheDataAndNeverOverwritten(t *testing.T) {
	s := packtest.Set()
	s.Strategy.ExcludedTickers = map[string]string{"NOPE": "made up", "NADA": "made up"}
	s.Strategy.PriceGrowthPct, s.Strategy.ProjectionGrowthHaircut, s.Strategy.ProjectionGrowthCapPct = ptr(5), nil, nil
	pack.Use(s)
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	writeData(t, data, map[string]string{
		"watchlist.yaml": "items:\n- {ticker: tsta, kind: stock, currency: EUR, isin: XX0000000001, country: DE}\n- {ticker: BOTH, kind: stock}\n- {ticker: ODDK, kind: other}\n",
		"stocks/TSTA/derived.yaml": "ticker: TSTA\nname: Test A\nyield_pct: 4\ncountry: US\nisin: XX0000000009\ndividend_currency: USD\n" +
			"dividend_growth_pct: {10y: 6, 5y: 7, 3y: 8}\nrules: {group: GOAT, reit: true}\n",
		"stocks/TSTB/derived.yaml": "ticker: TSTB\nname: Test B\nyield_pct: 3\ncountry: US\nisin: XX0000000002\ndividend_currency: USD\ndividend_growth_pct: {10y: 9, 5y: 7, 3y: 2}\nrules: {group: Yielder}\n",
		"stocks/BOTH/x":            "", "etfs/BOTH/x": "", "stocks/TWOF/x": "", "etfs/TWOF/x": "",
		"etfs/FDST/broker.yaml":         "instrument: {symbol: FDST, currency: GBP}\nfund: {distribution_policy: Distributing, yield_pct: 3, dividend_currency: USD, top_holdings: [{name: NOPE, pct: 4}, {name: ' nada ', pct: 1.5}, {name: FINE, pct: 9}]}\n",
		"etfs/FACC/broker.yaml":         "instrument: {symbol: FACC, currency: EUR}\nfund: {distribution_policy: Accumulating, top_holdings: []}\n",
		"etfs/FNAM/financial_data.yaml": "name: Test World UCITS ETF INC-USD\n", "etfs/FNAM/broker.yaml": "instrument: {symbol: FNAM, currency: GBP}\n",
		"etfs/FTRD/financial_data.yaml": "name: Test World UCITS ETF\n",
	})
	e := &env{data: data}
	w := ptr(1)
	for _, tc := range []struct {
		name string
		line rules.Line
		want string
	}{
		// The watchlist's listing first, then derived.yaml; the growth is the lowest of the windows.
		{"a stock from its files", rules.Line{Ticker: "TSTA"}, "stock|4|6|5|DE|XX0000000001|USD|EUR|Test A|GOAT|true|-"},
		{"a stock off the watchlist", rules.Line{Ticker: "TSTB"}, "stock|3|2|5|US|XX0000000002|USD|USD|Test B|Yielder|false|-"},
		{"a stock whose mix states it all", rules.Line{Ticker: "TSTA", YieldPct: w, DividendGrowthPct: w, PriceGrowthPct: w, Country: "GB", ISIN: "XX1", DividendCurrency: "SEK", TradingCurrency: "SEK", Name: "Mine", Group: "Growth"},
			"stock|1|1|1|GB|XX1|SEK|SEK|Mine|Growth|true|-"},
		{"a fund from its broker file", rules.Line{Ticker: "FDST", Kind: "etf"}, "etf_dist|3|-|5|||USD|GBP|||false|5.5"},
		{"a fund whose mix states it all", rules.Line{Ticker: "FDST", Kind: "etf", YieldPct: w, DividendCurrency: "EUR", TradingCurrency: "EUR", ExcludedPct: w}, "etf_dist|1|-|5|||EUR|EUR|||false|1"},
		{"an accumulating fund stated as distributing", rules.Line{Ticker: "FACC", Kind: "etf_dist"}, "etf_acc|-|-|5||||EUR|||false|-"},
		{"a fund with its currency in the name", rules.Line{Ticker: "FNAM", Kind: "etf"}, "etf_dist|-|-|5|||USD||||false|-"},
		{"a fund with only a trading currency", rules.Line{Ticker: "FTRD", Kind: "etf", TradingCurrency: "eur"}, "etf_dist|-|-|5|||EUR|eur|||false|-"},
		{"a fund with no currency anywhere", rules.Line{Ticker: "FTRD", Kind: "etf"}, "etf_dist|-|-|5|||||||false|-"},
		{"both folders: the watchlist decides", rules.Line{Ticker: "BOTH", Kind: "etf"}, "stock|-|-|5|||||||false|-"},
		{"both folders, no watchlist: the mix decides", rules.Line{Ticker: "TWOF", Kind: "etf"}, "etf_dist|-|-|5|||||||false|-"},
		{"a watchlist kind nobody knows: the mix decides", rules.Line{Ticker: "ODDK", Kind: "acc"}, "etf_acc|-|-|5|||||||false|-"},
		{"a word nobody knows for a fund", rules.Line{Ticker: "FTRD", Kind: "widget"}, "etf_dist|-|-|5|||||||false|-"},
	} {
		got := e.fill(rules.Allocation{Lines: []rules.Line{tc.line}}).Lines[0]
		if s := lineText(got); s != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, s, tc.want)
		}
		if assumed := got.CurrencyBasis != ""; assumed != (tc.name == "a fund with only a trading currency") {
			t.Errorf("%s: currency basis %q", tc.name, got.CurrencyBasis)
		}
		if noted := strings.Contains(got.KindBasis, "checked as a"); noted != (tc.name == "a word nobody knows for a fund" || strings.Contains(tc.name, "the watchlist decides")) {
			t.Errorf("%s: kind basis %q", tc.name, got.KindBasis)
		}
	}
	// The mix's own price growth goes before the strategy's.
	if l := e.fill(rules.Allocation{PriceGrowthPct: 7, Lines: []rules.Line{{Ticker: "TSTB"}}}).Lines[0]; opt(l.PriceGrowthPct) != "7" {
		t.Errorf("price growth %s, want the mix's 7", opt(l.PriceGrowthPct))
	}
	// A strategy that excludes nothing states no excluded share.
	packtest.Activate()
	s = packtest.Set()
	s.Strategy.ExcludedTickers = nil
	pack.Use(s)
	if l := e.fill(rules.Allocation{Lines: []rules.Line{{Ticker: "FDST"}}}).Lines[0]; l.ExcludedPct != nil {
		t.Errorf("excluded %s with no excluded names", opt(l.ExcludedPct))
	}
}

func TestShareClassCurrency(t *testing.T) {
	for name, want := range map[string]string{
		"Test ETF INC-USD": "USD", "Test ETF (EUR) Distributing": "EUR", "Test ETF Accum A GBP": "GBP", "Test ETF usd) dist": "USD",
		"Test USD Bond ETF": "", "Test ETF": "",
	} {
		if got := shareClassCurrency(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestTheSwitchFlagsGoOverTheMixsBlock(t *testing.T) {
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	mix := filepath.Join(data, "mix.yaml")
	const lines = "start_amount: 10000\nmonthly: 100\nlines:\n- {ticker: TSTA, kind: stock, weight_pct: 50, yield_pct: 4, dividend_growth_pct: 5, country: US, dividend_currency: XTS, group: GOAT}\n" +
		"- {ticker: TETA, kind: etf_acc, weight_pct: 50, trading_currency: XTS}\n"
	params := func(args ...string) string {
		t.Helper()
		var r rules.Report
		if err := json.Unmarshal([]byte(run(t, data, append([]string{"portfolio", "check", mix, "--out", "/dev/null"}, args...)...)), &r); err != nil {
			t.Fatal(err)
		}
		if r.Switch == nil {
			return "no switch"
		}
		p := r.Switch.Params
		return fmt.Sprintf("%v sell %s bonds %s at %v stocks %s glide %d target %g higher %g", p.Years, opt(p.SellPct), opt(p.BondCapPct), p.BondYieldsPct, opt(p.StockSharePct), p.GlideYears, p.TargetMonthly, p.HigherMonthly)
	}
	writeFile(t, mix, lines+"switch: {years: [12], sell_pct: 90, bond_cap_pct: 25, bond_yields_pct: [4], stock_share_pct: 60, glide_years: 1, target_monthly: 700, higher_monthly: 300}\n")
	if got, want := params(), "[12] sell 90 bonds 25 at [4] stocks 60 glide 1 target 700 higher 300"; got != want {
		t.Errorf("the mix's own block: %s, want %s", got, want)
	}
	all := []string{"--switch-years", "8", "--switch-sell-pct", "80", "--bond-cap-pct", "10", "--bond-yield", "3", "--switch-stock-share-pct", "40", "--glide-years", "2", "--target-monthly", "500", "--higher-monthly", "200"}
	want := "[8] sell 80 bonds 10 at [3] stocks 40 glide 2 target 500 higher 200"
	if got := params(all...); got != want {
		t.Errorf("every flag over the block: %s, want %s", got, want)
	}
	// Each flag alone is enough to ask for the switch, and changes only its own input.
	base := map[string]string{}
	writeFile(t, mix, lines+"switch: {years: [10]}\n")
	base["block"] = params()
	writeFile(t, mix, lines)
	for i := 0; i < len(all); i += 2 {
		got := params(all[i], all[i+1])
		if got == "no switch" || got == base["block"] && all[i] != "--switch-years" {
			t.Errorf("%s %s alone: %s", all[i], all[i+1], got)
		}
	}
}

func TestTheChecksPageShowsItsTables(t *testing.T) {
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	mix := filepath.Join(data, "mix.yaml")
	writeFile(t, mix, `start_amount: 10000
monthly: 100
lines:
- {ticker: TSTA, kind: stock, weight_pct: 60, yield_pct: 4, withholding_pct: 25, dividend_growth_pct: 5, price_growth_pct: 5, dividend_currency: XTS}
- {ticker: TETA, kind: etf_dist, weight_pct: 40, yield_pct: 3, withholding_pct: 0, dividend_growth_pct: 2, price_growth_pct: 4, dividend_currency: XTS, trading_currency: XTS}
switch: {years: [10], sell_pct: 100, bond_cap_pct: 20, bond_yields_pct: [4], stock_share_pct: 50, target_monthly: 500}
`)
	md := run(t, data, "portfolio", "check", mix, "--md", "--out", "/dev/null")
	for _, want := range []string{
		"ETFs 40.0% · stocks 60.0% · start yield 3.60% (net 3.00%)", // 0.6 × 4 + 0.4 × 3; net 0.6 × 3 + 0.4 × 3
		"| TSTA | stock | 60.0 | 4.00 | 25 | 3.00 | 60.0 | XTS |",
		"| Income currency | Share % |\n|---|---|\n| XTS | 100.0 |\n",
		"| Year | Paid in | Value | Net income / month |", "### Switch to income\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("lacks %q in\n%s", want, md)
		}
	}
}

func TestTheFeesOfAMixInAnotherCurrency(t *testing.T) {
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	const body = "start_amount: %g\nmonthly: %g\ncurrency: %s\nlines:\n- {ticker: TSTA, kind: stock, weight_pct: 100, yield_pct: 4, withholding_pct: 0, dividend_currency: USD, trading_currency: USD}\n"
	writeData(t, data, map[string]string{
		"home.yaml": fmt.Sprintf(body, 20000.0, 2000.0, "XTS"), "usd.yaml": fmt.Sprintf(body, 10000.0, 1000.0, "usd"), "sek.yaml": fmt.Sprintf(body, 10000.0, 1000.0, "SEK"),
		"macro.yaml": "fx:\n- {pair: USD/XTS, rate: 2}\n",
	})
	fee := func(f string) *float64 {
		t.Helper()
		var r rules.Report
		if err := json.Unmarshal([]byte(run(t, data, "portfolio", "check", filepath.Join(data, f), "--out", "/dev/null")), &r); err != nil {
			t.Fatal(err)
		}
		return r.Lines[0].FeePct
	}
	home, usd := fee("home.yaml"), fee("usd.yaml")
	if home == nil || usd == nil || *home <= 0 || opt(home) != opt(usd) {
		t.Errorf("1000 USD a month at 2 XTS costs %s%%, the same money in XTS %s%%", opt(usd), opt(home))
	}
	if sek := fee("sek.yaml"); sek != nil && opt(sek) == opt(home) {
		t.Errorf("a currency with no rate was priced: %s%%", opt(sek))
	}
}

func TestSolveTakesItsGoalFloorAndMarginFromTheFlags(t *testing.T) {
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	writeFile(t, filepath.Join(data, "profile", "strategy.yaml"), "weight_cap_pct: 40\n")
	in := filepath.Join(data, "solve_mix.yaml")
	// TZER states a weight of 0: no target, so the floor alone places it.
	writeFile(t, in, "goal: net_yield\nmin_pct: 1\nlines:\n- {ticker: TSTA, kind: stock, weight_pct: 60, yield_pct: 4, withholding_pct: 0, price_growth_pct: 1}\n"+
		"- {ticker: TSTB, kind: stock, target_pct: 39, yield_pct: 3, withholding_pct: 0, price_growth_pct: 9}\n- {ticker: TSTC, kind: stock, yield_pct: 5, withholding_pct: 0, price_growth_pct: 2}\n- {ticker: TZER, kind: stock, weight_pct: 0, yield_pct: 1, withholding_pct: 0, price_growth_pct: 3}\n")
	solve := func(args ...string) rules.SolveResult {
		t.Helper()
		var doc struct{ Solve rules.SolveResult }
		if err := json.Unmarshal([]byte(run(t, data, append([]string{"portfolio", "solve", in}, args...)...)), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Solve.Status != "optimal" {
			t.Fatalf("%v: %+v", args, doc.Solve)
		}
		return doc.Solve
	}
	r := solve("--margin", "0")
	if !strings.Contains(r.Goal, "then the highest net yield") || r.Lines[0].WeightPct != 40 || opt(r.Lines[0].TargetPct) != "60" || r.Lines[3].TargetPct != nil || r.Lines[3].WeightPct != 1 {
		t.Errorf("the file's own: %+v", r)
	}
	if r := solve("--margin", "2"); r.Lines[0].WeightPct != 38 || r.MarginPct != 2 {
		t.Errorf("margin 2 under a cap of 40: %+v", r.Lines[0])
	}
	if r := solve("--goal", "price_growth", "--min-pct", "5"); !strings.Contains(r.Goal, "then the highest weighted price growth") || r.Lines[3].WeightPct < 5 || r.Lines[2].WeightPct < 5 {
		t.Errorf("--goal and --min-pct: %s %+v", r.Goal, r.Lines)
	}
	if _, err := runAny(t, data, "portfolio", "solve", in, "--goal", "luck"); err == nil || !strings.Contains(err.Error(), `goal "luck"`) {
		t.Errorf("an unknown goal: %v", err)
	}
	out := filepath.Join(data, "allocation_mix.yaml")
	if md := run(t, data, "portfolio", "solve", in, "--md", "--margin", "0", "--out", out); !strings.Contains(md, "| TSTA | stock | 60.00 |") || !strings.Contains(md, "| 40.00 | 4.00 | 1 | the inputs: yield_pct |") || !strings.Contains(md, "Wrote "+out) {
		t.Errorf("--md:\n%s", md)
	}
}

func TestMonthlyClosesTakeTheLastDayAndTheConnectorFirst(t *testing.T) {
	var d seriesDossier
	d.Price.MonthlyCloses = map[string]float64{"2030-02": 8, "2030-01": 7}
	s := seriesFile(t, "price_history:\n  source: Test Connector\n  interval: day\n  closes:\n  - {date: '2030-02-10', close: 3}\n  - {date: '2030-01-31', close: 2}\n  - {date: '2030-01-15', close: 1}\n  - {date: '2030', close: 99}\n")
	got, src := lineCloses(d, s)
	if fmt.Sprint(got) != "[{2030-01 2} {2030-02 3}]" || src != "broker.yaml price_history (Test Connector, adjusted: unknown)" {
		t.Errorf("connector: %v %q", got, src)
	}
	got, src = lineCloses(d, seriesFile(t, "price_history: {source: Test Connector, closes: []}\n"))
	if fmt.Sprint(got) != "[{2030-01 7} {2030-02 8}]" || src != "financial_data.yaml price.monthly_closes" {
		t.Errorf("an empty connector series: %v %q", got, src)
	}
	if got, src = lineCloses(seriesDossier{}, seriesBroker{}); got != nil || src != "" {
		t.Errorf("no series: %v %q", got, src)
	}
}

func seriesFile(t *testing.T, body string) (b seriesBroker) {
	t.Helper()
	data := t.TempDir()
	writeData(t, data, map[string]string{"b.yaml": body})
	if _, err := (&env{data: data}).readYAML(&b, "b.yaml"); err != nil {
		t.Fatal(err)
	}
	return b
}
