package pbcli

// edgar_facts_test.go - pb edgar --watchlist --facts --insiders against a made-up SEC (an httptest
// server): a US filer by ticker, a 20-F filer whose line ticker is not the SEC's found by name, a
// filer with no XBRL facts written as a gap, Form 4s of the last 12 months only, the declared
// User-Agent on every request and a Form 4 read once across runs.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
)

func testSubmissions(name string, forms, filed, docs []string) string {
	acc := make([]string, len(forms))
	for i := range forms {
		acc[i] = fmt.Sprintf("0009999990-28-%06d", i+1)
	}
	b, _ := json.Marshal(map[string]any{"name": name, "category": "Large accelerated filer", "fiscalYearEnd": "1231",
		"filings": map[string]any{"recent": map[string]any{"accessionNumber": acc, "filingDate": filed, "reportDate": make([]string, len(forms)),
			"form": forms, "items": make([]string, len(forms)), "primaryDocument": docs, "primaryDocDescription": forms}}})
	return string(b)
}

const testFacts = `{"cik": %d, "entityName": "%s", "facts": {"%s": {
  "%s": {"units": {"%s": [{"start": "2027-01-01", "end": "2027-12-31", "val": 1000000000, "fy": 2027, "fp": "FY", "form": "10-K", "filed": "2028-02-10"}]}},
  "%s": {"units": {"%s/shares": [{"start": "2027-01-01", "end": "2027-12-31", "val": 1.25, "fy": 2027, "fp": "FY", "form": "10-K", "filed": "2028-02-10"}]}}
}}}`

