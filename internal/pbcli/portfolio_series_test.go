package pbcli

// portfolio_series_test.go - pb portfolio check's correlation and income-by-month blocks, read
// from a made-up data folder (invented tickers, prices and payments).

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPortfolioCheckReadsCorrelationAndIncomeByMonth(t *testing.T) {
	data := t.TempDir()
	now := time.Now().UTC()
	month := func(k int) time.Time {
		return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -k, 0)
	}
	var stock, bench, fund strings.Builder
	c := 100.0
	for k := 60; k >= 1; k-- {
		c *= 1 + 0.03*math.Sin(float64(k)*0.9)
		fmt.Fprintf(&stock, "    %q: %.4f\n", month(k).Format("2006-01"), c)
		fmt.Fprintf(&bench, "  %q: %.4f\n", month(k).Format("2006-01"), c*2)
		fmt.Fprintf(&fund, "    - {date: %q, close: %.4f}\n", month(k).AddDate(0, 1, -1).Format("2006-01-02"), c/2)
	}
	d := func(k int) string { return month(k).AddDate(0, 0, 9).Format("2006-01-02") }
	writeFile(t, filepath.Join(data, "stocks", "TSTA", "financial_data.yaml"), "price:\n  monthly_closes:\n"+stock.String()+
		fmt.Sprintf("dividend_history:\n  currency: XTS\n  payments:\n    - {ex_date: %q, pay_date: %q, dps: 0.5}\n    - {ex_date: %q, dps: 0.5}\n", d(8), d(7), d(3)))
	writeFile(t, filepath.Join(data, "etfs", "TSTF", "broker.yaml"), "as_of: x\nsource: example-connector\ninstrument: {id: '1', symbol: TSTF, name: Test Fund, exchange: X, mic: XXXX, currency: XTS, issue_type: ETF, key: k}\n"+
		"fund: {yield_pct: 3, dividend_currency: XTS, distribution_policy: Distributing}\n"+
		"price_history:\n  source: example-connector\n  as_of: x\n  interval: month\n  adjusted: split\n  closes:\n"+fund.String()+
		fmt.Sprintf("dividend_payments:\n  source: example-connector\n  as_of: x\n  payments:\n    - {ex_date: %q, pay_date: %q, per_share: 0.1, currency: XTS}\n", d(5), d(4)))
	writeFile(t, filepath.Join(data, "benchmark.yaml"), "as_of: x\nsource: test\nname: Test Index\nisin: XX0000000001\nmonthly_closes:\n"+bench.String())
	mix := filepath.Join(data, "mix.yaml")
	writeFile(t, mix, "start_amount: 10000\nmonthly: 0\nlines:\n"+
		"  - {ticker: TSTA, kind: stock, weight_pct: 60, yield_pct: 4, dividend_growth_pct: 5, country: ZZ, dividend_currency: XTS}\n"+
		"  - {ticker: TSTF, kind: etf_dist, weight_pct: 30, trading_currency: XTS}\n"+
		"  - {ticker: TSTG, kind: stock, weight_pct: 10, yield_pct: 2, country: ZZ, dividend_currency: XTS}\n")

	out := run(t, data, "portfolio", "check", mix, "--md")
	for _, want := range []string{"### Correlation", "max_pair_correlation not set", "broker.yaml price_history (example-connector, adjusted: split)",
		"financial_data.yaml price.monthly_closes", "TSTA/TSTF 1.00", "### Income by month (XTS", "month_from_ex_date", "unplaced", "TSTG", "DATA UNAVAILABLE", "max_pair_correlation | skipped"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}

	var r struct {
		Correlation struct {
			Window       struct{ Months int } `json:"window"`
			WeightedAvg  *float64             `json:"weighted_avg"`
			DownMarket   *float64             `json:"down_market_weighted_avg"`
			Lines        []struct{ Ticker, Source, Gap string }
			TopPairs     []struct{ A, B string } `json:"top_pairs"`
			EffectiveBet *float64                `json:"effective_bets"`
		} `json:"correlation"`
		IncomeByMonth struct {
			Months        []struct{ Month int }
			UnplacedLines []string `json:"unplaced_lines"`
			Calendars     []struct{ Ticker, Source string }
		} `json:"income_by_month"`
	}
	if err := json.Unmarshal([]byte(run(t, data, "portfolio", "check", mix)), &r); err != nil {
		t.Fatal(err)
	}
	cr := r.Correlation
	if cr.Window.Months != 59 || cr.WeightedAvg == nil || *cr.WeightedAvg < 0.99 || cr.DownMarket == nil || len(cr.TopPairs) != 1 || cr.EffectiveBet == nil || *cr.EffectiveBet > 1.01 {
		t.Errorf("correlation %+v", cr)
	}
	if len(cr.Lines) != 3 || cr.Lines[2].Gap != "no monthly closes" {
		t.Errorf("lines %+v", cr.Lines)
	}
	ib := r.IncomeByMonth
	if len(ib.Months) != 12 || len(ib.UnplacedLines) != 1 || ib.UnplacedLines[0] != "TSTG" || len(ib.Calendars) != 3 || !strings.Contains(ib.Calendars[1].Source, "dividend_payments (example-connector)") {
		t.Errorf("income by month %+v", ib)
	}

	var packs map[string]any
	if err := json.Unmarshal([]byte(run(t, data, "packs", "--brief")), &packs); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(packs["strategy_unset"]), "max_pair_correlation") {
		t.Errorf("strategy_unset %v", packs["strategy_unset"])
	}
}
