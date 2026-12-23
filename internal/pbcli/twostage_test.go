package pbcli

// twostage_test.go - the two-stage screen: unset run sizes reproduce the one-stage screen byte for
// byte; pb screen deep marks the stage-2 rows by rank, honours --include and --exclude and keeps the
// per-sector peer room; --deep-only asks only for stage-2 rows, in the estimate and in a real run; a
// stage-2 stock is copied from a young returns.yaml. Made-up rows (TST*, XX ISINs), a fake Eulerpool.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack/packtest"
)

const twoStagePool = `rows:
  - {ticker: TSTA, name: Test A, isin: XX0000000001, mic: XNYS, currency: USD, country: US, sector: Utilities, yield_pct: 7, div_growth_3y_pct: 8, payout_pct: 60, market_cap_usd_m: 50000}
  - {ticker: TSTB, name: Test B, isin: XX0000000002, mic: XNYS, currency: USD, country: US, sector: Utilities, yield_pct: 6.5, div_growth_3y_pct: 6, payout_pct: 55, market_cap_usd_m: 40000}
  - {ticker: TSTC, name: Test C, isin: XX0000000003, mic: XNYS, currency: USD, country: US, sector: Utilities, yield_pct: 6.2, div_growth_3y_pct: 5, payout_pct: 50, market_cap_usd_m: 30000}
  - {ticker: TSTD, name: Test D, isin: XX0000000004, mic: XNYS, currency: USD, country: US, sector: Energy, yield_pct: 6.1, div_growth_3y_pct: 5.5, payout_pct: 40, market_cap_usd_m: 60000}
  - {ticker: TSTE, name: Test E, isin: XX0000000005, mic: XNYS, currency: USD, country: US, sector: Energy, yield_pct: 5.5, div_growth_3y_pct: 5.2, payout_pct: 45, market_cap_usd_m: 20000}
`

const twoStageFunds = `rows:
  - {ticker: TSTF, name: Test World Fund, isin: XX0000000101, exchange: LSE, mic: XLON, currency: USD, class: Dist, asset_type: Equity ETFs}
  - {ticker: TSTG, name: Test Income Fund, isin: XX0000000102, exchange: LSE, mic: XLON, currency: USD, class: Dist, asset_type: Equity ETFs}
`

func twoStageData(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	seed(t, data, "screen/stocks.yaml", twoStagePool)
	seed(t, data, "screen/funds.yaml", twoStageFunds)
	return data
}

// withStrategy runs the rest of the test on the test packs with f applied to the strategy.
func withStrategy(t *testing.T, f func(s *pack.Strategy)) {
	t.Helper()
	s := packtest.Set()
	f(&s.Strategy)
	pack.Use(s)
	t.Cleanup(packtest.Activate)
}

func intp(n int) *int { return &n }

func TestUnsetRunSizesReproduceTodaysScreen(t *testing.T) {
	data := twoStageData(t)
	run(t, data, "screen", "draft", "--run", "2031-03-09")
	p := filepath.Join(data, "runs", "2031-03-09", "screen.yaml")
	unset, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	run(t, data, "screen", "draft", "--run", "2031-03-09", "--stocks", "100", "--funds", "30")
	explicit, _ := os.ReadFile(p)
	if !bytes.Equal(unset, explicit) {
		t.Fatalf("unset keys differ from --stocks 100 --funds 30:\n%s\n---\n%s", unset, explicit)
	}
	if bytes.Contains(unset, []byte("stage:")) {
		t.Errorf("a one-stage draft carries stage marks:\n%s", unset)
	}
	out := run(t, data, "screen", "deep", "--run", "2031-03-09")
	if !strings.Contains(out, `"changed": false`) || !strings.Contains(out, "nothing to cut") {
		t.Errorf("deep with nothing to cut: %s", out)
	}
	after, _ := os.ReadFile(p)
	if !bytes.Equal(unset, after) {
		t.Errorf("deep with unset keys rewrote the screen:\n%s", after)
	}
}

func TestPacksPrintsRunSizesAsTodaysValues(t *testing.T) {
	out := run(t, t.TempDir(), "packs", "--brief")
	if !strings.Contains(out, `"run_sizes"`) || !strings.Contains(out, "today's value") || strings.Contains(out, `"strategy_unset":["screen_stocks"`) {
		t.Errorf("packs: %s", out)
	}
}

