package eulerpool

// fund_macro_figures_test.go - every figure of a made-up fund's file and of the macro file, as the
// vendor sends them: the 100-fold unit check against the NAV, the exposures, the policy rates, the
// currency crosses with their changes, inflation and the calendar.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// vendorPaths serves a body per whole path; any other is a 404.
func vendorPaths(t *testing.T, body map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := body[strings.TrimPrefix(r.URL.Path, "/")]; ok {
			_, _ = w.Write([]byte(b))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	c := answers(t, nil)
	c.Base = srv.URL + "/"
	return c
}

func dayQuotes(days int, price func(ago int) float64) string {
	var qs []string
	for k := days; k >= 0; k-- {
		qs = append(qs, fmt.Sprintf("[%d,%g]", calNow.AddDate(0, 0, -k).UnixMilli(), price(k)))
	}
	return "[" + strings.Join(qs, ",") + "]"
}

func testFund(profile, quotes string) map[string]string {
	return map[string]string{
		"etf/profile":   profile,
		"etf/quotes":    quotes,
		"etf/holdings":  `[{"symbol":"TSTB","percent":0.5},{"symbol":"TSTA","name":"Test A","isin":"XX0000000001","percent":"7.126"},{"symbol":"TSTC","percent":0.499},{"symbol":"TSTD"}]`,
		"etf/countries": `[{"country":"Testland","exposure":30.123},{"country":"Nowhere"},{"country":"United States","exposure":"69.5"}]`,
		"etf/sectors":   `[{"sector":"Mills","exposure":60},{"sector":"Bricks","exposure":40}]`,
	}
}

func TestEveryFigureOfAFund(t *testing.T) {
	const profile = `{"isin":"XX0000000002","symbol":"TFND.L","name":"Test Fund","etfCompany":"Test House","assetClass":"Equity","expenseRatio":"0.22","aum":1234560000,"nav":%s,"currency":"GBP","inceptionDate":"2015-01-02","domicile":"IE"}`
	flat := dayQuotes(400, func(ago int) float64 {
		if ago > 200 {
			return 40
		}
		return 50
	})
	for _, tc := range []struct {
		name, nav, quotes string
		line              Line
		price, gap        string
	}{
		{"the price is the NAV's", "50", flat, Line{}, "50", ""},
		{"quotes in pence", "0.5", flat, Line{}, "0.5", "divided by 100"},
		{"quotes 100x too small", "5000", flat, Line{}, "5000", "multiplied by 100"},
		{"25% off is the last that passes", "40", flat, Line{}, "50", ""},
		{"a price far from the NAV", "39.9", flat, Line{}, "50", "1.25× the NAV"},
		{"no NAV to check against", "null", flat, Line{}, "50", ""},
		{"another line than the NAV's is not scaled", "0.5", flat, Line{Symbol: "TFNU.L", Currency: "usd"}, "50", ""},
		{"a hole with a jump", "50", dayQuotes(400, func(ago int) float64 {
			if ago > 100 {
				return 25
			}
			return 50
		}), Line{}, "50", ""},
	} {
		d, err := answers(t, testFund(fmt.Sprintf(profile, tc.nav), tc.quotes)).ETFLine(context.Background(), "XX0000000002", tc.line)
		if err != nil {
			t.Fatal(err)
		}
		gaps := strings.Join(d.DataGaps[2:], "; ") // the first two are on every fund: no distributions, and which line
		if got := fmt.Sprint(*d.Price.Current); got != tc.price || (tc.gap == "") != (gaps == "") || !strings.Contains(gaps, tc.gap) {
			t.Errorf("%s: price %s, gaps %q", tc.name, got, gaps)
		}
		wantLine := "TFND.L GBP"
		if tc.line.Symbol != "" {
			wantLine = "TFNU.L USD"
		}
		if d.Symbol+" "+d.Currency != wantLine {
			t.Errorf("%s: line %s %s", tc.name, d.Symbol, d.Currency)
		}
		if tc.name != "the price is the NAV's" {
			continue
		}
		d.DataGaps, d.Price = nil, Price{}
		if got := yamlOf(t, d); strings.Join(strings.Fields(got[strings.Index(got, "isin:"):]), " ") != "isin: XX0000000002 symbol: TFND.L name: Test Fund issuer: Test House asset_class: Equity currency: GBP ter: 0.22 aum_millions: 1234.6 nav: 50 inception: \"2015-01-02\" domicile: IE price: {} "+
			"top_holdings: - name: Test A pct: 7.13 - name: TSTB pct: 0.5 - name: TSTC pct: 0.5 - name: TSTD "+
			"holdings_over_half_pct: - name: Test A symbol: TSTA isin: XX0000000001 pct: 7.13 - name: TSTB symbol: TSTB pct: 0.5 "+
			"countries: - name: United States pct: 69.5 - name: Testland pct: 30.12 sectors: - name: Mills pct: 60 - name: Bricks pct: 40" {
			t.Errorf("the file:\n%s", got)
		}
	}
	// The screen's facts are the same figures.
	f, err := answers(t, testFund(fmt.Sprintf(profile, "50"), flat)).Facts(context.Background(), "XX0000000002")
	if err != nil || *f.TER != 0.22 || *f.AUMMillions != 1234.6 || f.Domicile != "IE" || len(f.Holdings) != 2 {
		t.Errorf("facts %+v %v", f, err)
	}
}

func TestAHoleInAFundsQuotesIsSaid(t *testing.T) {
	q := func(ago int, price float64) ETFQuote { return ETFQuote{Time: calNow.AddDate(0, 0, -ago), Price: price} }
	for _, tc := range []struct {
		name string
		qs   []ETFQuote
		want string
	}{
		{"45 days is no hole", []ETFQuote{q(46, 10), q(1, 10)}, ""},
		{"46 days is", []ETFQuote{q(47, 10), q(1, 10)}, "(46 days)"},
		{"with a jump up", []ETFQuote{q(100, 10), q(1, 16)}, "moves 1.60×"},
		{"with a fall", []ETFQuote{q(100, 16), q(1, 10)}, "moves 0.62×"},
		{"older than the returns look", []ETFQuote{q(6*365, 10), q(6*365-100, 20)}, ""},
	} {
		if got := strings.Join(quoteGaps(tc.qs, calNow), "; "); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) || strings.Contains(got, "moves") != strings.Contains(tc.want, "moves") {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}

func TestEveryFigureOfTheMacroFile(t *testing.T) {
	ms := func(d string) int64 {
		at, err := time.Parse("2006-01-02", d)
		if err != nil {
			t.Fatal(err)
		}
		return at.UnixMilli()
	}
	today := calNow.Format("2006-01-02")
	back := func(y, m, d int) string { return calNow.AddDate(y, m, d).Format("2006-01-02") }
	ahead, prints := back(0, 0, 10), back(0, 0, -20)
	c := vendorPaths(t, map[string]string{
		"macro/country-risk":     `[{"code2":"US","country":"United States","currency_code":"USD","rating":"Aa1","equity_risk_premium":4.5,"country_risk_premium":0.2},{"code2":"SE","country":"Sweden","currency_code":"SEK","rating":"Aaa","equity_risk_premium":4.3,"country_risk_premium":0},{"code2":"BR","country":"Brazil","currency_code":"BRL"}]`,
		"interest-rates/rates":   `{"data":[{"series_id":"DFF","date":"` + today + `","value":"3.88","title":"Fed funds"},{"series_id":"DGS10","date":"` + today + `","value":4.1,"title":"10 years"},{"series_id":"DGS2","date":"` + today + `","value":null}]}`,
		"ecb/key-rates":          `{"data":[{"date":"2026-06-10","rate_type":"deposit_facility","rate":2.00004},{"date":"2026-03-10","rate_type":"deposit_facility","rate":2.5},{"date":"2026-01-10","rate_type":"main_refinancing","rate":null}]}`,
		"ecb/exchange-rates/USD": `{"data":[{"date":"` + back(0, 0, -1) + `","rate":1.25},{"date":"` + back(0, -1, -3) + `","rate":1.2},{"date":"` + back(-1, 0, -1) + `","rate":1},{"date":"` + today + `","rate":0}]}`,
		"ecb/exchange-rates/SEK": `{"data":[{"date":"` + back(0, 0, -9) + `","rate":10}]}`,
		"macro/latest/ecb":       `[{"series_key":"other","latest_value":9,"latest_date":"2026-01-31"},{"series_key":"ICP/M.U2.N.000000.4.ANR","latest_date":"2025-12-31","latest_value":2.1}]`,
		"macro/calendar": fmt.Sprintf(`[{"timestamp":%[1]d,"country_code":"us","name":"Inflation Rate YoY","reference_date":"12","actual_value":3.1,"previous_value":3.0},{"timestamp":%[1]d,"country_code":"us","name":"Inflation Rate YoY"},
{"timestamp":%[1]d,"country_code":"se","name":"Interest Rate Decision","actual_value":1.75},{"timestamp":%[1]d,"country_code":"se","name":"Retail Sales YoY","actual_value":77},{"timestamp":%[1]d,"country_code":"us","name":"Interest Rate Decision","actual_value":99},
{"timestamp":%[2]d,"country_code":"us","name":"Non Farm Payrolls"},{"timestamp":%[2]d,"country_code":"us","name":"Non Farm Payrolls","previous_value":100,"consensus_value":120},{"timestamp":%[2]d,"country_code":"us","name":"Beige Book"}]`, ms(prints), ms(ahead)),
	})
	m, err := c.Macro(context.Background(), []string{" se ", "US", ""}, MacroOptions{})
	if err != nil {
		t.Fatal(err)
	}
	gaps := strings.Join(m.DataGaps, "\n")
	for _, want := range []string{"SEK/EUR cross ends", "no inflation print for SE", "euro-area HICP is from 2025-12-31"} {
		if !strings.Contains(gaps, want) {
			t.Errorf("gaps lack %q:\n%s", want, gaps)
		}
	}
	if len(m.DataGaps) != 3 {
		t.Errorf("%d gaps:\n%s", len(m.DataGaps), gaps)
	}
	m.DataGaps = nil
	rate := func(p *float64) string {
		if p == nil {
			return "-"
		}
		return fmt.Sprint(*p)
	}
	var got []string
	for _, r := range m.PolicyRates {
		got = append(got, fmt.Sprintf("policy %s %s %g %s", r.Area, r.Name, r.Rate, r.AsOf))
	}
	for _, r := range m.USRates {
		got = append(got, fmt.Sprintf("us %s %s %g %s", r.Series, r.Title, r.Value, r.AsOf))
	}
	for _, r := range m.FX {
		got = append(got, fmt.Sprintf("fx %s %g %s %s %s", r.Pair, r.Rate, r.AsOf, rate(r.Change1m), rate(r.Change1y)))
	}
	for _, r := range m.CPI {
		got = append(got, fmt.Sprintf("cpi %s %s %s %g %s %s", r.Area, r.Name, r.Reference, r.Value, rate(r.Previous), r.Released))
	}
	for _, r := range m.Calendar {
		got = append(got, fmt.Sprintf("event %s %s %s %s %s", r.Date, r.Country, r.Name, rate(r.Previous), rate(r.Consensus)))
	}
	for _, r := range m.CountryRisk {
		got = append(got, fmt.Sprintf("risk %s %s %s %s %s %s", r.Country, r.Name, r.Currency, r.Rating, rate(r.ERP), rate(r.CRP)))
	}
	// A euro is 1.25 dollars now, 1.2 a month and 1 a year ago: the dollar is 0.8 euros, 4% and 20% down.
	want := []string{
		"policy EU ECB deposit facility 2 2026-06-10", "policy SE policy rate 1.75 " + prints, "policy US Fed funds effective 3.88 " + today,
		"us DFF Fed funds 3.88 " + today, "us DGS10 10 years 4.1 " + today,
		"fx USD/EUR 0.8 " + back(0, 0, -1) + " -4 -20", "fx SEK/EUR 0.1 " + back(0, 0, -9) + " - -",
		"cpi US Inflation Rate YoY " + refMonth("12", calNow.AddDate(0, 0, -20)) + " 3.1 3 " + prints, "cpi EU HICP Overall (Euro Area) 2025-12 2.1 - 2025-12-31",
		"event " + ahead + " US Non Farm Payrolls 100 120",
		"risk SE Sweden SEK Aaa 4.3 0", "risk US United States USD Aa1 4.5 0.2",
	}
	if g, w := strings.Join(got, "\n"), strings.Join(want, "\n"); g != w {
		t.Errorf("got\n%s\nwant\n%s", g, w)
	}
}

func TestReferenceMonths(t *testing.T) {
	feb := time.Date(2030, 2, 10, 0, 0, 0, 0, time.UTC)
	for ref, want := range map[string]string{"1": "2030-01", "2": "2030-02", "12": "2029-12", " 3 ": "2029-03", "0": "0", "13": "13", "Q4": "Q4"} {
		if got := refMonth(ref, feb); got != want {
			t.Errorf("%q: %q, want %q", ref, got, want)
		}
	}
	for v, want := range map[float64]float64{0.0000571234567: 0.0000571235, 1234567.8: 1234570, -0.8000004: -0.8, 0: 0} {
		if got := sigFig(v, 6); got != want {
			t.Errorf("%g: %g, want %g", v, got, want)
		}
	}
}
