package pbcli

// fundfacts_test.go - the broker's fund figures on the screen rows (broker_facts, its return never a
// total return unless the connector says so), a window before the launch worded "launched <date>",
// the note for an Eulerpool listing that is not the broker's line, and a distributing fund's total
// return as price CAGR plus the trailing yield, labelled, only where the ledger covers the window.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

const testFundBroker = `as_of: "2031-03-01"
source: test connector
instrument: {id: "f-1", symbol: TSTF, name: Test World Fund, isin: XX0000000101, exchange: LSE, mic: XLON, currency: USD}
fund:
  instrument_id: "f-1"
  symbol: TSTF
  name: Test World Fund
  isin: XX0000000101
  distribution_policy: DISTRIBUTING
  ter_pct: 0.2
  yield_pct: 2.4
  dividend: 0.31
  dividend_currency: USD
  return_5y_pct: 41.5
  launched: "2026-06-01"
`

func TestFundBrokerFactsKeepTheReturnBasis(t *testing.T) {
	y, r := 2.4, 41.5
	etf := broker.ETF{AsOf: "2031-03-01", Source: "test connector",
		Instrument: broker.Instrument{Exchange: "LSE", MIC: "XLON", Currency: "USD"},
		Fund:       &broker.Fund{YieldPct: &y, Return5YPct: r, Launched: "2026-06-01"}}
	b := FundBrokerFacts(etf)
	if b == nil || *b.YieldPct != 2.4 || *b.Return5YPct != 41.5 || b.ReturnBasis != broker.ReturnUnknown || b.Launched != "2026-06-01" ||
		b.Line == nil || b.Line.MIC != "XLON" || b.AsOf != "2031-03-01" {
		t.Fatalf("%+v", b)
	}
	etf.Fund.ReturnBasis = "Total"
	if b := FundBrokerFacts(etf); b.ReturnBasis != broker.ReturnTotal {
		t.Errorf("basis %q", b.ReturnBasis)
	}
	etf.Fund.Return5YPct = 0
	if b := FundBrokerFacts(etf); b.Return5YPct != nil || b.ReturnBasis != "" {
		t.Errorf("an absent return was stated: %+v", b)
	}
	if FundBrokerFacts(broker.ETF{}) != nil {
		t.Error("broker_facts with no fund block")
	}
}

func TestEnrichFillsBrokerFactsFromTheSavedFund(t *testing.T) {
	data := t.TempDir()
	twoStageScreen(t, data)
	seed(t, data, "etfs/TSTF/broker.yaml", testFundBroker)
	// The same ticker for another fund is never used.
	seed(t, data, "etfs/TSTG/broker.yaml", strings.ReplaceAll(testFundBroker, "XX0000000101", "XX0000000999"))
	out := run(t, data, "screen", "enrich", "--run", "2031-03-09", "--no-eulerpool")
	if !strings.Contains(out, `"broker_facts": 1`) {
		t.Errorf("enrich: %s", out)
	}
	var doc ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs", "2031-03-09", "screen.yaml"), &doc)
	b := doc.Funds[0].BrokerFacts
	if b == nil || *b.YieldPct != 2.4 || *b.Dividend != 0.31 || b.DividendCurrency != "USD" || *b.Return5YPct != 41.5 ||
		b.ReturnBasis != "unknown" || b.Launched != "2026-06-01" || !strings.Contains(b.Source, "etfs/TSTF/broker.yaml") {
		t.Fatalf("broker_facts %+v", b)
	}
	if doc.Funds[1].BrokerFacts != nil {
		t.Errorf("another fund's figures on TSTG: %+v", doc.Funds[1].BrokerFacts)
	}
}

func TestAWindowBeforeTheLaunchReadsLaunched(t *testing.T) {
	f := &fakeEP{okFor: 1 << 20}
	useFakeEP(t, f)
	data := t.TempDir()
	twoStageScreen(t, data)
	seed(t, data, "etfs/TSTF/broker.yaml", testFundBroker)
	run(t, data, "screen", "enrich", "--run", "2031-03-09", "--no-eulerpool")
	run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09", "--deep-only")
	var doc ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs", "2031-03-09", "screen.yaml"), &doc)
	r := doc.Funds[0].Returns
	if r == nil {
		t.Fatal("no returns block")
	}
	now := time.Now().UTC()
	for _, y := range returns.Horizons {
		k := "price_cagr_pct." + returns.Key(y)
		if now.AddDate(-y, 0, 0).Before(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)) && r.NA[k] != "launched 2026-06-01" {
			t.Errorf("%s: %q", k, r.NA[k])
		}
	}

	g := &returns.Figures{NA: map[string]string{"price_cagr_pct.10y": returns.NoHistory, "price_cagr_pct.5y": returns.NoHistory, "total_return_pct.10y": returns.NoSource}}
	launchedGaps(g, "2028-02-01", time.Date(2031, 3, 9, 0, 0, 0, 0, time.UTC))
	if g.NA["price_cagr_pct.10y"] != "launched 2028-02-01" || g.NA["price_cagr_pct.5y"] != "launched 2028-02-01" || g.NA["total_return_pct.10y"] != returns.NoSource {
		t.Errorf("%v", g.NA)
	}
	g = &returns.Figures{NA: map[string]string{"price_cagr_pct.10y": returns.NoHistory}}
	launchedGaps(g, "2019-02-01", time.Date(2031, 3, 9, 0, 0, 0, 0, time.UTC))
	if g.NA["price_cagr_pct.10y"] != returns.NoHistory {
		t.Errorf("a fund older than the window: %v", g.NA)
	}
}