func TestDeepMarksStageTwoByRankWithIncludeExcludeAndPeerRoom(t *testing.T) {
	withStrategy(t, func(s *pack.Strategy) { s.ScreenDeepStocks, s.ScreenDeepFunds = intp(2), intp(1) })
	data := twoStageData(t)
	run(t, data, "screen", "draft", "--run", "2031-03-09")
	var doc ScreenDoc
	p := filepath.Join(data, "runs", "2031-03-09", "screen.yaml")
	readYAMLFile(t, p, &doc)
	for _, c := range doc.Stocks {
		if c.Stage != 1 {
			t.Fatalf("a two-stage draft row is not stage 1: %+v", c)
		}
	}
	rank := map[int]string{}
	for _, c := range doc.Stocks {
		rank[c.Rank] = c.Ticker
	}
	first, second, last := rank[1], rank[2], rank[len(doc.Stocks)]
	out := run(t, data, "screen", "deep", "--run", "2031-03-09", "--exclude", first, "--include", last+",NOPE")
	readYAMLFile(t, p, &doc)
	stage := map[string]int{}
	flags := map[string]string{}
	for _, c := range doc.Stocks {
		stage[c.Ticker] = c.Stage
		flags[c.Ticker] = strings.Join(c.Flags, ";")
	}
	if stage[first] != 1 || !strings.Contains(flags[first], DeepExcludedFlag) {
		t.Errorf("excluded %s: stage %d flags %q", first, stage[first], flags[first])
	}
	if stage[last] != 2 || !strings.Contains(flags[last], DeepIncludedFlag) {
		t.Errorf("included %s: stage %d flags %q", last, stage[last], flags[last])
	}
	if stage[second] != 2 || stage[rank[3]] != 2 {
		t.Errorf("the next two by rank (%s, %s) are not stage 2: %v", second, rank[3], stage)
	}
	n2 := 0
	for _, s := range stage {
		if s == 2 {
			n2++
		}
	}
	if n2 != 3 || doc.Funds[0].Stage != 2 || doc.Funds[1].Stage != 1 {
		t.Errorf("stage 2: %d stocks (want 2 + 1 included), funds %d %d", n2, doc.Funds[0].Stage, doc.Funds[1].Stage)
	}
	if !strings.Contains(out, "NOPE: not a row of screen.yaml") {
		t.Errorf("unknown include not noted: %s", out)
	}

	// The per-sector room: each sector holding a stage-2 stock keeps its next-ranked stock.
	doc = ScreenDoc{Stocks: []ScreenCandidate{
		{Rank: 1, Ticker: "TSTA", Sector: "Utilities"}, {Rank: 2, Ticker: "TSTD", Sector: "Energy"},
		{Rank: 3, Ticker: "TSTB", Sector: "Utilities"}, {Rank: 4, Ticker: "TSTC", Sector: "Utilities"},
		{Rank: 5, Ticker: "TSTX", Sector: "Materials"}, {Rank: 6, Ticker: "TSTE", Sector: "Energy"},
	}}
	rep := screenDeep(&doc, 2, -1, 1, nil, []string{"TSTB"})
	got := map[string]int{}
	for _, c := range doc.Stocks {
		got[c.Ticker] = c.Stage
	}
	want := map[string]int{"TSTA": 2, "TSTD": 2, "TSTB": 1, "TSTC": 2, "TSTX": 1, "TSTE": 2}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("peer room: %s stage %d, want %d (%v)", k, got[k], v, rep)
		}
	}
	if r, _ := rep["peer_room"].(map[string][]string); len(r["Utilities"]) != 1 || r["Utilities"][0] != "TSTC" || len(r["Materials"]) != 0 {
		t.Errorf("peer room %v", rep["peer_room"])
	}
}