func TestEdgarWatchlistFactsAndInsiders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	day := func(daysAgo int) string { return time.Now().UTC().AddDate(0, 0, -daysAgo).Format("2006-01-02") }
	var mu sync.Mutex
	hits := map[string]int{}
	var badUA []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		if ua := r.Header.Get("User-Agent"); !strings.Contains(ua, "@") || strings.Contains(ua, "Mozilla") {
			badUA = append(badUA, ua)
		}
		mu.Unlock()
		switch r.URL.Path {
		case "/files/company_tickers.json":
			fmt.Fprint(w, `{"0": {"cik_str": 9999902, "ticker": "TSTC", "title": "Testco Inc"},
				"1": {"cik_str": 9999903, "ticker": "TSTOY", "title": "Testco Overseas plc"},
				"2": {"cik_str": 9999904, "ticker": "TSTN", "title": "Nofacts Corp"}}`)
		case "/submissions/CIK0009999902.json":
			fmt.Fprint(w, testSubmissions("Testco Inc", []string{"4", "10-K", "4"}, []string{day(30), day(60), day(400)},
				[]string{"xslF345X05/f4.xml", "tstc-10k.htm", "xslF345X05/f4old.xml"}))
		case "/submissions/CIK0009999903.json":
			fmt.Fprint(w, testSubmissions("Testco Overseas plc", []string{"6-K", "8-K", "20-F"}, []string{day(10), day(20), day(90)},
				[]string{"tsto-6k.htm", "tsto-8k.htm", "tsto-20f.htm"}))
		case "/submissions/CIK0009999904.json":
			fmt.Fprint(w, testSubmissions("Nofacts Corp", []string{"10-K"}, []string{day(50)}, []string{"n-10k.htm"}))
		case "/api/xbrl/companyfacts/CIK0009999902.json":
			fmt.Fprintf(w, testFacts, 9999902, "Testco Inc", "us-gaap", "Revenues", "USD", "CommonStockDividendsPerShareDeclared", "USD")
		case "/api/xbrl/companyfacts/CIK0009999903.json":
			fmt.Fprintf(w, testFacts, 9999903, "Testco Overseas plc", "ifrs-full", "Revenue", "XTS", "DividendsRecognisedAsDistributionsToOwnersPerShare", "XTS")
		case "/Archives/edgar/data/9999902/000999999028000001/f4.xml":
			fmt.Fprint(w, `<ownershipDocument><aff10b5One>1</aff10b5One><reportingOwner><reportingOwnerId><rptOwnerName>Example Officer B</rptOwnerName></reportingOwnerId>
				<reportingOwnerRelationship><isOfficer>1</isOfficer><officerTitle>CFO</officerTitle></reportingOwnerRelationship></reportingOwner>
				<nonDerivativeTable><nonDerivativeTransaction><transactionDate><value>`+day(31)+`</value></transactionDate>
				<transactionCoding><transactionCode>S</transactionCode></transactionCoding><transactionAmounts><transactionShares><value>100</value></transactionShares>
				<transactionPricePerShare><value>50</value></transactionPricePerShare></transactionAmounts></nonDerivativeTransaction></nonDerivativeTable></ownershipDocument>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldWWW, oldData := edgar.WWWBase, edgar.DataBase
	edgar.WWWBase, edgar.DataBase = srv.URL, srv.URL
	defer func() { edgar.WWWBase, edgar.DataBase = oldWWW, oldData }()

	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "watchlist.yaml"), []byte(`as_of: "2028-01-01"
source: test
items:
  - {ticker: TSTC, name: Testco Inc, kind: stock}
  - {ticker: TSTO, name: TESTCO OVERSEAS PLC, kind: stock, isin: XX0000000003}
  - {ticker: TSTN, name: Nofacts Corp, kind: stock}
  - {ticker: ZZZZ, name: Unlisted Example AG, kind: stock}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := run(t, data, "edgar", "--watchlist", "--facts", "--insiders")
	var got struct {
		Names  []map[string]any `json:"names"`
		Errors []string         `json:"errors"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.Names) != 3 || len(got.Errors) != 1 || !strings.Contains(got.Errors[0], "ZZZZ") {
		t.Fatalf("%s", out)
	}
	if got.Names[1]["resolved_by"] != "name" || got.Names[1]["cik"] != float64(9999903) {
		t.Errorf("the 20-F filer: %v", got.Names[1])
	}
	var foreign EdgarDoc
	readYAMLFile(t, filepath.Join(data, "stocks", "TSTO", "edgar.yaml"), &foreign)
	if len(filingsOf(foreign, "20-F")) != 1 || len(filingsOf(foreign, "6-K")) != 1 {
		t.Errorf("a foreign filer with an 8-K still lists its 20-F and 6-Ks: %+v", foreign.Filings)
	}
	var fo edgar.FactsDoc
	readYAMLFile(t, filepath.Join(data, "stocks", "TSTO", edgarFactsFile), &fo)
	if len(fo.Annual) != 1 || fo.Annual[0].Currency != "XTS" || *fo.Annual[0].Revenue != 1000 || *fo.Annual[0].DPS != 1.25 {
		t.Errorf("ifrs facts %+v", fo)
	}
	var none edgar.FactsDoc
	readYAMLFile(t, filepath.Join(data, "stocks", "TSTN", edgarFactsFile), &none)
	if len(none.Annual) != 0 || len(none.Gaps) != 1 || none.Gaps[0] != edgar.NoteNoXBRL {
		t.Errorf("no-XBRL gap %+v", none)
	}
	var ins InsidersDoc
	readYAMLFile(t, filepath.Join(data, "stocks", "TSTC", edgarInsidersFile), &ins)
	if ins.FormsRead != 1 || len(ins.Trades) != 1 || !ins.Trades[0].Plan10b51 || ins.Summary.SellValue != 5000 || ins.Summary.PlanSells != 1 {
		t.Errorf("insiders %+v", ins)
	}
	if hits["/Archives/edgar/data/9999902/000999999028000003/f4old.xml"] != 0 {
		t.Error("a Form 4 older than 12 months was read")
	}
	// A second run reads the filed Form 4 from the cache.
	run(t, data, "edgar", "TSTC", "--insiders")
	if n := hits["/Archives/edgar/data/9999902/000999999028000001/f4.xml"]; n != 1 {
		t.Errorf("the Form 4 was asked %d times", n)
	}
	if len(badUA) > 0 {
		t.Errorf("requests without a declared contact: %q", badUA)
	}
	md := run(t, data, "edgar", "TSTN", "--facts", "--md")
	if !strings.Contains(md, unavailable+": "+edgar.NoteNoXBRL) {
		t.Errorf("md: %s", md)
	}
}

// A Canadian filer's 40-F and 6-Ks are listed even when it also filed an 8-K.
func TestEdgarListsA40FFilerWithAn8K(t *testing.T) {
	sub := loadSubmissions(t, "clean")
	sub.Filings.Recent = loadSubmissions(t, "foreign").Filings.Recent
	sub = withRow(sub, "40-F", "2028-03-20", "2027-12-31", "0009999901-28-000110", "tstf-40f.htm")
	sub = withRow(sub, "8-K", "2028-06-20", "", "0009999901-28-000111", "tstf-8k.htm")
	doc := edgarDocFrom(sub, edgarAsOf)
	if len(filingsOf(doc, "40-F")) != 1 || len(filingsOf(doc, "6-K")) != 3 || len(filingsOf(doc, "8-K")) != 1 {
		t.Errorf("%+v", doc.Filings)
	}
	if len(doc.Notes) != 1 || !strings.Contains(doc.Notes[0], "40-F") {
		t.Errorf("notes %v", doc.Notes)
	}
}
