package pbcli

// scenario_figures_test.go - pb scenario's table for a made-up USD name against the same columns
// calculated apart from this program, and where a fund's start values come from.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
)

const macroFigures = "as_of: \"2030-03-01\"\nfx:\n- {pair: USD/XTS, rate: 1.6, as_of: \"2030-02-28\"}\n"

// Price 50 USD, dividend 2, 25% withheld, fair value 60, 1.6 XTS a dollar and 0.4% to convert.
const scenarioTable = `
| bull (g 6%, price 8%) | 0 | 50.00 | 2.0000 | 4.00 | 3.00 | 0.00 | 0.0 | – | 80.00 | 2.98 | 0.00 | -0.8 |
|  | 1 | 54.00 | 2.0000 | 4.00 | 3.00 | 1.50 | 11.0 | 11.00 | 86.40 | 2.98 | 2.39 | 10.1 |
|  | 3 | 62.99 | 2.2472 | 4.49 | 3.37 | 4.78 | 35.5 | 10.66 | 100.78 | 3.34 | 7.61 | 34.4 |
|  | 5 | 73.47 | 2.5250 | 5.05 | 3.79 | 8.46 | 63.8 | 10.37 | 117.55 | 3.76 | 13.47 | 62.5 |
|  | 7 | 85.69 | 2.8370 | 5.67 | 4.26 | 12.59 | 96.6 | 10.14 | 137.11 | 4.23 | 20.06 | 95.0 |
| bear (g 1%, price -3%, cut 40% in y3) | 0 | 50.00 | 2.0000 | 4.00 | 3.00 | 0.00 | 0.0 | – | 80.00 | 2.98 | 0.00 | -0.8 |
|  | 1 | 48.50 | 2.0000 | 4.00 | 3.00 | 1.50 | 0.0 | 0.00 | 77.60 | 2.98 | 2.39 | -0.8 |
|  | 3 | 45.63 | 1.2241 | 2.45 | 1.84 | 3.93 | -0.9 | -0.30 | 73.01 | 1.83 | 6.27 | -1.7 |
|  | 5 | 42.94 | 1.2487 | 2.50 | 1.87 | 5.80 | -2.5 | -0.51 | 68.70 | 1.86 | 9.24 | -3.3 |
|  | 7 | 40.40 | 1.2738 | 2.55 | 1.91 | 7.70 | -3.8 | -0.55 | 64.64 | 1.89 | 12.27 | -4.6 |
| revert (g 4%, price 5%, to fair value in 3y) | 0 | 50.00 | 2.0000 | 4.00 | 3.00 | 0.00 | 0.0 | – | 80.00 | 2.98 | 0.00 | -0.8 |
|  | 1 | 53.13 | 2.0000 | 4.00 | 3.00 | 1.50 | 9.3 | 9.30 | 85.01 | 2.98 | 2.39 | 8.4 |
|  | 3 | 60.00 | 2.1632 | 4.33 | 3.24 | 4.68 | 29.4 | 8.97 | 96.00 | 3.21 | 7.46 | 28.3 |
|  | 5 | 66.15 | 2.3397 | 4.68 | 3.51 | 8.12 | 48.5 | 8.23 | 105.84 | 3.48 | 12.95 | 47.4 |
|  | 7 | 72.93 | 2.5306 | 5.06 | 3.80 | 11.85 | 69.6 | 7.84 | 116.69 | 3.77 | 18.88 | 68.2 |
`

