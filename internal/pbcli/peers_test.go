package pbcli

// peers_test.go - pb peers: a peer outside stage 2 and the watchlist is a gap line, never fetched;
// each cell comes from its source (a watchlist dossier, a stage-2 screen row); more than 4 peers
// and a peer without a source are refused. Made-up names and figures, no network.

import (
	"encoding/json"
	"strings"
	"testing"
)

func peersData(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	twoStageScreen(t, data)
	seed(t, data, "screen/stocks.yaml", twoStagePool)
	seed(t, data, "watchlist.yaml", "as_of: \"2031-03-01\"\nsource: test\nitems:\n  - {ticker: TSTW, kind: stock, isin: XX0000000201}\n")
	seed(t, data, "stocks/TSTW/financial_data.yaml", `as_of: "2031-03-01"
isin: XX0000000201
currency: XTS
units: millions
price: {market_cap: 9000}
ratios: {roic: 14.5}
ttm: {period_end: "2030-12-31", statements: {revenue: 1300, op_income: 260, fcf: 150, net_debt: 300}}
years:
  - {fiscal_year: 2026, statements: {revenue: 1000, op_income: 150, fcf: 100}}
  - {fiscal_year: 2027, statements: {revenue: 1050, op_income: 170, fcf: 110}}
  - {fiscal_year: 2028, statements: {revenue: 1100, op_income: 180, fcf: 120}}
  - {fiscal_year: 2029, statements: {revenue: 1200, op_income: 200, fcf: 130}}
  - {fiscal_year: 2030, statements: {revenue: 1300, op_income: 250, fcf: 143}}
`)
	seed(t, data, "stocks/TSTW/derived.yaml", "as_of: \"2031-03-01\"\nticker: TSTW\nname: Test W\ncountry: US\npe: 18.5\nyield_pct: 3.1\npayout_pct: 52\ndividend_growth_pct: {3y: 6, 5y: 7, 10y: 8}\nprice_cagr_pct: {5y: 9}\nstreak_years: {}\nrules: {}\n")
	return data
}

func peerInputs(t *testing.T, data, body string) {
	t.Helper()
	seed(t, data, "runs/2031-03-09/peer_inputs.yaml", body)
}

func TestPeersCellsComeFromTheirSource(t *testing.T) {
	data := peersData(t)
	peerInputs(t, data, `names:
  - ticker: TSTW
    peers:
      - {ticker: TSTA, isin: XX0000000001, source: "10-K 2030, Item 1 Competition"}
      - {ticker: TSTB, source: "human view commentary, 2031-01-02"}
      - {ticker: TSTZ, source: "the investor"}
`)
	var tab PeerTable
	if err := json.Unmarshal([]byte(run(t, data, "peers", "TSTW", "--run", "2031-03-09")), &tab); err != nil {
		t.Fatal(err)
	}
	if len(tab.Columns) != 4 {
		t.Fatalf("columns %+v", tab.Columns)
	}
	w, a, b, z := tab.Columns[0], tab.Columns[1], tab.Columns[2], tab.Columns[3]
	if w.Basis != PeerWatchlist || a.Basis != PeerStage2 || b.Basis != PeerOutside || z.Basis != PeerOutside {
		t.Fatalf("bases %s %s %s %s", w.Basis, a.Basis, b.Basis, z.Basis)
	}
	cell := func(c PeerColumn, k string) PeerCell { return c.Cells[k] }
	if c := cell(w, "pe"); c.Value == nil || *c.Value != 18.5 || c.Source != "derived.yaml pe" {
		t.Errorf("watchlist pe %+v", c)
	}
	if c := cell(w, "op_margin_avg_5y_pct"); c.Value == nil || *c.Value != 16.69 {
		t.Errorf("watchlist 5y margin %+v", c)
	}
	if c := cell(w, "net_debt_to_fcf"); c.Value == nil || *c.Value != 2 || !strings.Contains(c.Source, "ttm.statements.net_debt") {
		t.Errorf("watchlist net debt / FCF %+v", c)
	}
	if c := cell(w, "ev_to_fcf"); c.Value == nil || *c.Value != 62 {
		t.Errorf("watchlist EV / FCF %+v", c)
	}
	if c := cell(w, "roic_pct"); c.Value == nil || *c.Value != 14.5 || c.Source != "financial_data.yaml ratios.roic" {
		t.Errorf("watchlist roic %+v", c)
	}
	if c := cell(w, "total_return_5y_pct"); c.Value != nil || !strings.Contains(c.Gap, unavailable) {
		t.Errorf("a missing figure is not a gap: %+v", c)
	}
	if c := cell(a, "op_margin_pct"); c.Gap != PeerNoStatement {
		t.Errorf("stage-2 margin %+v", c)
	}
	if c := cell(a, "eps_growth_3y_pct"); c.Value != nil || !strings.Contains(c.Gap, "eps_growth_3y_pct") {
		t.Errorf("stage-2 eps growth %+v", c)
	}
	if c := cell(a, "pe"); c.Value != nil || !strings.Contains(c.Gap, "screen.yaml stocks[ticker=TSTA].pe") {
		t.Errorf("stage-2 pe gap %+v", c)
	}
	for k, c := range b.Cells {
		if c.Gap != PeerNotInStage2 || c.Value != nil {
			t.Errorf("stage-1 peer TSTB %s: %+v", k, c)
		}
	}
	md := run(t, data, "peers", "TSTW", "--run", "2031-03-09", "--md")
	for _, want := range []string{"| Figure | TSTW (watchlist) | TSTA (stage-2 row) | TSTB (not in stage 2) | TSTZ (not in stage 2) |",
		"18.5 (derived.yaml pe)", "not in stage 2: DATA UNAVAILABLE", "TSTA: named in 10-K 2030, Item 1 Competition"} {
		if !strings.Contains(md, want) {
			t.Errorf("md lacks %q:\n%s", want, md)
		}
	}
}