// twoStageScreen writes a run's screen.yaml with stage-1 and stage-2 rows.
func twoStageScreen(t *testing.T, data string) {
	t.Helper()
	seed(t, data, "runs/2031-03-09/screen.yaml", `as_of: "2031-03-09"
source: test
stocks:
  - {rank: 1, stage: 2, ticker: TSTA, name: Test A, isin: XX0000000001, mic: XNYS, currency: USD, country: US, sector: Utilities, group: Yielder, reason: ""}
  - {rank: 2, stage: 1, ticker: TSTB, name: Test B, isin: XX0000000002, mic: XNYS, currency: USD, country: US, sector: Utilities, group: Yielder, reason: ""}
  - {rank: 3, stage: 1, ticker: TSTC, name: Test C, isin: XX0000000003, mic: XNYS, currency: USD, country: US, sector: Utilities, group: Yielder, reason: ""}
funds:
  - {rank: 1, stage: 2, ticker: TSTF, name: Test World Fund, isin: XX0000000101, exchange: LSE, mic: XLON, currency: USD, class: Dist, bucket: all_cap, reason: ""}
  - {rank: 2, stage: 1, ticker: TSTG, name: Test Income Fund, isin: XX0000000102, exchange: LSE, mic: XLON, currency: USD, class: Dist, bucket: income, reason: ""}
`)
}

