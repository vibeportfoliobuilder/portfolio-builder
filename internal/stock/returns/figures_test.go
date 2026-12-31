package returns

// figures_test.go - each figure of pb ep returns worked out by hand on short made-up series, and each
// window at its first and last month.

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// from is one close a month, the first in the month given.
func from(month string, vs ...float64) []Close {
	t, _ := time.Parse("2006-01", month)
	var out []Close
	for i, v := range vs {
		out = append(out, Close{Month: t.AddDate(0, i, 0).Format("2006-01"), Close: v})
	}
	return out
}

func flat(n int, v float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func show(p *float64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%g", *p)
}

func TestAYearWorkedOutByHand(t *testing.T) {
	// Bought at 100 in 2029-06. A dividend of 5 at 125 buys 0.04 of a share, one of 2.2 in the last month
	// 0.02 at the price of 110: 1.04 × 1.02 × 110 = 116.688. The one of the first month came before.
	cs := from("2029-06", append(flat(6, 100), 125, 80, 100, 100, 100, 100, 108)...)
	ps := []Payment{{"2029-06-20", 5}, {"2029-12-10", 2}, {"2029-12-20", 3}, {"2030-06-10", 2.2}, {"2030-01-10", 0}, {"2030-02", 0}, {"soon", 1}}
	reversed := make([]Close, 0, len(cs)+2)
	for i := range cs { // any order, and rows that are no close
		reversed = append(reversed, cs[len(cs)-1-i])
	}
	reversed = append(reversed, Close{"2030-07", 0}, Close{"2030", 9})
	f := Compute(Series{Closes: reversed, Current: 110, Payments: ps, DividendGrowth: map[string]*float64{"1y": ptr(4), "3y": ptr(5)}})
	if show(f.PriceCAGR["1y"]) != "10" || show(f.TotalReturn["1y"]) != "16.69" || show(f.DividendGrowth["1y"]) != "4" || show(f.DividendGrowth["3y"]) != "5" {
		t.Errorf("%+v", f)
	}
	if show(f.MaxDrawdownPct) != "-36" || f.MaxDrawdownFrom != "2029-12" || f.MaxDrawdownTo != "2030-01" {
		t.Errorf("drawdown %s %s %s", show(f.MaxDrawdownPct), f.MaxDrawdownFrom, f.MaxDrawdownTo)
	}
	want := map[string]string{"price_cagr_pct.5y": NoHistory, "price_cagr_pct.10y": NoHistory, "total_return_pct.5y": NoHistory, "total_return_pct.10y": NoHistory, "dividend_growth_pct.5y": NoHistory, "dividend_growth_pct.10y": NoHistory}
	if !reflect.DeepEqual(f.NA, want) || len(f.Notes) != 0 {
		t.Errorf("n/a %v, notes %q", f.NA, f.Notes)
	}
	// With no current price the last close stands for it.
	if f := Compute(Series{Closes: cs}); show(f.PriceCAGR["1y"]) != "8" || f.NA["total_return_pct.1y"] != NoSource || f.NA["dividend_growth_pct.1y"] != NoSource || f.DividendGrowth["3y"] != nil {
		t.Errorf("%+v", f)
	}
	// A source that carries distributions and shows none: nothing was paid, the price is the whole return.
	if f := Compute(Series{Closes: cs, Distributions: true}); show(f.TotalReturn["1y"]) != "8" || f.NA["dividend_growth_pct.1y"] != NoDividend {
		t.Errorf("%+v", f)
	}
	// An accumulating fund's price is its total return, and it has no dividend to grow.
	f = Compute(Series{Closes: cs, Accumulating: true, DividendGrowth: map[string]*float64{"1y": ptr(4), "3y": ptr(5)}})
	if show(f.TotalReturn["1y"]) != "8" || f.NA["total_return_pct.5y"] != NoHistory || f.NA["dividend_growth_pct.1y"] != Accumulating || len(f.DividendGrowth) != 0 {
		t.Errorf("%+v", f)
	}
	if f := Compute(Series{Current: 5}); f.NA["price_cagr_pct.1y"] != NoHistory || f.MaxDrawdownPct != nil {
		t.Errorf("%+v", f)
	}
	// Ten years of history leave nothing to excuse.
	all := map[string]*float64{"1y": ptr(1), "5y": ptr(1), "10y": ptr(1)}
	if f := Compute(Series{Closes: from("2019-01", append(flat(120, 100), 200)...), Payments: ps[:1], DividendGrowth: all}); f.NA != nil || show(f.PriceCAGR["10y"]) != "7.18" || show(f.PriceCAGR["5y"]) != "14.87" {
		t.Errorf("%+v", f)
	}
}

func TestWhereAWindowStarts(t *testing.T) {
	for name, tc := range map[string]struct {
		cs   []Close
		want string
	}{
		"the very month":            {[]Close{{"2029-06", 50}, {"2030-06", 100}}, "100"},
		"the month before":          {[]Close{{"2029-05", 50}, {"2030-06", 100}}, "100"},
		"two months before":         {[]Close{{"2029-04", 50}, {"2030-06", 100}}, "-"},
		"too short":                 {[]Close{{"2029-07", 50}, {"2030-06", 100}}, "-"},
		"nothing":                   {nil, "-"},
		"an unreadable last month":  {[]Close{{"2029-06", 50}, {"soon", 100}}, "-"},
		"an unreadable first month": {[]Close{{"2029-06", 50}, {"2029-xx", 1}, {"2030-06", 100}}, "100"},
	} {
		if v, why := PriceCAGR(tc.cs, 100, 1); show(v) != tc.want || (v == nil) != (why == NoHistory) {
			t.Errorf("%s: %s %s, want %s", name, show(v), why, tc.want)
		}
		if v, why := TotalReturnCAGR(tc.cs, nil, 100, 1); show(v) != tc.want || (v == nil) != (why == NoHistory) {
			t.Errorf("%s, total: %s %s, want %s", name, show(v), why, tc.want)
		}
	}
	if v, _ := PriceCAGR(from("2029-06", flat(13, 5)...), 0, 1); v != nil {
		t.Errorf("no price: %v", *v)
	}
}

func TestHalfThePriceIsTheMostAPaymentIsBelieved(t *testing.T) {
	cs := from("2029-06", append(flat(12, 100), 100)...)
	for amount, want := range map[float64]string{50: "50", 50.1: "0"} {
		f := Compute(Series{Closes: cs, Payments: []Payment{{"2029-09-10", amount}, {"2029-10-10", 0}}})
		if show(f.TotalReturn["1y"]) != want || (len(f.Notes) == 1) != (want == "0") {
			t.Errorf("%v: %s, notes %q", amount, show(f.TotalReturn["1y"]), f.Notes)
		}
	}
}

func TestTheTrailingYield(t *testing.T) {
	pays := func(amount float64, days ...string) (out []Payment) {
		for i, d := range days {
			out = append(out, Payment{d, amount + float64(i)/10})
		}
		return out
	}
	now := time.Date(2030, 12, 31, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		ps   []Payment
		want string // on a price of 100
	}{
		{"four a year", pays(1, "2029-12-10", "2030-03-10", "2030-06-10", "2030-09-10", "2030-12-10"), "5"}, // 1.1 to 1.4; 1.0 is 365 days back
		{"349 days before the last", pays(1, "2029-12-26", "2030-12-10"), "2.1"},
		{"350 days before", pays(1, "2029-12-25", "2030-12-10"), "1.1"},
		{"a yearly payer who paid early", pays(1, "2028-02-01", "2029-02-01", "2030-01-25", "2030-12-10"), "1.3"}, // 319 days: the usual count is one
		{"the same with under two years of history", pays(1, "2029-01-25", "2030-01-25", "2030-12-10"), "2.3"},
		{"unsorted", []Payment{{"2030-12-10", 1}, {"2030-06-10", 2}}, "3"},
		{"400 days ago", pays(1, "2029-11-26"), "1"},
		{"longer ago", pays(1, "2029-11-25"), "0"},
		{"an unreadable date", pays(1, "2030-12"), "-"},
		{"nothing ever", nil, "-"},
	} {
		if got := show(TTMYield(tc.ps, 100, now)); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	if TTMYield(pays(1, "2030-12-10"), 0, now) != nil || show(TTMYield(pays(1, "2030-12-10"), 30, now)) != "3.33" {
		t.Error("the price")
	}
}

func TestABetaWorkedOutElsewhere(t *testing.T) {
	name, bench := make([]float64, 40), make([]float64, 40)
	for i := range name {
		name[i], bench[i] = float64(600-2*(i*11%47)+i*i*7%53), float64(300-i*11%47)
	}
	a, b := from("2027-01", name...), from("2027-01", bench...)
	for months, want := range map[int]string{100: "1.17", 39: "1.17", 30: "1.2", 24: "1.21", 23: "-"} {
		if got := show(Beta(a, b, months)); got != want {
			t.Errorf("%d months: %s, want %s", months, got, want)
		}
	}
	// Only neighbouring months in common make a return: without one month two returns are gone.
	if got := show(Beta(a[:26], b, 100)); got == "-" {
		t.Error("25 returns are enough")
	}
	if got := show(Beta(append(append([]Close(nil), a[:10]...), a[11:26]...), b, 100)); got != "-" {
		t.Errorf("23 returns: %s", got)
	}
	if got := show(Beta(a, from("2027-01", flat(40, 7)...), 100)); got != "-" {
		t.Errorf("a benchmark that never moves: %s", got)
	}
}

func TestAFallInsideACorrection(t *testing.T) {
	w := []Window{{"the fall", "2030-02", "2030-05"}}
	bench := from("2030-01", 500, 100, 80, 90, 85, 1) // -20% inside, whatever came before and after
	for _, tc := range []struct {
		name string
		cs   []Close
		want string
	}{
		{"twice as deep", from("2030-01", 900, 100, 60, 70, 80, 1), "2"},
		{"from a later peak", from("2030-02", 100, 200, 150, 160), "1.25"},
		{"no fall", from("2030-02", 1, 2, 3, 4), "0"},
		{"starts after the window", from("2030-03", 100, 50, 60, 70), "-"},
		{"ends before the window does", from("2030-01", 100, 100, 60, 60), "-"},
		{"one close inside", []Close{{"2030-01", 100}, {"2030-04", 50}, {"2030-06", 50}}, "-"},
		{"no closes", nil, "-"},
	} {
		v, used := ImpliedBeta(tc.cs, bench, w)
		if show(v) != tc.want || (len(used) == 1) != (v != nil) {
			t.Errorf("%s: %s %q, want %s", tc.name, show(v), used, tc.want)
		}
		if tc.want == "2" && used[0] != "the fall: -40% vs -20%" {
			t.Errorf("%q", used)
		}
	}
	if v, _ := ImpliedBeta(bench, from("2030-01", 1, 2, 3, 4, 5, 6), w); v != nil {
		t.Errorf("a benchmark that did not fall: %v", *v)
	}
	if v, _ := ImpliedBeta(bench, nil, w); v != nil {
		t.Errorf("no benchmark: %v", *v)
	}
}

func TestWhatASpecialDividendIs(t *testing.T) {
	now := time.Date(2030, 12, 31, 0, 0, 0, 0, time.UTC)
	quarters := func(extra ...Payment) []Payment {
		out := extra
		for _, y := range []string{"2028", "2029", "2030"} {
			for _, d := range []string{"-03-10", "-06-10", "-09-10", "-12-10"} {
				out = append(out, Payment{y + d, 1})
			}
		}
		return out
	}
	for _, tc := range []struct {
		name string
		ps   []Payment
		want string
	}{
		{"twice the usual", quarters(Payment{"2029-07-20", 2}), "1 2029-07-20 x2 14.3%"}, // 2 of 14
		{"less than twice", quarters(Payment{"2029-07-20", 1.9}), ""},
		{"two of them", quarters(Payment{"2029-07-20", 5}, Payment{"2030-10-20", 2}), "2 2030-10-20 x5 36.8%"}, // 7 of 19
		{"every year at that time", quarters(Payment{"2029-07-20", 3}, Payment{"2030-07-20", 3}), ""},
		{"60 days off the year", quarters(Payment{"2029-07-20", 3}, Payment{"2030-09-18", 3}), ""},
		{"61 days off", quarters(Payment{"2029-07-20", 3}, Payment{"2030-09-19", 3}), "2 2030-09-19 x3 33.3%"},
		{"another amount a year on", quarters(Payment{"2029-07-20", 5}, Payment{"2030-07-20", 2.9}), "2 2030-07-20 x5 39.7%"}, // 7.9 of 19.9
		{"a raise the next payment confirms", quarters(Payment{"2030-12-20", 2}, Payment{"2030-12-30", 2}), ""},
		{"three other payments to compare with", []Payment{{"2030-03-10", 1}, {"2030-06-10", 1}, {"2030-09-10", 1}, {"2030-10-10", 4}}, "1 2030-10-10 x4 57.1%"},
		{"two are too few", []Payment{{"2030-06-10", 1}, {"2030-09-10", 1}, {"2030-10-10", 4}}, ""},
		{"an even number: the middle two", []Payment{{"2030-03-10", 1}, {"2030-06-10", 1}, {"2030-08-10", 2}, {"2030-09-10", 2}, {"2030-10-10", 4.5}}, "1 2030-10-10 x3 42.9%"},
		{"unlike payments: their middle", []Payment{{"2030-03-10", 1}, {"2030-06-10", 3}, {"2030-08-10", 2}, {"2030-10-10", 15}}, "1 2030-10-10 x7.5 71.4%"},
		{"larger ones over two years before", []Payment{{"2026-03-10", 9}, {"2026-06-10", 9}, {"2026-09-10", 9}, {"2028-09-10", 1}, {"2028-12-10", 1}, {"2029-01-10", 1}, {"2029-02-10", 3}}, "1 2029-02-10 x3 9.1%"},
		{"larger ones over two years after", []Payment{{"2026-02-10", 1}, {"2026-03-10", 1}, {"2026-04-10", 1}, {"2026-06-10", 3}, {"2028-09-10", 9}, {"2029-03-10", 9}, {"2029-09-10", 9}}, "1 2026-06-10 x3 9.1%"},
		{"five years back", []Payment{{"2025-06-10", 1}, {"2025-09-10", 1}, {"2025-10-10", 1}, {"2025-12-31", 3}}, "1 2025-12-31 x3 100%"},
		{"longer ago", []Payment{{"2025-06-10", 1}, {"2025-09-10", 1}, {"2025-10-10", 1}, {"2025-12-30", 3}}, ""},
		{"nothing", nil, ""},
	} {
		got := ""
		if s := Specials(tc.ps, now); s != nil {
			got = fmt.Sprintf("%d %s x%g %g%%", s.Count, s.LastExDate, s.MaxMultiple, s.SharePct)
			if len(s.ExDates) != s.Count || !strings.Contains(s.Rule, "2x the median") {
				t.Errorf("%s: %+v", tc.name, s)
			}
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
