package pbcli

// derive_steps_test.go - the small steps of pb derive at their edges: units and currencies, which
// year a figure belongs to, a cut, a split nobody adjusted, a stale price, and what each note names.

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// yaml4 reads a made-up dossier written as YAML.
func dossierOf(t *testing.T, body string) (d eulerpool.Dossier) {
	t.Helper()
	data := t.TempDir()
	writeData(t, data, map[string]string{"d.yaml": body})
	if _, err := (&env{data: data}).readYAML(&d, "d.yaml"); err != nil {
		t.Fatal(err)
	}
	return d
}

func opt(p *float64) string {
	if p == nil {
		return "-"
	}
	return gnum(*p)
}

func TestPenceAndCents(t *testing.T) {
	for code, want := range map[string]string{"GBX": "GBP 0.01", "GBp": "GBP 0.01", "gbp": "GBP 1", "GBP": "GBP 1", "ZAc": "ZAR 0.01", "ZAR": "ZAR 1", "ILA": "ILS 0.01", " eur ": "EUR 1"} {
		if got := normCcy(code) + " " + gnum(minorUnit(code)); got != want && code != "GBp" || code == "GBp" && minorUnit(code) != 0.01 {
			t.Errorf("%s: %s, want %s", code, got, want)
		}
	}
	fx := fxTable{"XTS": 1, "GBP": 2.5, "USD": 2, "ZAR": 0}
	for _, tc := range []struct {
		v        float64
		from, to string
		want     string
	}{
		{400, "GBX", "USD", "5 true"}, // £4 × 2.5 / 2
		{5, "USD", "GBP", "4 true"},
		{5, "usd", "USD", "5 true"},
		{500, "GBX", "GBP", "5 true"},
		{5, "", "USD", "5 true"},
		{5, "XTS", "USD", "2.5 true"},
		{5, "USD", "SEK", "0 false"},
		{5, "SEK", "USD", "0 false"},
		{5, "USD", "ZAR", "0 false"}, // a rate of nothing
	} {
		v, note, ok := fx.convert(tc.v, tc.from, tc.to)
		if got := fmt.Sprintf("%g %v", v, ok); got != tc.want || !ok && !strings.Contains(note, "pb ep macro") {
			t.Errorf("%g %s to %s: %s %q, want %s", tc.v, tc.from, tc.to, got, note, tc.want)
		}
	}
	for ccy, want := range map[string]string{"USD": "10 true", "GBP": "12.5 true", "SEK": "0 false"} {
		if v, ok := fx.toUSD(10, ccy); fmt.Sprintf("%g %v", v, ok) != want {
			t.Errorf("%s: %g %v, want %s", ccy, v, ok, want)
		}
	}
	if _, ok := (fxTable{"GBP": 2.5}).toUSD(10, "GBP"); ok {
		t.Error("no dollar rate")
	}
	if v, ok := fx.fromHome(10, "gbp"); v != 4 || !ok {
		t.Errorf("%v %v", v, ok)
	}
	if _, ok := fx.fromHome(10, "ZAR"); ok {
		t.Error("a rate of nothing")
	}
}

func TestYearsTheDividendWasCut(t *testing.T) {
	d := dossierOf(t, `dividend_history:
  by_fy:
  - {fiscal_year: 2020, total: 1, fully_paid: true}
  - {fiscal_year: 2021, total: 0.9949, fully_paid: true}  # over half a percent less
  - {fiscal_year: 2022, total: 0.99, fully_paid: true}    # under
  - {fiscal_year: 2023, total: 0.5, fully_paid: false}    # not whole: judged on neither side
  - {fiscal_year: 2024, total: 0.4, fully_paid: true}
  - {fiscal_year: 2026, total: 0.3, fully_paid: true}     # a year is missing between
  - {fiscal_year: 2027, total: 0.6, normalised_total: 0.2, fully_paid: true}
  - {fiscal_year: 2028, total: 0.1, normalised_total: 0.4, fully_paid: true}
  - {fiscal_year: 2029, total: 0, fully_paid: true}
  - {fiscal_year: 2030, total: 0, fully_paid: true}       # this year
`)
	if got := cutYears(d.Dividends.ByFY, 2030); !reflect.DeepEqual(got, []int{2021, 2027, 2029}) {
		t.Errorf("%v", got)
	}
}

