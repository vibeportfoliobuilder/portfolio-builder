package pbcli

// returns_connector_test.go - pb ep returns takes a connector's ten-year monthly closes and its
// ledger first and asks Eulerpool nothing for that name; a shorter series is Eulerpool's as before.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

func connectorPrices(first int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "price_history:\n  source: Test Connector\n  as_of: \"2026-12-01\"\n  interval: month\n  adjusted: split\n  line: {exchange: TEST, mic: XTST, currency: XTS}\n  closes:\n")
	v := 20.0
	for y := first; y <= 2026; y++ {
		for m := 1; m <= 12 && !(y == 2026 && m == 12); m++ {
			fmt.Fprintf(&b, "  - {date: \"%d-%02d-28\", close: %.4f}\n", y, m, v)
			v *= 1.005
		}
	}
	return b.String()
}

func TestReturnsFromTheConnectorAskEulerpoolNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		http.NotFound(w, r)
	}))
	defer srv.Close()
	old := eulerpool.DefaultBase
	eulerpool.DefaultBase = srv.URL + "/api/1/"
	defer func() { eulerpool.DefaultBase = old }()
	t.Setenv(eulerpool.KeyEnv, "made-up-test-key")

	data := dossierData(t)
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), "as_of: \"2026-12-01\"\nsource: Test Broker\n"+connectorPrices(2014)+tstdLedger(2020, 1))
	out := run(t, data, "ep", "returns", "TSTD=XX0000000011", "--benchmark", "XX0000000099")
	var rep struct {
		Names []returnsResult `json:"names"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(rep.Names) != 1 || rep.Names[0].Source != "connector" || rep.Names[0].Listing != "TEST XTST XTS" {
		t.Fatalf("%s", out)
	}
	for _, p := range asked {
		if strings.Contains(p, "XX0000000011") {
			t.Errorf("Eulerpool was asked for the name: %s", p)
		}
	}
	var f returns.Figures
	readYAMLFile(t, filepath.Join(data, "stocks", "TSTD", "returns.yaml"), &f)
	if !strings.HasPrefix(f.Source, "broker.yaml price_history (Test Connector") || !strings.Contains(f.Source, "broker.yaml dividend_payments") {
		t.Errorf("source %q", f.Source)
	}
	if f.PriceCAGR["10y"] == nil || f.TotalReturn["5y"] == nil || f.TotalReturn["10y"] != nil || f.NA["total_return_pct.10y"] != "only 6 years from broker.yaml dividend_payments" {
		t.Errorf("%+v", f)
	}
	// Nine years of closes do not cover ten: Eulerpool is asked as before.
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), "as_of: \"2026-12-01\"\nsource: Test Broker\n"+connectorPrices(2018))
	asked = nil
	out = run(t, data, "ep", "returns", "TSTD=XX0000000011", "--benchmark", "XX0000000099")
	if !strings.Contains(strings.Join(asked, " "), "XX0000000011") || strings.Contains(out, `"source":"connector"`) {
		t.Errorf("%v\n%s", asked, out)
	}
}

func TestStageTwoRowsWithAConnectorSeriesAskNothing(t *testing.T) {
	f := &fakeEP{okFor: 1 << 20}
	useFakeEP(t, f)
	data := t.TempDir()
	twoStageScreen(t, data)
	est := func() int {
		return wouldRequest(t, run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09", "--estimate", "--deep-only"))
	}
	before := est()
	writeFile(t, filepath.Join(data, "stocks", "TSTA", "broker.yaml"), "as_of: \"2026-12-01\"\nsource: Test Broker\n"+connectorPrices(2014)+tstdLedger(2014, 1))
	stockOnly := est()
	writeFile(t, filepath.Join(data, "etfs", "TSTF", "broker.yaml"), "as_of: \"2026-12-01\"\nsource: Test Broker\n"+connectorPrices(2014))
	both := est()
	// A stock's returns are 3 requests; the fund's series 2 and more.
	if before-stockOnly != 3 || stockOnly-both < 2 {
		t.Errorf("deep-only estimate: %d, with the stock's series %d, with both %d", before, stockOnly, both)
	}
	hits := f.hits.Load()
	m := decode(t, run(t, data, "ep", "returns", "--screen", "--run", "2031-03-09", "--deep-only"))
	if got := m["screen"].(map[string]any)["from_connector"]; fmt.Sprint(got) != "[TSTA XX0000000101]" {
		t.Errorf("from_connector %v", got)
	}
	if n := f.hits.Load() - hits; int(n) != both {
		t.Errorf("the vendor saw %d requests, the estimate said %d", n, both)
	}
	var doc ScreenDoc
	readYAMLFile(t, filepath.Join(data, "runs", "2031-03-09", "screen.yaml"), &doc)
	for _, c := range doc.Stocks {
		if c.Ticker == "TSTA" && (c.Returns == nil || !strings.HasPrefix(c.Returns.Source, "broker.yaml price_history") || c.Returns.TotalReturn["5y"] == nil) {
			t.Errorf("TSTA's returns %+v", c.Returns)
		}
	}
	for _, c := range doc.Funds {
		if c.Ticker == "TSTF" && (c.Returns == nil || !strings.HasPrefix(c.Returns.Source, "broker.yaml price_history") || c.Returns.PriceCAGR["10y"] == nil) {
			t.Errorf("TSTF's returns %+v", c.Returns)
		}
	}
}
