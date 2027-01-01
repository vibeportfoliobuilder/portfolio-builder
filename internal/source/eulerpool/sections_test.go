package eulerpool

// sections_test.go - a light refresh renews only the sections asked for: the other blocks stay
// byte-for-byte, no profile is asked, the derived figures follow the merged blocks, sections_as_of
// dates what was renewed, and a limit in any section keeps the old dossier. Made-up bodies.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
)

func unmarshalYAML(s string, v any) error { return yaml.Unmarshal([]byte(s), v) }

// stockVendor is a fake API for one made-up US stock; insider and price change with round, and
// it records the routes asked.
type stockVendor struct {
	mu     sync.Mutex
	round  int
	asked  []string
	refuse bool
}

func (v *stockVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/api/1/")
	v.mu.Lock()
	v.asked = append(v.asked, p)
	round, refuse := v.round, v.refuse
	v.mu.Unlock()
	if refuse {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(quotaBodyJSON))
		return
	}
	price := []string{"20", "25"}[round]
	body := map[string]string{
		"equity/profile/":                      `{"isin":"ZZ0000000001","name":"Test Co","country":"US","currency":"XTS","shares":"10"}`,
		"equity/overview/":                     `{"ticker":"TST","price":` + price + `,"marketCap":` + price + `0}`,
		"equity/incomestatement/":              `[{"period":"2024-12-31","revenue":100,"netIncome":10,"diluted_eps":1,"dilutedAverageSharesOutstanding":10},{"period":"2025-12-31","revenue":110,"netIncome":11,"diluted_eps":1.1,"dilutedAverageSharesOutstanding":10}]`,
		"equity/balancesheet/":                 `[{"period":"2025-12-31","cashShortTermInvestments":5,"longTermDebt":20}]`,
		"equity/cashflowstatement/":            `[{"period":"2025-12-31","netOperatingCashFlow":15,"capex":-3,"fcf":12,"cashDividendsPaid":-5}]`,
		"equity/income-statement-quarterly/":   `[{"period":"2026-09-30","revenue":30,"netIncome":3,"diluted_eps":0.3}]`,
		"equity/balance-sheet-quarterly/":      `[{"period":"2025-12-31","totalAssets":90,"totalEquity":40},{"period":"2026-09-30","totalAssets":95,"totalEquity":42,"longTermDebt":20}]`,
		"equity/cashflow-statement-quarterly/": `[{"period":"2026-09-30","netOperatingCashFlow":4,"fcf":3}]`,
		"equity/financials-ltm/":               `{"asOf":"2026-09-30","income":{"revenue":115,"netIncome":12},"cashflow":{"netOperatingCashFlow":16,"fcf":13,"cashDividendsPaid":-5}}`,
		"equity/valuation-history/":            `{"valuationData":[{"period":"2025-12-31","kgv":18,"kuv":2}]}`,
		"equity/metrics/":                      `{}`,
		"equity/price-target/":                 `{"target_mean":24,"num_analysts":5,"last_updated":"2026-10-20"}`,
		"equity/estimates/":                    `[]`,
		"equity/dividends/":                    `[{"period":"2026-03-01","dividend":0.25},{"period":"2026-06-01","dividend":0.25},{"period":"2026-09-01","dividend":0.25}]`,
		"equity/dividends-by-fy/":              `[{"fiscal_year_end":"2025-12-31","total_dividends_per_fy":1,"dividend_count":4,"expected_freq":4,"fully_paid":"YES"}]`,
		"equity/dividend-safety/":              `{}`,
		"equity/ownership/":                    `[{"name":"Fund A","percent":5,"share":1}]`,
		"sentiment/fund-ownership/":            `[]`,
		"equity/sec-form4/":                    []string{`[{"owner_name":"A. Person","tx_date":"2026-08-01","tx_code":"P","shares":100}]`, `[{"owner_name":"B. Person","tx_date":"2026-10-30","tx_code":"S","shares":50}]`}[round],
		"charting/ohlcv/":                      `{"t":[1788000000,1790600000],"c":[19,` + price + `]}`,
	}
	for prefix, b := range body {
		if strings.HasPrefix(p, prefix) {
			_, _ = w.Write([]byte(b))
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

func (v *stockVendor) take() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	a := v.asked
	v.asked = nil
	return a
}

func stockClient(t *testing.T, v *stockVendor) *Client {
	t.Helper()
	srv := httptest.NewServer(v)
	t.Cleanup(srv.Close)
	c := NewClientWithKey(fakeKey)
	c.Base, c.Pacer, c.Backoff, c.Reserve = srv.URL+"/api/1/", nil, []time.Duration{}, -1
	c.Now = func() time.Time { return calNow }
	return c
}

func yamlOf(t *testing.T, v any) string {
	t.Helper()
	b, err := docfmt.MarshalYAML(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fullThenRefresh fetches the stock in full on day one, then refreshes sections a week later with
// the vendor's second round of answers.
func fullThenRefresh(t *testing.T, sections ...string) (old, fresh *Dossier, asked []string) {
	t.Helper()
	v := &stockVendor{}
	c := stockClient(t, v)
	old, err := c.Fetch(context.Background(), "ZZ0000000001")
	if err != nil {
		t.Fatal(err)
	}
	// A round trip through YAML, as the file on disk would be read back.
	var disk Dossier
	if err := unmarshalYAML(yamlOf(t, old), &disk); err != nil {
		t.Fatal(err)
	}
	v.take()
	v.round = 1
	c.Now = func() time.Time { return calNow.AddDate(0, 0, 7) }
	fresh, err = c.Refresh(context.Background(), &disk, sections)
	if err != nil {
		t.Fatal(err)
	}
	return &disk, fresh, v.take()
}

func TestARefreshKeepsTheOtherBlocksByteForByte(t *testing.T) {
	old, fresh, asked := fullThenRefresh(t, SectionInsider)
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "equity/sec-form4/") {
		t.Errorf("asked %v, want only the Form 4 route", asked)
	}
	for name, pair := range map[string][2]any{
		"identity": {old.Identity, fresh.Identity}, "price": {old.Price, fresh.Price}, "ratios": {old.Ratios, fresh.Ratios},
		"analyst": {old.Analyst, fresh.Analyst}, "ttm": {old.TTM, fresh.TTM}, "years": {old.Years, fresh.Years},
		"quarters": {old.Quarters, fresh.Quarters}, "dividends": {old.Dividends, fresh.Dividends}, "shares": {old.Shares, fresh.Shares},
		"data_gaps": {old.DataGaps, fresh.DataGaps},
	} {
		if a, b := yamlOf(t, pair[0]), yamlOf(t, pair[1]); a != b {
			t.Errorf("%s changed:\n%s\nto\n%s", name, a, b)
		}
	}
	if fresh.Insider == nil || fresh.Insider.LatestDate != "2026-10-30" {
		t.Errorf("insider not renewed: %+v", fresh.Insider)
	}
	if fresh.AsOf != old.AsOf || fresh.SectionsAsOf["insider"] != "2026-11-10" || len(fresh.SectionsAsOf) != 1 {
		t.Errorf("as_of %s, sections_as_of %v", fresh.AsOf, fresh.SectionsAsOf)
	}
}

func TestARefreshedPriceMovesTheDerivedFigures(t *testing.T) {
	old, fresh, asked := fullThenRefresh(t, SectionPrice)
	// Since v0.2.8 equity/candles is asked first; this vendor has none (404), so ohlcv answers.
	if len(asked) != 3 {
		t.Errorf("asked %v, want overview, candles and ohlcv", asked)
	}
	if *fresh.Price.Current != 25 || *old.Price.Current != 20 {
		t.Fatalf("price %v -> %v", *old.Price.Current, *fresh.Price.Current)
	}
	// The yield is the same trailing dividends over the new price; P/E is the new market cap over the same TTM.
	if fresh.Dividends.Yield == nil || *fresh.Dividends.Yield != 3 || *old.Dividends.Yield != 3.75 {
		t.Errorf("yield %v -> %v", *old.Dividends.Yield, *fresh.Dividends.Yield)
	}
	if fresh.Ratios.DividendYield == nil || *fresh.Ratios.DividendYield != 3 {
		t.Errorf("ratios yield %v", fresh.Ratios.DividendYield)
	}
	if yamlOf(t, old.Years) != yamlOf(t, fresh.Years) || yamlOf(t, old.Dividends.ByFY) != yamlOf(t, fresh.Dividends.ByFY) {
		t.Error("a block outside price changed")
	}
}

func TestARefreshNeverAsksForTheProfile(t *testing.T) {
	_, fresh, asked := fullThenRefresh(t, SectionQuarterly, SectionAnnual, SectionDividends, SectionAnalyst, SectionPrice, SectionRatios)
	for _, a := range asked {
		if strings.HasPrefix(a, "equity/profile/") {
			t.Errorf("the profile was asked: %v", asked)
		}
	}
	// quarterly 4, annual 3 (its quarterly balance sheet is quarterly's), dividends 3, analyst,
	// price and ratios 2 each; and the two routes asked first since v0.2.8, which this vendor does not
	// have: equity/candles and desk/dividends.
	if len(asked) != 18 {
		t.Errorf("%d requests %v, want 18", len(asked), asked)
	}
	if len(fresh.SectionsAsOf) != 6 {
		t.Errorf("sections_as_of %v", fresh.SectionsAsOf)
	}
	n := 0
	for _, g := range fresh.DataGaps {
		if strings.Contains(g, "vendor-wide") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d vendor-wide lines in %q", n, fresh.DataGaps)
	}
}

func TestALimitInAnySectionKeepsTheOldDossier(t *testing.T) {
	v := &stockVendor{}
	c := stockClient(t, v)
	old, err := c.Fetch(context.Background(), "ZZ0000000001")
	if err != nil {
		t.Fatal(err)
	}
	v.refuse = true
	d, err := c.Refresh(context.Background(), old, []string{SectionPrice, SectionInsider})
	if d != nil || !errors.Is(err, ErrQuotaExhausted) {
		t.Errorf("Refresh under a 429: %v, %v", d, err)
	}
}

func TestTheSectionsParse(t *testing.T) {
	got, err := ParseSections("price, Quarterly,price")
	if err != nil || strings.Join(got, ",") != "quarterly,price" {
		t.Errorf("%v %v", got, err)
	}
	if _, err := ParseSections("prices"); err == nil {
		t.Error("an unknown section was accepted")
	}
	if _, err := ParseSections(" , "); err == nil {
		t.Error("an empty list was accepted")
	}
}

func TestGapsBelongToTheirSections(t *testing.T) {
	for g, want := range map[string]string{
		"eulerpool: no SEC Form 4 insider filings for this name (http 404)":                      SectionInsider,
		"eulerpool: analyst price target last updated 2026-01-01":                                SectionAnalyst,
		"eulerpool: non-US analyst estimates and price targets froze in Feb–Mar 2026; treat ...": SectionAnalyst,
		"eulerpool: no dividend since 2024-01-01; the trailing yield is zero":                    SectionDividends,
		"eulerpool: the annual cash-flow statement ends 2024-12-31 while the income ...":         SectionAnnual,
		"eulerpool: trailing-twelve-month financials failed: x":                                  SectionQuarterly,
		"eulerpool: no fund ownership for this name (http 404)":                                  SectionOwnership,
		"eulerpool: daily prices failed: x":                                                      SectionPrice,
		"eulerpool: valuation history failed: x":                                                 SectionRatios,
		"something else entirely":                                                                "",
	} {
		if got, _ := gapSection(g); got != want {
			t.Errorf("%q -> %q, want %q", g, got, want)
		}
	}
}
