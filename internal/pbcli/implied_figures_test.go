package pbcli

// implied_figures_test.go - pb implied where an input is missing, negative or in another file: which
// net debt and yield are used, when a view says it has no answer instead of a number, and what the
// table shows then. Made-up names in XTS.

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// impliedText is one name's inputs, or "-" for one that is absent.
func impliedText(o ImpliedOut, keys ...string) string {
	var out []string
	for _, k := range keys {
		s := "-"
		if v := o.Inputs[k]; v != nil {
			s = gnum(v.Value)
		} else if v := o.History[k]; v != nil {
			s = gnum(v.Value)
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestImpliedPicksItsInputsAndSaysWhatIsMissing(t *testing.T) {
	withHurdle(t, ptr(10), ptr(2))
	edit := func(pairs ...string) string {
		t.Helper()
		s := impliedFinancial
		for i := 0; i < len(pairs); i += 2 {
			if !strings.Contains(s, pairs[i]) {
				t.Fatalf("no %q in the fixture", pairs[i])
			}
			s = strings.Replace(s, pairs[i], pairs[i+1], 1)
		}
		return s
	}
	const ttm = `ttm: {period: TTM, period_end: "2030-12-31", statements: {fcf: 60, net_debt: 200}}` + "\n"
	reit := []string{"sector: Consumer Staples, industry: Beverages", "sector: Real Estate, industry: REIT - Retail", "currency: XTS\nprice_currency: XTS", "currency: USD\nprice_currency: USD"}
	const affo = "ffo:\n- {period_end: \"2030-12-31\", affo_millions: 66}\n- {period_end: \"2029-12-31\", ffo_millions: 64}\n- {period_end: \"2028-12-31\", affo_millions: 54}\n"
	for _, tc := range []struct {
		name, fin, derived, edgar string
		inputs                    string // market cap, net debt, EV, FCF TTM, FCF mean, gross yield, net yield, FCF CAGR
		basis, gap                string // the FCF row looked at, and what its gap says ("" for none)
	}{
		{"everything there", impliedFinancial, impliedDerived, "", "1000 200 1200 60 51 4 3 12.47", "fcf_ttm", ""},
		{"no derived.yaml", impliedFinancial, "", "", "1000 200 1200 60 51 4 - 12.47", "fcf_ttm", ""},
		{"no TTM: the latest year's net debt, no TTM view", edit(ttm, "", "fcf: 54, net_debt: 200", "fcf: 54, net_debt: 205"), impliedDerived, "", "1000 205 1205 - 51 4 3 12.47", "fcf_ttm", "no TTM fcf"},
		{"no net debt anywhere", edit("fcf: 60, net_debt: 200", "fcf: 60", "fcf: 54, net_debt: 200", "fcf: 54"), impliedDerived, "", "1000 - - - - 4 3 12.47", "fcf", "no net_debt"},
		{"no market cap", edit(", market_cap: 1000", ""), impliedDerived, "", "- - - - - 4 3 12.47", "fcf", "no financial_data.yaml price.market_cap"},
		{"a market cap of nothing", edit("market_cap: 1000", "market_cap: 0"), impliedDerived, "", "- - - - - 4 3 12.47", "fcf", "no financial_data.yaml price.market_cap"},
		{"more net cash than market cap", edit("fcf: 60, net_debt: 200", "fcf: 60, net_debt: -1000"), impliedDerived, "", "1000 -1000 - - - 4 3 12.47", "fcf", "EV 0 (market cap + net debt) is not positive"},
		{"a year without FCF", edit("fcf: 51, ", ""), impliedDerived, "", "1000 200 1200 60 - 4 3 12.47", "fcf_avg_3y", "2 of the last 3 fiscal years have fcf"},
		{"a loss five years ago: growth from the first good year", edit("fcf: 30", "fcf: -30"), impliedDerived, "", "1000 200 1200 60 51 4 3 7.79", "fcf_ttm", ""},
		{"a loss last year: no growth figure", edit("fcf: 54", "fcf: -54"), impliedDerived, "", "1000 200 1200 60 15 4 3 -", "fcf_ttm", ""},
		{"no dividend data at all", edit("dividend_history: {currency: XTS, ttm_per_share: 2, yield: 4, cagr_5y: 6, cagr_10y: 5.5}\n", ""), "ticker: TSTC\n", "", "1000 200 1200 60 51 - - 12.47", "fcf_ttm", ""},
		{"a yield of nothing", impliedFinancial, "ticker: TSTC\nyield_pct: 0\n", "", "1000 200 1200 60 51 0 - 12.47", "fcf_ttm", ""},
		{"a property company with two years of AFFO", edit(reit...), "", affo, "1000 200 1200 - - 4 - 12.47", "affo_avg_3y", "2 of the 3 newest years have AFFO"},
	} {
		data := t.TempDir()
		files := map[string]string{"stocks/TSTC/financial_data.yaml": tc.fin}
		if tc.derived != "" {
			files["stocks/TSTC/derived.yaml"] = tc.derived
		}
		if tc.edgar != "" {
			files["stocks/TSTC/edgar.yaml"] = tc.edgar
		}
		writeData(t, data, files)
		o := impliedRun(t, data, "TSTC").Names[0]
		if got := impliedText(o, "market_cap", "net_debt", "ev", "fcf_ttm", "fcf_avg_3y", "gross_yield_pct", "net_yield_pct", "fcf_cagr_pct"); got != tc.inputs {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.inputs)
		}
		if r := rowOf(t, o, "fcf", tc.basis); tc.gap == "" && r.Gap != "" || !strings.Contains(r.Gap, tc.gap) || (r.Gap == "") != (len(r.At) == 3) {
			t.Errorf("%s: %s gap %q with %d figures, want %q", tc.name, tc.basis, r.Gap, len(r.At), tc.gap)
		}
		if gross := rowOf(t, o, "dividend", "gross_yield"); (gross.Gap != "") != (strings.Contains(tc.name, "no dividend data") || strings.Contains(tc.name, "a yield of nothing")) {
			t.Errorf("%s: the dividend row %+v", tc.name, gross)
		}
		noDerived := slices.ContainsFunc(o.Gaps, func(g string) bool { return strings.HasPrefix(g, "no derived.yaml") })
		if noDerived != (tc.derived == "") {
			t.Errorf("%s: gaps %q", tc.name, o.Gaps)
		}
		// A view with a gap prints words, never a figure.
		md := run(t, data, "implied", "TSTC", "--md")
		if tc.gap != "" && !strings.Contains(md, "| "+tc.basis+" | – | "+unavailable) {
			t.Errorf("%s: the table hides the gap\n%s", tc.name, md)
		}
	}
}

func TestImpliedTwoStageAtItsEnds(t *testing.T) {
	for _, tc := range []struct {
		cf, ev, gT, r float64
		want          string
	}{
		{100, 1716.67, 3, 9, "3"},
		{100, 1, 3, 9, "below the value at −50%"},
		{100, 1e9, 3, 9, "above the value at +100%"},
		{100, 1000, 9, 9, "not above terminal_growth_pct 9%"},
		{100, 1000, 9, 8, "not above terminal_growth_pct 9%"},
	} {
		g, gap := twoStageGrowth(tc.cf, tc.ev, tc.gT, tc.r)
		if got := opt(g) + " " + gap; g != nil && opt(g) != tc.want || g == nil && !strings.Contains(gap, tc.want) {
			t.Errorf("%+v: %s", tc, got)
		}
	}
}

func TestImpliedNamesItsWatchlistAndItsArguments(t *testing.T) {
	withHurdle(t, ptr(10), nil)
	data := t.TempDir()
	writeData(t, data, map[string]string{
		"watchlist.yaml":                  "items:\n- {ticker: TSTC, kind: stock}\n- {ticker: TETF, kind: etf}\n- {ticker: TNEW, kind: stock}\n",
		"stocks/TSTC/financial_data.yaml": impliedFinancial, "stocks/TSTC/derived.yaml": impliedDerived,
		"sc.yaml": "names:\n- {ticker: TSTC, cases: {base: {div_growth: 5}, bull: {price_cagr: 6}}}\n", "typo.yaml": "names:\n- {ticker: TSTC, casse: {}}\n",
	})
	doc := impliedRun(t, data, "--watchlist", "--scenarios", data+"/sc.yaml")
	var got []string
	for _, o := range doc.Names {
		got = append(got, fmt.Sprintf("%s %s %d rows", o.Ticker, o.Kind, len(o.Rows)))
	}
	if strings.Join(got, ", ") != "TSTC stock 4 rows, TETF etf 0 rows, TNEW stock 0 rows" || !strings.Contains(doc.Names[2].Note, "no data/stocks/TNEW/financial_data.yaml") {
		t.Errorf("%v %q", got, doc.Names[2].Note)
	}
	if g := strings.Join(doc.Names[0].Gaps, "; "); !strings.Contains(g, "no bull case div_growth") || !strings.Contains(g, "no bear case div_growth") || strings.Contains(g, "no base") {
		t.Errorf("the scenario gaps: %q", g)
	}
	if doc := impliedRun(t, data, "--watchlist", "--tickers", "TSTC"); len(doc.Names) != 1 {
		t.Errorf("--tickers TSTC: %d names", len(doc.Names))
	}
	for _, tc := range []struct {
		args []string
		want string
	}{{nil, "name one or more tickers"}, {[]string{"TSTC", "--watchlist"}, "not both"}, {[]string{"TSTC", "--tickers", "TSTC"}, "goes with --watchlist"}, {[]string{"TSTC", "--scenarios", data + "/typo.yaml"}, "casse"}} {
		if _, err := runAny(t, data, append([]string{"implied"}, tc.args...)...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v, want %q", tc.args, err, tc.want)
		}
	}
}
