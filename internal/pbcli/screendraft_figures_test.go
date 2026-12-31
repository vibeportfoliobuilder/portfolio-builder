package pbcli

// screendraft_figures_test.go - pb screen draft on made-up rows: who is dropped and that it is said,
// who is flagged, the order the rows are ranked in, and the yield on cost of a row.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

func TestTheDraftDropsFlagsAndRanks(t *testing.T) {
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	// The test strategy: income in USD, EUR, GBP or XTS; XEXA excluded; payout under 75%, a REIT's under
	// 85%; a yielder from 5%, a grower from 8% growth, a GOAT both. DE withholds 20%, GB 0%, US 25%.
	writeData(t, data, map[string]string{"screen/stocks.yaml": `rows:
- {ticker: xexa, currency: USD, country: US, yield_pct: 9}
- {ticker: TSEK, currency: SEK, country: SE, yield_pct: 9}
- {ticker: YLOW, currency: EUR, country: DE, yield_pct: 6, div_growth_3y_pct: 1, payout_pct: 74.9}
- {ticker: YPAY, currency: EUR, country: DE, yield_pct: 9, div_growth_3y_pct: 1, payout_pct: 75}
- {ticker: YGBP, currency: GBP, country: GB, yield_pct: 6, div_growth_3y_pct: 1}
- {ticker: GOLD, currency: USD, country: US, yield_pct: 6, div_growth_3y_pct: 9, market_cap_usd_m: 50000}
- {ticker: RLOW, currency: USD, country: US, sector: REIT, yield_pct: 5.5, div_growth_3y_pct: 1, payout_pct: 84}
- {ticker: RPAY, currency: USD, country: US, sector: REIT, yield_pct: 5.5, div_growth_3y_pct: 1, payout_pct: 85}
- {ticker: BIGG, currency: XTS, country: US, yield_pct: 0.5, market_cap_usd_m: 900000}
- {ticker: HUGE, currency: XTS, country: US, yield_pct: 1, market_cap_usd_m: 2000000}
`, "screen/funds.yaml": `rows:
- {ticker: FBND, name: Test Government Bond, currency: EUR}
- {ticker: FMMF, name: Test Cash, asset_type: Money Market, currency: EUR}
- {ticker: FSEK, name: Test World, currency: SEK}
- {ticker: FWLD, name: Test All-World, currency: USD, isin: IE0000000001}
- {ticker: FCCW, name: Test World Covered Call, currency: USD, isin: US0000000001}
- {ticker: FDIV, name: Test World Dividend Aristocrats, currency: GBP}
- {ticker: FTEC, name: Test Nasdaq, currency: EUR}
- {ticker: FOTH, name: Test Regional, currency: EUR}
`})
	e := &env{data: data, now: nowUTC}
	doc, err := e.screenDraft(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range doc.Stocks {
		got = append(got, fmt.Sprintf("%d %s %s net %s %s", c.Rank, c.Ticker, c.Group, opt(c.NetYieldPct), strings.Join(c.Flags, ", ")))
	}
	want := `1 GOLD GOAT net 4.5 
2 YGBP Yielder net 6 GBP income (portfolio cap 25%)
3 HUGE Growth net 0.75 
4 YLOW Yielder net 4.8 
5 BIGG Growth net 0.38 
6 RLOW Yielder net 4.13 
7 YPAY Yielder net 7.2 payout 75% >= 75%
8 RPAY Yielder net 4.13 payout 85% >= 85%`
	if s := strings.Join(got, "\n"); s != want {
		t.Errorf("stocks:\n%s\nwant\n%s", s, want)
	}
	got = nil
	for _, f := range doc.Funds {
		w := "-"
		if f.Withholding != nil {
			w = gnum(f.Withholding.RatePct)
		}
		got = append(got, fmt.Sprintf("%d %s %s %s %s", f.Rank, f.Ticker, f.Bucket, f.Domicile, w))
	}
	if s := strings.Join(got, "\n"); s != "1 FWLD all_cap IE 0\n2 FCCW income US 25\n3 FDIV dividend_growth  -\n4 FTEC growth  -\n5 FOTH other  -" {
		t.Errorf("funds:\n%s", s)
	}
	if s := strings.Join(doc.Notes, "\n"); s != "dropped 1: currency SEK\ndropped 1: fund currency SEK\ndropped 1: fund named bond (excluded_fund_words)\ndropped 1: fund named money market (excluded_fund_words)\ndropped 1: test exclusion" {
		t.Errorf("notes:\n%s", s)
	}
	// A cut takes from every group; a name asked for stays, and one that was dropped is named.
	doc, err = e.screenDraft(3, 1, "rpay", "TSEK")
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, c := range doc.Stocks {
		got = append(got, c.Ticker)
	}
	if strings.Join(got, " ") != "RPAY GOLD YGBP" || len(doc.Funds) != 1 || !strings.HasPrefix(strings.Join(doc.Notes, "\n"), "include TSEK: not in data/screen/stocks.yaml or dropped") {
		t.Errorf("a cut at 3 with RPAY and TSEK asked for: %v, %d funds, %q", got, len(doc.Funds), doc.Notes)
	}
	if _, err := (&env{data: t.TempDir(), now: nowUTC}).screenDraft(0, 0); err == nil {
		t.Error("no rows at all is not an error")
	}
}

func TestAScreenRowsYieldOnCost(t *testing.T) {
	withStrategy(t, func(s *pack.Strategy) { s.ProjectionGrowthHaircut, s.ProjectionGrowthCapPct = nil, nil })
	growth := func(g10, g5 *float64) *returns.Figures {
		return &returns.Figures{DividendGrowth: map[string]*float64{"10y": g10, "5y": g5}}
	}
	for _, tc := range []struct {
		name string
		row  ScreenCandidate
		want string // years 5 and 10, growth, then the gap
	}{
		// 4 × 1.05^4 and 4 × 1.05^9.
		{"the lowest of the windows", ScreenCandidate{NetYieldPct: ptr(4), Returns: growth(ptr(5), ptr(6)), Growth10yPct: ptr(1), Growth3yPct: ptr(7)}, "4.86 6.21 5 "},
		{"the screener's ten years where the returns have none", ScreenCandidate{NetYieldPct: ptr(4), Returns: growth(nil, ptr(6)), Growth10yPct: ptr(5)}, "4.86 6.21 5 "},
		{"no returns block", ScreenCandidate{NetYieldPct: ptr(4), Growth3yPct: ptr(5)}, "4.86 6.21 5 "},
		{"no growth figure", ScreenCandidate{NetYieldPct: ptr(4)}, "- - - no dividend growth figure"},
		{"no yield", ScreenCandidate{Growth3yPct: ptr(5)}, "- - - no net yield"},
		{"a yield of nothing", ScreenCandidate{NetYieldPct: ptr(0), Growth3yPct: ptr(5)}, "- - - no dividend"},
	} {
		y := stockYoC(tc.row)
		if got := opt(y.Year5Pct) + " " + opt(y.Year10Pct) + " " + opt(y.GrowthPct) + " " + y.NA; !strings.HasPrefix(got, tc.want) || (y.NA == "") != strings.HasSuffix(tc.want, " 5 ") {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

// The public screener says "Real Estate", never "REIT": the draft judges such a payout on the REIT limit and
// says so, and leaves the withholding as it is, because not every real-estate company is a REIT.
func TestARealEstatePayoutIsOnTheREITLimit(t *testing.T) {
	t.Cleanup(packtest.Activate)
	data := t.TempDir()
	writeData(t, data, map[string]string{"screen/stocks.yaml": `rows:
- {ticker: PLOW, currency: USD, country: US, sector: Real Estate, yield_pct: 5.5, payout_pct: 84.9}
- {ticker: PHIG, currency: USD, country: US, sector: Real Estate, yield_pct: 5.4, payout_pct: 85}
- {ticker: PIND, currency: USD, country: US, sector: Industrials, yield_pct: 5.3, payout_pct: 80}
`})
	flags := func() map[string]string {
		doc, err := (&env{data: data, now: nowUTC}).screenDraft(0, 0)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, c := range doc.Stocks {
			got[c.Ticker] = fmt.Sprintf("%s %v", opt(c.WithholdingPct), c.Flags)
		}
		return got
	}
	got := flags()
	if got["PLOW"] != "25 []" || got["PHIG"] != "25 [payout 85% >= 85% (max_reit_payout_pct: the screener says only Real Estate)]" || got["PIND"] != "25 [payout 80% >= 75%]" {
		t.Errorf("%v", got)
	}
	// Without a REIT limit in the strategy the general one stands.
	bare := pack.Active()
	bare.Strategy.MaxREITPayoutPct = nil
	pack.Use(bare)
	if got := flags(); got["PLOW"] != "25 [payout 85% >= 75%]" {
		t.Errorf("%v", got)
	}
}