func TestTheScenarioTable(t *testing.T) {
	e, out := scenarioEnv(t, `as_of: "2030-03-10"
ticker: TSTB
price: 50
price_currency: USD
yield_pct: 4
dividend_growth_pct: {3y: 3, 10y: 5}
human_view: {fair_value: 60, currency: USD, fair_value_in_price_currency: 60}
yoc_path: {net_yield_pct: 3, growth_pct: 2.25, growth_basis: made up}
rules: {withholding: {country: US, rate_pct: 25, tier: B}}
`, "price_currency: USD\ndividend_history: {currency: usd, ttm_per_share: 2}\n")
	os.WriteFile(filepath.Join(e.data, "macro.yaml"), []byte(macroFigures), 0o644)
	f := filepath.Join(e.data, "in.yaml")
	os.WriteFile(f, []byte(`years: 7
names:
- ticker: TSTB
  cases:
    revert: {div_growth: 4, price_cagr: 5, revert_years: 3}
    bear: {div_growth: 1, price_cagr: -3, cut_year: 3, cut_pct: 40}
    bull: {div_growth: 6, price_cagr: 8}
`), 0o644)
	e.md = true
	if err := runScenarioCmd(t, e, "--file", f); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, scenarioTable) {
		t.Errorf("want%sgot\n%s", scenarioTable, got)
	}
	for _, want := range []string{"dividend per share 2 usd", "withholding 25%", "derived.yaml dividend_growth_pct.3y 3; derived.yaml dividend_growth_pct.10y 5; derived.yaml human_view.fair_value 60 USD", "yoc_path: growth_pct 2.25 (made up), net yield 3%"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	// --years on the command line wins over the file's.
	out.Reset()
	if err := runScenarioCmd(t, e, "--file", f, "--years", "4"); err != nil || !strings.Contains(out.String(), "|  | 4 |") || strings.Contains(out.String(), "|  | 5 |") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestAnImpossibleCaseIsRefused(t *testing.T) {
	for c, want := range map[string]string{
		"div_growth=-100,price_cagr=1":                       "-100%",
		"div_growth=1,price_cagr=-100":                       "-100%",
		"div_growth=-99,price_cagr=-99":                      "",
		"div_growth=1,price_cagr=1,cut_pct=101,cut_year=1":   "0..100",
		"div_growth=1,price_cagr=1,cut_pct=-1,cut_year=1":    "0..100",
		"div_growth=1%,price_cagr=1,cut_pct=100,cut_year=10": "",
		"div_growth=1,price_cagr=1,cut_pct=10":               "cut_year 0",
		"div_growth=1,price_cagr=1,cut_pct=10,cut_year=11":   "cut_year 11",
		"div_growth=1,price_cagr=1,revert_years=-1":          "revert_years -1",
		"div_growth=1,price_cagr=1,revert_years=11":          "revert_years 11",
		"div_growth=1,price_cagr=1,revert_years=10":          "",
		"price_cagr=1":                 "both needed",
		"div_growth=much,price_cagr=1": "not a number",
		"div_growth":                   "not key=value",
	} {
		name, sc, err := parseCase(" Base :" + c)
		if err == nil {
			err = sc.check(name, 10)
		}
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", c, err, want)
		}
	}
	if _, _, err := parseCase("div_growth=1,price_cagr=1"); err == nil {
		t.Error("a case with no name")
	}
}

func TestWhereAStocksStartValuesComeFrom(t *testing.T) {
	for name, tc := range map[string]struct{ derived, financial, want string }{
		"only the dossier": {"", "price_currency: XTS\nprice: {current: 80, price_as_of: x}\ndividend_history: {currency: XTS, ttm_per_share: 3}\n", "80 XTS dps 3 gaps 1"},
		"no price":         {"price_currency: XTS\n", "price: {current: 0}\n", "no price"},
		"no dividend":      {"price: 80\nprice_currency: XTS\nrules: {withholding: {country: US, rate_pct: 25}}\n", "", "80 XTS dps - gaps 1"},
		"a yield only":     {"price: 80\nprice_currency: XTS\nyield_pct: 2.5\nrules: {withholding: {country: US, rate_pct: 25}}\n", "", "80 XTS dps 2 gaps 0"},
		"no rate":          {"price: 80\nprice_currency: SEK\nyield_pct: 2.5\nrules: {withholding: {country: US, rate_pct: 25}}\n", "", "80 SEK dps 2 gaps 1"},
	} {
		e, _ := scenarioEnv(t, tc.derived, tc.financial)
		g := 0.0
		o, err := e.runScenario("tstb", map[string]ScenarioCase{"base": {DivGrowth: &g, PriceCAGR: &g}}, 1)
		got := ""
		if err != nil {
			got = err.Error()
		} else {
			dps := "-"
			if o.DPS != nil {
				dps = gnum(o.DPS.Value)
			}
			got = fmt.Sprintf("%g %s dps %s gaps %d", o.Price.Value, o.Price.Currency, dps, len(o.Gaps))
		}
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q (%v)", name, got, tc.want, o.Gaps)
		}
	}
}