func TestListingNoteWhenEulerpoolsLineIsNotTheBrokers(t *testing.T) {
	if n := listingNote("TSTF.L GBP", broker.Line{MIC: "XLON", Currency: "USD"}); !strings.Contains(n, "in GBP, the broker's line in USD") || strings.Contains(n, "exchange") {
		t.Errorf("currency: %q", n)
	}
	if n := listingNote("TSTF.DE USD", broker.Line{MIC: "XLON", Currency: "USD"}); !strings.Contains(n, "another exchange") || !strings.Contains(n, "XLON") {
		t.Errorf("exchange: %q", n)
	}
	if n := listingNote("TSTF.L USD", broker.Line{MIC: "XLON", Currency: "USD"}); n != "" {
		t.Errorf("same line: %q", n)
	}
	if n := listingNote("TSTF USD", broker.Line{MIC: "XNYS", Currency: "USD"}); n != "" {
		t.Errorf("a US line: %q", n)
	}
}

func TestPricePlusYieldOnlyWhereTheLedgerCoversTheWindow(t *testing.T) {
	now := time.Date(2031, 3, 9, 0, 0, 0, 0, time.UTC)
	fig := func() *returns.Figures {
		y, p1, p5, p10 := 3.0, 2.0, 5.25, 6.0
		return &returns.Figures{YieldPct: &y, PriceCAGR: map[string]*float64{"1y": &p1, "5y": &p5, "10y": &p10}, TotalReturn: map[string]*float64{},
			NA: map[string]string{"total_return_pct.1y": returns.NoSource, "total_return_pct.5y": returns.NoSource, "total_return_pct.10y": returns.NoSource}}
	}
	// Quarterly distributions from 2025-06 to 2031-01: the 1- and 5-year windows, not the 10-year one.
	dp := &broker.DividendPayments{Meta: broker.Meta{Source: "test connector", AsOf: "2031-03-01"}}
	for d := time.Date(2025, 6, 15, 0, 0, 0, 0, time.UTC); d.Before(now.AddDate(0, -1, 0)); d = d.AddDate(0, 3, 0) {
		dp.Payments = append(dp.Payments, broker.DividendPayment{ExDate: d.Format("2006-01-02"), PerShare: 0.1, Currency: "XTS"})
	}
	dp.Payments = append(dp.Payments, broker.DividendPayment{ExDate: "2031-06-15", PerShare: 0.1, Currency: "XTS", Estimated: true})
	f := fig()
	if !approxTotalReturn(f, dp, now) {
		t.Fatal("nothing filled")
	}
	if f.TotalReturnBasis != returns.TotalPricePlusTTMYield || *f.TotalReturn["1y"] != 5 || *f.TotalReturn["5y"] != 8.25 || f.TotalReturn["10y"] != nil ||
		f.NA["total_return_pct.10y"] != returns.NoSource || f.NA["total_return_pct.5y"] != "" || !strings.Contains(strings.Join(f.Notes, ";"), "approximation") {
		t.Errorf("%+v", f)
	}
	// No ledger, or one that stopped paying: the total return stays a gap and is not labelled.
	for _, l := range []*broker.DividendPayments{nil, {Payments: []broker.DividendPayment{{ExDate: "2024-01-10", PerShare: 0.1}}}} {
		f := fig()
		if approxTotalReturn(f, l, now) || f.TotalReturnBasis != "" || len(f.TotalReturn) != 0 {
			t.Errorf("ledger %+v: %+v", l, f)
		}
	}
	// A ledger stating it starts before the window covers it.
	f = fig()
	approxTotalReturn(f, &broker.DividendPayments{Meta: broker.Meta{From: "2023-01-01"}, Payments: []broker.DividendPayment{{ExDate: "2030-12-01", PerShare: 0.1}}}, now)
	if f.TotalReturn["10y"] != nil || f.TotalReturn["5y"] == nil {
		t.Errorf("meta from: %+v", f.TotalReturn)
	}
}