func TestPeersStageTwoRowFiguresAndPool(t *testing.T) {
	data := peersData(t)
	seed(t, data, "screen/stocks.yaml", strings.Replace(twoStagePool, "market_cap_usd_m: 50000}", "market_cap_usd_m: 50000, eps_growth_3y_pct: 4.2}", 1))
	seed(t, data, "runs/2031-03-09/screen.yaml", `as_of: "2031-03-09"
source: test
stocks:
  - {rank: 1, stage: 2, ticker: TSTA, name: Test A, isin: XX0000000001, mic: XNYS, currency: USD, sector: Utilities, group: Yielder, pe: 15, yield_pct: 7, payout_pct: 60, growth_3y_pct: 8, market_cap_usd_m: 50000, reason: "", returns: {price_cagr_pct: {5y: 4.5}, total_return_pct: {5y: 10.5}, dividend_growth_pct: {5y: 6.5}}}
funds: []
`)
	peerInputs(t, data, "names:\n  - ticker: TSTW\n    peers:\n      - {ticker: TSTA, source: \"10-K 2030, Item 1\"}\n")
	var tab PeerTable
	if err := json.Unmarshal([]byte(run(t, data, "peers", "TSTW", "--run", "2031-03-09")), &tab); err != nil {
		t.Fatal(err)
	}
	a := tab.Columns[1]
	for k, want := range map[string]float64{"pe": 15, "yield_pct": 7, "payout_pct": 60, "dividend_cagr_3y_pct": 8, "market_cap_usd_m": 50000,
		"price_cagr_5y_pct": 4.5, "total_return_5y_pct": 10.5, "dividend_cagr_5y_pct": 6.5, "eps_growth_3y_pct": 4.2} {
		if c := a.Cells[k]; c.Value == nil || *c.Value != want || c.Source == "" {
			t.Errorf("%s: %+v, want %g", k, c, want)
		}
	}
	if c := a.Cells["eps_growth_3y_pct"]; !strings.HasPrefix(c.Source, "screen/stocks.yaml") {
		t.Errorf("eps growth source %q", c.Source)
	}
	if c := a.Cells["dividend_cagr_10y_pct"]; c.Value != nil {
		t.Errorf("an absent screener figure: %+v", c)
	}
}

func TestPeerInputsAreValidated(t *testing.T) {
	data := peersData(t)
	for body, want := range map[string]string{
		"names:\n  - ticker: TSTW\n    peers:\n      - {ticker: P1, source: a}\n      - {ticker: P2, source: a}\n      - {ticker: P3, source: a}\n      - {ticker: P4, source: a}\n      - {ticker: P5, source: a}\n": "5 peers, at most 4",
		"names:\n  - ticker: TSTW\n    peers:\n      - {ticker: TSTA}\n":                           "peer TSTA has no source",
		"names:\n  - ticker: TSTQ\n    peers:\n      - {ticker: TSTA, source: \"the investor\"}\n": "TSTW has no entry",
	} {
		peerInputs(t, data, body)
		if out, err := runAny(t, data, "peers", "TSTW", "--run", "2031-03-09"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v\n%s", want, err, out)
		}
	}
}