func wouldRequest(t *testing.T, out string) int {
	t.Helper()
	var r struct {
		WouldRequest int `json:"would_request"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err, out)
	}
	return r.WouldRequest
}

func TestDeepOnlySkipsStageOneRows(t *testing.T) {
	f := &fakeEP{okFor: 1 << 20}
	useFakeEP(t, f)
	data := t.TempDir()
	twoStageScreen(t, data)
	all := wouldRequest(t, run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09", "--estimate"))
	deep := wouldRequest(t, run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09", "--estimate", "--deep-only"))
	// Two stage-1 stocks at 3 requests each and one stage-1 fund at 2.
	if all-deep != 2*3+2 {
		t.Errorf("returns estimate: all %d, deep-only %d", all, deep)
	}
	eAll := wouldRequest(t, run(t, data, "screen", "enrich", "--run", "2031-03-09", "--estimate"))
	eDeep := wouldRequest(t, run(t, data, "screen", "enrich", "--run", "2031-03-09", "--estimate", "--deep-only"))
	// Two stage-1 stocks at 1 request (industry) and one stage-1 fund at 2 (facts, holdings).
	if eAll-eDeep != 2+2 || eDeep == 0 {
		t.Errorf("enrich estimate: all %d, deep-only %d", eAll, eDeep)
	}
	if b := wouldRequest(t, run(t, data, "screen", "enrich", "--run", "2031-03-09", "--estimate", "--deep-only", "--industry", "broker")); b != eDeep-1 {
		t.Errorf("--industry broker still asks for the industry: %d against %d", b, eDeep)
	}

	run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09", "--deep-only")
	run(t, data, "screen", "enrich", "--run", "2031-03-09", "--deep-only", "--industry", "broker")
	var doc ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs", "2031-03-09", "screen.yaml"), &doc)
	for _, c := range doc.Stocks {
		if (c.Stage == 2) != (c.Returns != nil) {
			t.Errorf("%s stage %d returns %v", c.Ticker, c.Stage, c.Returns != nil)
		}
		if c.Industry != "Utilities" || c.IndustrySource != "broker" {
			t.Errorf("%s industry %q from %q", c.Ticker, c.Industry, c.IndustrySource)
		}
	}
	for _, c := range doc.Funds {
		if (c.Stage == 2) != (c.Returns != nil) {
			t.Errorf("%s stage %d returns %v", c.Ticker, c.Stage, c.Returns != nil)
		}
	}
	// A stage-1 row has nothing that could render as 0: its Eulerpool figures are absent.
	b, _ := os.ReadFile(filepath.Join(data, "runs", "2031-03-09", "screen.yaml"))
	if i := bytes.Index(b, []byte("ticker: TSTB")); i < 0 || bytes.Contains(b[i:bytes.Index(b[i:], []byte("ticker: TSTC"))+i], []byte("returns:")) {
		t.Errorf("stage-1 TSTB got a returns block:\n%s", b)
	}
}

func TestStageTwoStockIsCopiedFromAYoungReturnsFile(t *testing.T) {
	f := &fakeEP{okFor: 1 << 20}
	useFakeEP(t, f)
	data := t.TempDir()
	twoStageScreen(t, data)
	today := time.Now().UTC().Format("2006-01-02")
	seed(t, data, "watchlist.yaml", "as_of: \"2031-03-01\"\nsource: test\nitems:\n  - {ticker: TSTA, kind: stock, isin: XX0000000001}\n")
	seed(t, data, "stocks/TSTA/returns.yaml", "as_of: \""+today+"\"\nsource: test fixture\nyield_pct: 4.5\nprice_cagr_pct: {1y: 3, 5y: 6.5, 10y: 7}\ntotal_return_pct: {1y: 7, 5y: 11, 10y: 12}\ndividend_growth_pct: {1y: 4, 3y: 5, 5y: 5, 10y: 6}\n")
	before := wouldRequest(t, run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09", "--deep-only", "--estimate"))
	reused := wouldRequest(t, run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09", "--deep-only", "--estimate", "--reuse-days", "30"))
	if before-reused != 3 {
		t.Errorf("reuse saves %d requests, want 3", before-reused)
	}
	run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09", "--deep-only", "--reuse-days", "30")
	var doc ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs", "2031-03-09", "screen.yaml"), &doc)
	r := doc.Stocks[0].Returns
	if r == nil || r.PriceCAGR["5y"] == nil || *r.PriceCAGR["5y"] != 6.5 || !strings.Contains(strings.Join(r.Notes, ";"), "copied from data/stocks/TSTA/returns.yaml of "+today) {
		t.Fatalf("TSTA returns %+v", r)
	}
	// Another company under the same ticker is never copied.
	data = t.TempDir()
	seed(t, data, "stocks/TSTA/returns.yaml", "as_of: \""+today+"\"\nsource: test fixture\nprice_cagr_pct: {5y: 6.5}\ntotal_return_pct: {}\ndividend_growth_pct: {}\n")
	seed(t, data, "watchlist.yaml", "as_of: \"2031-03-01\"\nsource: test\nitems:\n  - {ticker: TSTA, kind: stock, isin: XX0000000999}\n")
	seed(t, data, "runs/2031-03-10/screen.yaml", "as_of: \"2031-03-10\"\nsource: test\nstocks:\n  - {rank: 1, ticker: TSTA, name: Test A, isin: XX0000000001, mic: XNYS, currency: USD, country: US, group: Yielder, reason: \"\"}\nfunds: []\n")
	run(t, data, "ep", "returns", "--screen", "--run", "2031-03-10", "--reuse-days", "30")
	var other ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs", "2031-03-10", "screen.yaml"), &other)
	if r := other.Stocks[0].Returns; r == nil || strings.Contains(strings.Join(r.Notes, ";"), "returns.yaml") {
		t.Errorf("a different ISIN was copied: %+v", r)
	}
}

func TestTemplateShowsStageOneBlankNeverZero(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "report", "template", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`var S1 = "stage 1: broker data only"`, `r.stage === 1 && !r[c.k.split(".")[0]]`, `id="f-stage"`, "carried from", "price_plus_ttm_yield", "basis unknown"} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("template lacks %q", want)
		}
	}
}

func TestFromPicksQuotesTheStrategysGateSize(t *testing.T) {
	withStrategy(t, func(s *pack.Strategy) {
		s.WatchlistStocks = &pack.SizeRange{Min: intp(1), Max: intp(2)}
		s.WatchlistFunds = &pack.SizeRange{Min: intp(1)}
	})
	data := twoStageData(t)
	run(t, data, "screen", "draft", "--run", "2031-03-09")
	p := filepath.Join(t.TempDir(), "picks.json")
	seed(t, filepath.Dir(p), "picks.json", `{"run":"2031-03-09","stocks":["TSTA","TSTB","TSTC"],"funds":[]}`)
	out := run(t, data, "watchlist", "from-picks", p)
	if !strings.Contains(out, "gate 1 takes 1 to 2 (watchlist_stocks: 1-2)") || !strings.Contains(out, "0 funds picked; gate 1 takes at least 1 (watchlist_funds: at least 1)") {
		t.Errorf("from-picks: %s", out)
	}
	seed(t, filepath.Dir(p), "picks.json", `{"run":"2031-03-09","stocks":["TSTA"],"funds":["TSTF"]}`)
	if out := run(t, data, "watchlist", "from-picks", p); strings.Contains(out, "warning") {
		t.Errorf("inside the range: %s", out)
	}
}
