package pbcli

// report_names_test.go - pb report build hands the page what a connector saved: the stock's
// consensus split (derived.yaml) and, for a fund, its human view (made-up data).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func reportNamesData(t *testing.T) string {
	t.Helper()
	data := getData(t)
	if err := os.WriteFile(filepath.Join(data, "stocks", "PLAIN", "broker.yaml"), []byte(consensusBroker), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, data, "derive", "PLAIN")
	return data
}

func TestReportCarriesTheConsensusSplit(t *testing.T) {
	data := reportNamesData(t)
	e := &env{data: data, now: time.Now}
	doc, err := e.reportDoc("2030-03-08")
	if err != nil {
		t.Fatal(err)
	}
	n := reportNameOf(t, doc, "PLAIN")
	bc, _ := n.Derived.(map[string]any)["broker_consensus"].(map[string]any)
	if bc["buy"] != 16 || bc["hold"] != 5 || bc["sell"] != 2 || bc["buy_share_change_pp"] != 13.6 || bc["eps_next_estimate"] != 1.52 {
		t.Errorf("broker_consensus on the page: %v", bc)
	}
	out := filepath.Join(t.TempDir(), "index.html")
	run(t, data, "report", "build", "--run", "2030-03-08", "--out", out)
	html, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `"buy_share_change_pp":13.6`) {
		t.Error("the built page does not embed the consensus split")
	}
}

func reportNameOf(t *testing.T, doc *reportDoc, ticker string) reportName {
	t.Helper()
	for _, n := range doc.Names {
		if n.Ticker == ticker {
			return n
		}
	}
	t.Fatalf("%s not in the report", ticker)
	return reportName{}
}

// One document holds both: the stock's consensus split and the fund's (model) human view.
func TestReportCarriesTheFundsHumanView(t *testing.T) {
	data := fundViewData(t)
	if err := os.WriteFile(filepath.Join(data, "stocks", "PLAIN", "broker.yaml"), []byte(consensusBroker), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, data, "derive", "PLAIN")
	doc, err := (&env{data: data, now: time.Now}).reportDoc("2030-03-08")
	if err != nil {
		t.Fatal(err)
	}
	fund := reportNameOf(t, doc, "FUND")
	hv, _ := fund.HumanView.(map[string]any)
	fv, _ := hv["fund"].(map[string]any)
	if hv["covered"] != false || fv["medalist"] != "Silver" || fv["people"] != "Above Average" {
		t.Errorf("FUND human_view: %v", hv)
	}
	bc, _ := reportNameOf(t, doc, "PLAIN").Derived.(map[string]any)["broker_consensus"].(map[string]any)
	if bc["buy"] != 16 || bc["hold"] != 5 || bc["sell"] != 2 {
		t.Errorf("PLAIN broker_consensus: %v", bc)
	}
}