func TestTheScoresCashFlowOverDebt(t *testing.T) {
	const years = `
- {fiscal_year: 2026, statements: {fcf: 900, total_debt: 1}}
- {fiscal_year: 2027, statements: {fcf: 100, total_debt: 1}}
- {fiscal_year: 2028, statements: {total_debt: 1}}
- {fiscal_year: 2029, statements: {fcf: 200, total_debt: 800}}`
	for name, tc := range map[string]struct {
		body string
		reit bool
		ffo  []EdgarFFO
		want string
	}{
		"the last three stated": {"ttm: {statements: {total_debt: 1000}}\nyears:" + years, false, nil, "0.4 THREE_YEAR_AVERAGE_FREE_CASH_FLOW"}, // (200 + 100 + 900) / 3
		"the last year's debt":  {"ttm: {statements: {total_debt: 0}}\nyears:" + years, false, nil, "0.5 THREE_YEAR_AVERAGE_FREE_CASH_FLOW"},
		"no debt":               {"years:\n- {fiscal_year: 2029, statements: {fcf: 1, total_debt: 0}}", false, nil, "- "},
		"no cash flow":          {"years:\n- {fiscal_year: 2029, statements: {total_debt: 9}}", false, nil, "- "},
		"a REIT's FFO":          {"years:" + years, true, []EdgarFFO{{PeriodEnd: "2029-12-31", FFOm: 160}}, "0.2 FUNDS_FROM_OPERATIONS"},
		"not a REIT":            {"years:" + years, false, []EdgarFFO{{PeriodEnd: "2029-12-31", FFOm: 160}}, "0.5 THREE_YEAR_AVERAGE_FREE_CASH_FLOW"},
		"a REIT with none":      {"years:" + years, true, []EdgarFFO{{FFOm: 0}}, "0.5 THREE_YEAR_AVERAGE_FREE_CASH_FLOW"},
	} {
		v, basis := cashFlowToDebt(dossierOf(t, tc.body), Derived{}, tc.reit, &EdgarDoc{FFO: tc.ffo})
		if got := opt(v) + " " + basis; got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestPayoutsAsTheScoreReadsThem(t *testing.T) {
	for in, want := range map[float64]string{-5: "999 0", 0: "0 -", 80: "80 1.25", 999: "999 0", 998: "998 0.1002"} {
		if got := opt(lossIsWorst(&in)) + " " + opt(timesOf(&in)); got != want {
			t.Errorf("%v: %s, want %s", in, got, want)
		}
	}
	if lossIsWorst(nil) != nil || timesOf(nil) != nil {
		t.Error("nothing stated")
	}
	d := dossierOf(t, "years:\n- {fiscal_year: 2028, statements: {revenue: 0, dividends_paid: 0}}\n- {fiscal_year: 2027, statements: {revenue: 400, dividends_paid: -50}}\n- {period_end: \"2026-06-30\", statements: {dividends_paid: 30}}\n")
	ed := EdgarDoc{FFO: []EdgarFFO{{PeriodEnd: "29"}, {PeriodEnd: "2028-12-31", FFOm: 100}, {PeriodEnd: "2027-12-31", FFOm: -1}, {PeriodEnd: "2027-12-31", FFOm: 100}}}
	if got := opt(ffoMargin(d, ed)) + " " + opt(ffoPayout(d, ed)); got != "25 50" {
		t.Errorf("FFO margin and payout %s", got)
	}
	if v := ffoPayout(d, EdgarDoc{FFO: []EdgarFFO{{PeriodEnd: "2026-06-30", FFOm: 120}}}); opt(v) != "25" {
		t.Errorf("a year known by its end: %s", opt(v))
	}
	if ffoMargin(d, EdgarDoc{}) != nil || ffoPayout(d, EdgarDoc{}) != nil {
		t.Error("no FFO")
	}
}

func TestALossYear(t *testing.T) {
	q := func(incomes ...string) string {
		s := "ttm: {statements: {net_income: -1}}\nquarters:\n"
		for i, v := range incomes {
			s += fmt.Sprintf("- {period_end: \"20%d-%02d-28\", statements: {net_income: %s}}\n", 28+i/4, 3*(i%4)+3, v)
		}
		return s
	}
	for name, tc := range map[string]struct {
		body string
		loss bool
		note string
	}{
		"a profit":                       {"ttm: {statements: {net_income: 0.1}}\nratios: {payout_ratio: -5}\n", false, ""},
		"nothing earned":                 {"ttm: {statements: {net_income: 0}}\n", true, ""},
		"only a negative payout":         {"ratios: {payout_ratio: -5}\n", true, ""},
		"only a payout":                  {"ratios: {payout_ratio: 0}\n", false, ""},
		"nothing stated":                 {"ticker: X\n", false, ""},
		"three quarters":                 {q("5", "-9", "5"), true, ""},
		"one bad quarter of four":        {q("5", "5", "-90", "5"), true, "one-off loss quarter 2028-09-28 (net income -90)"},
		"a bad one before the last four": {q("-9", "5", "5", "-90", "5"), true, "2028-12-28"},
		"two bad ones":                   {q("5", "-5", "-90", "5"), true, ""},
	} {
		loss, note := earningsLoss(dossierOf(t, tc.body))
		if loss != tc.loss || !strings.Contains(note, tc.note) || tc.note == "" && note != "" {
			t.Errorf("%s: %v %q", name, loss, note)
		}
	}
	d := dossierOf(t, `quarters:
- {period_end: "2029-03-31", statements: {net_income: 5}}
- {period_end: "2029-04-15", statements: {net_income: 5}}  # 15 days on, the same figure: repeated
- {period_end: "2029-05-01", statements: {net_income: 5}}  # 16 days on
- {period_end: "2029-05-02", statements: {net_income: 6}}  # another figure
- {period_end: "2029-06-30", statements: {revenue: 5}}
`)
	var ends []string
	for _, p := range distinctQuarters(d.Quarters) {
		ends = append(ends, p.PeriodEnd)
	}
	if strings.Join(ends, " ") != "2029-04-15 2029-05-01 2029-05-02" {
		t.Errorf("%v", ends)
	}
}

func TestADividendFromTheCashPaid(t *testing.T) {
	const whole = `currency: EUR
price_currency: eur
price: {current: 20}
shares: {outstanding: 100, share_count_trend: [{period: "2028", shares: 100}, {period: "2029", shares: 100}, {period: "bad", shares: 5}]}
ttm: {statements: {dividends_paid: -80}}
years:
- {fiscal_year: 2028, statements: {dividends_paid: 50}}
- {fiscal_year: 2029, statements: {dividends_paid: -60}}
`
	y, g, note := cashDividend(dossierOf(t, whole))
	if opt(y) != "4" || opt(g["1y"]) != "20" || g["3y"] != nil || !strings.Contains(note, "80 m / 100 m shares = 0.8 per share") {
		t.Errorf("%s %v %q", opt(y), g, note)
	}
	for _, change := range [][2]string{{"price_currency: eur", "price_currency: USD"}, {"current: 20", "current: 0"}, {"outstanding: 100", "outstanding: 0"}, {"ttm: {statements: {dividends_paid: -80}}", "ttm: {statements: {dividends_paid: 0}}"}, {"ttm: {statements: {dividends_paid: -80}}", ""}} {
		if y, _, note := cashDividend(dossierOf(t, strings.Replace(whole, change[0], change[1], 1))); y != nil || note != "" {
			t.Errorf("with %q: %v %q", change[1], *y, note)
		}
	}
}

func TestALedgerThatMissedASplit(t *testing.T) {
	ledger := func(before, after, ttm float64) string {
		return fmt.Sprintf(`ttm: {statements: {eps_diluted: 2}}
dividend_history:
  ttm_per_share: %g
  last_ex_date: "2029-06-01"
  payments: [{ex_date: "2027-06-01", dps: %g}, {ex_date: "2028-06-01", dps: %g}, {ex_date: "2029-06-01", dps: %g}]
`, ttm, before, before, after)
	}
	for _, tc := range []struct {
		name   string
		body   string
		payout float64
		want   string // how the note reads, and the trailing dividend after it
	}{
		{"two for one", ledger(1, 2, 2), 50, "2-for-1 1"},
		{"no jump", ledger(2, 2, 2), 50, " 2"},
		{"a jump of 1.79", ledger(1, 1.79, 2), 50, " 2"},
		{"of 1.8", ledger(1, 1.8, 2), 50, "2-for-1 0.9"},
		{"1.7 times what the broker implies", ledger(1, 1.7, 1.7), 50, " 1.7"},
		{"6.5 times: no factor", ledger(1, 6.5, 6.5), 50, "no split factor fits 6.5"},
		{"a jump that is not the factor", ledger(1, 9, 2), 50, "no split factor fits 2"},
		{"ten for one", ledger(1, 10, 10), 50, "10-for-1 1"},
		{"no payout stated, and the cash agrees", ledger(1, 2, 2) + "shares: {outstanding: 10}\nyears: [{fiscal_year: 2028, statements: {dividends_paid: 8}}]\n", 0, " 2"}, // 2 × 10 = 2.5 × 8
		{"and the cash does not", ledger(1, 2, 2) + "shares: {outstanding: 10}\nyears: [{fiscal_year: 2028, statements: {dividends_paid: 7.9}}]\n", 0, "is 2.5× FY2028's cash dividends 2"},
	} {
		d := dossierOf(t, tc.body)
		note := unsplitLedger(&d, tc.payout)
		how, ttm := tc.want[:strings.LastIndex(tc.want, " ")], tc.want[strings.LastIndex(tc.want, " ")+1:]
		if (note == "") != (how == "") || !strings.Contains(note, how) || opt(d.Dividends.TTMPerShare) != ttm {
			t.Errorf("%s: %q, trailing %s; want %q", tc.name, note, opt(d.Dividends.TTMPerShare), tc.want)
		}
	}
	for body, want := range map[string]float64{
		"ttm: {statements: {eps_diluted: 2, net_income: 9}}\nshares: {outstanding: 3}\n": 2,
		"ttm: {statements: {eps_diluted: 0, net_income: 9}}\nshares: {outstanding: 3}\n": 3,
		"ttm: {statements: {net_income: 9}}\nshares: {outstanding: 0}\n":                 0,
		"ticker: X\n": 0,
	} {
		d := dossierOf(t, body)
		if got := ttmEPS(&d); got != want {
			t.Errorf("earnings a share of %q: %v, want %v", body, got, want)
		}
	}
}

func TestAFallTheSizeOfASplit(t *testing.T) {
	for _, tc := range []struct {
		closes []float64
		want   string
	}{
		{[]float64{100, 52.9}, "2030-02 2"}, {[]float64{100, 53.1}, " 0"}, {[]float64{100, 47.1}, "2030-02 2"}, {[]float64{100, 46.9}, " 0"},
		{[]float64{100, 90, 30}, "2030-03 3"}, {[]float64{100, 9.9}, "2030-02 10"}, {[]float64{0, 50, 100}, " 0"},
	} {
		var cs []returns.Close
		for i, v := range tc.closes {
			cs = append(cs, returns.Close{Month: fmt.Sprintf("2030-%02d", i+1), Close: v})
		}
		if m, k := splitLikeFall(cs); m+" "+gnum(k) != tc.want {
			t.Errorf("%v: %s %v, want %s", tc.closes, m, k, tc.want)
		}
	}
	got := brokerMonthCloses(&broker.PriceHistory{Closes: []broker.DatedClose{{Date: "2030-02-10", Close: 5}, {Date: "2030-01-31", Close: 3}, {Date: "2030-01-15", Close: 9}, {Date: "2030-02-28", Close: 0}, {Date: "2030", Close: 7}}})
	if fmt.Sprint(got) != "[{2030-01 3} {2030-02 5}]" {
		t.Errorf("%v", got)
	}
}

func TestHowOldThePriceIs(t *testing.T) {
	price := 50.0
	yes, four := 2.0, 4.0
	for _, tc := range []struct {
		name   string
		asOf   string
		change func(*broker.Stock)
		want   string // days behind, the broker's price and its change
	}{
		{"seven days", "2030-02-22", func(*broker.Stock) {}, "fresh"},
		{"eight", "2030-02-21", func(*broker.Stock) {}, "8 - -"},
		{"a close since", "2030-02-21", func(s *broker.Stock) {
			s.PriceHistory = &broker.PriceHistory{Closes: []broker.DatedClose{{Date: "2030-02-20", Close: 9}, {Date: "2030-03-04", Close: 55}, {Date: "2030-03-02", Close: 8}}}
		}, "11 55 10"},
		{"no close since", "2030-02-21", func(s *broker.Stock) {
			s.PriceHistory = &broker.PriceHistory{Closes: []broker.DatedClose{{Date: "2030-02-20", Close: 9}}}
		}, "8 - -"},
		{"its dividend over its yield", "2030-02-21", func(s *broker.Stock) {
			s.Company = &broker.Company{TTMDividend: &yes, DividendYieldPct: &four}
		}, "8 50 0"},
		{"in another currency", "2030-02-21", func(s *broker.Stock) {
			s.Instrument.Currency = "USD"
			s.Company = &broker.Company{TTMDividend: &yes, DividendYieldPct: &four}
		}, "8 50 -"},
	} {
		s := broker.Stock{AsOf: "2030-03-01T10:00:00Z"}
		s.Instrument.Currency = "EUR"
		tc.change(&s)
		out := Derived{Price: &price, PriceCurrency: "EUR"}
		deriveFreshness(&out, eulerpool.Dossier{Price: eulerpool.Price{AsOf: tc.asOf}}, s, true)
		got := "fresh"
		if p := out.StalePrice; p != nil {
			got = fmt.Sprintf("%d %s %s", p.DaysBehind, opt(p.BrokerPrice), opt(p.ChangePct))
		}
		if got != tc.want || out.PriceAsOf != tc.asOf || (len(out.DataGaps) == 1) != (got != "fresh") {
			t.Errorf("%s: %s, want %s (%v)", tc.name, got, tc.want, out.DataGaps)
		}
	}
	var out Derived
	out.Price = &price
	if deriveFreshness(&out, eulerpool.Dossier{}, broker.Stock{}, true); len(out.DataGaps) != 1 || !strings.Contains(out.DataGaps[0], "no price_as_of") {
		t.Errorf("%v", out.DataGaps)
	}
}

func TestFiguresThatLookLikeAVendorsSlip(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"shares ×2.15", "shares: {share_count_trend: [{period: \"2029\", shares: 215}, {period: \"2028\", shares: 100}]}", "100 m (2028) to 215 m (2029), ×2"},
		{"×2.17", "shares: {share_count_trend: [{period: \"2028\", shares: 100}, {period: \"2029\", shares: 217}]}", ""},
		{"÷3, from the statements", "years: [{fiscal_year: 2028, statements: {diluted_shares: 90}}, {fiscal_year: 2029, statements: {diluted_shares: 30}}]", "90 m (2028) to 30 m (2029), ÷3"},
		{"revenue ×3", "years: [{fiscal_year: 2029, period_end: b, statements: {revenue: 300}}, {fiscal_year: 2028, period_end: a, statements: {revenue: 100}}]", "years FY2029 revenue 300 is 3.0× FY2028's 100"},
		{"revenue ×2.9", "years: [{fiscal_year: 2028, period_end: a, statements: {revenue: 100}}, {fiscal_year: 2029, period_end: b, statements: {revenue: 290}}]", ""},
		{"assets down to a third", "years: [{period_end: a, statements: {assets: 300}}, {period_end: b, statements: {assets: 100}}]", "assets 100 is 0.3× a's 300"},
		{"debt ×2 by a tenth of assets", "years: [{period_end: a, statements: {total_debt: 100}}, {period_end: b, statements: {total_debt: 200, assets: 1000}}]", "total_debt 200 is 2.0×"},
		{"by less", "years: [{period_end: a, statements: {total_debt: 100}}, {period_end: b, statements: {total_debt: 200, assets: 1001}}]", ""},
		{"a one-off first year", fyBody("1y", 1, 1.3, 1), "dividend_growth_pct.1y (5%) starts at a one-off year"},
		{"under 1.3 of its neighbours", fyBody("1y", 1, 1.29, 1), ""},
		{"a year not in the window", fyBody("3y", 1, 1.3, 1), ""},
	} {
		got := strings.Join(dataQuality(dossierOf(t, tc.body), Derived{}), "; ")
		if !strings.Contains(got, tc.want) || tc.want == "" && got != "" {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	a := dossierOf(t, "ratios: {roe: 0.49, roa: -0.5}\nquarters: [{period_end: \"2029-12-31\", statements: {revenue: 1, op_income: 0.9, net_income: -7}}]\n")
	b := dossierOf(t, "ratios: {roe: 0.49, roa: -0.5}\nquarters: [{period_end: \"2030-01-15\", statements: {revenue: 1, op_income: 0.9, net_income: -7}}, {period_end: \"2030-01-16\", statements: {revenue: 1}}]\n")
	if got := sharedFigures(a, b, "B"); len(got) != 3 || !strings.Contains(got[0], "ratios.roa -0.5") || !strings.Contains(got[1], "revenue 1 ") || !strings.Contains(got[2], "net_income -7") {
		t.Errorf("%q", got)
	}
}

func fyBody(window string, a, b, c float64) string {
	return fmt.Sprintf("dividend_history: {cagr_%s: 5, by_fy: [{fiscal_year: 2027, total: %g, fully_paid: true}, {fiscal_year: 2028, total: %g, fully_paid: true}, {fiscal_year: 2029, total: %g, fully_paid: true}]}", window, a, b, c)
}

func TestTheCurrencyTheBrokerStates(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"its newest payment", "dividend_payments: {payments: [{ex_date: \"2029-06-01\", currency: USD, per_share: 1}, {pay_date: \"2029-09-01\", currency: GBX, per_share: 1}, {ex_date: \"2029-12-01\", currency: EUR, per_share: 1, estimated: true}]}", "GBP"},
		{"else its newest event", "dividend_payments: {payments: [{ex_date: \"2029-12-01\", currency: EUR, per_share: 1, estimated: true}]}\nupcoming_events: [{type: cash_dividend, ex_date: \"2029-03-01\", currency: CAD}, {type: DIVIDEND, time: \"2029-06-01T00:00\", currency: SEK}, {type: EARNINGS, time: \"2030-01-01\", currency: NOK}]", "SEK"},
		{"another line's event", "instrument: {id: a}\nupcoming_events: [{type: DIVIDEND, instrument_id: b, currency: CAD}]", ""},
	} {
		data := t.TempDir()
		writeData(t, data, map[string]string{"b.yaml": tc.body})
		var s broker.Stock
		if _, err := (&env{data: data}).readYAML(&s, "b.yaml"); err != nil {
			t.Fatal(err)
		}
		if got, _ := brokerDeclaredCurrency(s); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDaysBetweenTwoDates(t *testing.T) {
	if n, ok := daysSince("2030-02-28", time.Date(2030, 3, 1, 1, 0, 0, 0, time.FixedZone("", 7200))); n != 0 || !ok { // still the 28th in UTC
		t.Errorf("%d %v", n, ok)
	}
	if n, ok := daysBetweenDays("2030-02-28T10:00", "2030-03-02"); n != 2 || !ok {
		t.Errorf("%d %v", n, ok)
	}
	if _, ok := daysBetweenDays("soon", "2030-03-02"); ok || daysApart("soon", "2030-03-02") < 1000 || daysApart("2030-03-04", "2030-03-02") != 2 {
		t.Error("a date that is none")
	}
}