func TestWhereAFundsStartValuesComeFrom(t *testing.T) {
	const line = "instrument: {symbol: TSTF, currency: USD}\n"
	price := "isin: IE0000000001\ncurrency: USD\nprice: {current: 50, price_as_of: \"2030-03-01\"}\n"
	for name, tc := range map[string]struct{ financial, brokers, returns, want, gap string }{
		"the broker's yield":       {price, line + "fund: {isin: IE0000000001, yield_pct: 3}\n", "yield_pct: 4\n", "50 USD dps 1.5 withheld 0", ""},
		"the returns file's":       {price, "", "yield_pct: 4\ndividend_growth_pct: {5y: 6}\n", "50 USD dps 2 withheld 0", ""},
		"nothing":                  {price, line, "", "50 USD dps - withheld 0", "no distributions or yield"},
		"an accumulating fund":     {price, line + "fund: {isin: IE0000000001, distribution_policy: Accumulating, yield_pct: 3}\n", "", "50 USD dps - withheld 0", "accumulating"},
		"two share classes":        {price, line + "fund: {isin: LU0000000001, yield_pct: 3}\n", "", "50 USD dps 1.5 withheld 0", "two share classes"},
		"another line":             {price, "instrument: {symbol: TSTG, currency: EUR}\nfund: {yield_pct: 3}\n", "", "50 USD dps 1.5 withheld 0", "trades the TSTG line in EUR"},
		"a domicile with no rate":  {strings.Replace(price, "IE", "AU", 1), line + "fund: {yield_pct: 3}\n", "", "50 USD dps 1.5 withheld -", "no fund withholding"},
		"the connector's closes":   {"", line + "price_history: {line: {currency: GBP}, closes: [{date: \"2030-01-05\", close: 40}, {date: \"2030-02-05\", close: 44}, {date: \"2030-01-20\", close: 42}]}\nfund: {isin: IE0000000001, yield_pct: 5}\n", "", "44 GBP dps 2.2 withheld 0", "another listing"},
		"no price":                 {"isin: IE0000000001\n", line, "", "no price", ""},
		"distributions in another": {price, line + "dividend_payments: {payments: [{ex_date: \"2029-06-01\", per_share: 1, currency: USD}, {ex_date: \"2029-07-01\", per_share: 9, currency: EUR}]}\n", "", "50 USD dps 1 withheld 0", "1 distributions of the last 12 months are in another currency"},
	} {
		e, _ := scenarioEnv(t, "", "")
		dir := filepath.Join(e.data, "etfs", "TSTF")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(e.data, "macro.yaml"), []byte(strings.Replace(macroFigures, "fx:\n", "fx:\n- {pair: GBP/XTS, rate: 2}\n", 1)), 0o644)
		for f, body := range map[string]string{"financial_data.yaml": tc.financial, "broker.yaml": tc.brokers, "returns.yaml": tc.returns} {
			if body != "" {
				os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644)
			}
		}
		o, err := e.scenarioFundStart("TSTF")
		got := ""
		if err != nil {
			got = err.Error()
		} else {
			dps, wh := "-", "-"
			if o.DPS != nil {
				dps = gnum(o.DPS.Value)
			}
			if o.WithholdingPct != nil {
				wh = gnum(o.WithholdingPct.Value)
			}
			got = fmt.Sprintf("%g %s dps %s withheld %s", o.Price.Value, o.Price.Currency, dps, wh)
		}
		gaps := strings.Join(o.Gaps, "; ")
		if !strings.Contains(got, tc.want) || !strings.Contains(gaps, tc.gap) || tc.gap == "" && err == nil && gaps != "" {
			t.Errorf("%s: %q, want %q; gaps %q, want %q", name, got, tc.want, gaps, tc.gap)
		}
	}
}

func TestDistributionsOverTheirWindows(t *testing.T) {
	now := time.Date(2030, 3, 10, 0, 0, 0, 0, time.UTC)
	pay := func(ccy string, xs ...any) *broker.DividendPayments {
		dp := &broker.DividendPayments{}
		for i := 0; i < len(xs); i += 2 {
			dp.Payments = append(dp.Payments, broker.DividendPayment{ExDate: xs[i].(string), PerShare: xs[i+1].(float64), Currency: ccy})
		}
		return dp
	}
	dp := pay("USD", "2029-03-10", 1.0, "2029-03-11", 2.0, "2030-03-10", 4.0, "2030-03-11", 8.0, "2029-08-01", -16.0)
	dp.Payments = append(dp.Payments, broker.DividendPayment{PayDate: "2029-09-01", PerShare: 32, Currency: "usd"}, broker.DividendPayment{ExDate: "2029-09-01", PerShare: 64, Currency: "EUR"})
	if sum, n, other := trailingDistributions(dp, "USD", now); sum != 38 || n != 3 || other != 1 {
		t.Errorf("a year to today: %v %d %d, want 2 + 4 + 32 and one in euros", sum, n, other)
	}
	for _, tc := range []struct {
		dp   *broker.DividendPayments
		want string
	}{
		{pay("USD", "2027-05-01", 1.0, "2029-05-01", 1.21, "2030-01-01", 9.0), "10 calendar 2027 1 to 2029 1.21 USD"},                    // this year is not whole
		{pay("USD", "2021-05-01", 0.5, "2024-05-01", 1.0, "2029-05-01", 1.61051), "10 calendar 2024 1 to 2029 1.6105 USD"},               // five years at most
		{pay("USD", "2026-11-01", 0.1, "2027-05-01", 0.5, "2027-11-01", 0.5, "2029-05-01", 1.21), "10 calendar 2027 1 to 2029 1.21 USD"}, // a short first year
		{pay("USD", "2028-11-01", 1.0, "2029-05-01", 0.5, "2029-11-01", 0.7), "20 calendar 2028 1 to 2029 1.2 USD"},                      // two years: both stay
		{pay("USD", "2029-05-01", 1.0), "-"}, {nil, "-"}, {pay("EUR", "2027-05-01", 1.0, "2029-05-01", 1.21), "-"}, {pay("USD", "2023-05-01", 1.0, "2029-05-01", 1.21), "-"},
	} {
		g, basis := distributionGrowth(tc.dp, "USD", now)
		got := "-"
		if g != nil {
			got = gnum(*g) + " " + basis
		}
		if got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}
