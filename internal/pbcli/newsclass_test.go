package pbcli

// newsclass_test.go - a fund's headlines of another share class are labelled, and dropped (counted)
// with --dedupe (a made-up UCITS line TSTQ and its US namesake).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const classNews = `items:
- {vendor: feed, article_id: n1, publisher: Wire One, headline: "Test Equity Income Fund (NASDAQ:TSTQ) declares monthly distribution of $0.45", published_at: "2030-03-01T10:00:00Z"}
- {vendor: feed, article_id: n2, publisher: Wire One, headline: "Test Equity Income UCITS ETF passes 1bn in assets", published_at: "2030-03-02T10:00:00Z"}
- {vendor: feed, article_id: n3, publisher: Wire Two, headline: "Test Equity Income distribution set", published_at: "2030-03-03T10:00:00Z", isin: US0000000002}
- {vendor: feed, article_id: n4, publisher: Wire Two, headline: "Test Equity Income line declares its distribution", published_at: "2030-03-04T10:00:00Z", isin: XX0000000003}
`

func classData(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	dir := filepath.Join(data, "etfs", "TSTQ")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "news.yaml"), []byte(classNews), 0o644)
	os.WriteFile(filepath.Join(data, "watchlist.yaml"), []byte("as_of: x\nsource: t\nitems:\n  - {ticker: TSTQ, kind: etf, isin: XX0000000003}\n"), 0o644)
	return data
}

func TestNewsListLabelsAnotherShareClass(t *testing.T) {
	data := classData(t)
	var v struct {
		Names []NewsListing `json:"names"`
	}
	if err := json.Unmarshal([]byte(run(t, data, "news", "list", "TSTQ")), &v); err != nil {
		t.Fatal(err)
	}
	l := v.Names[0]
	got := map[string]string{}
	for _, it := range l.Items {
		got[it.ID] = it.Class
	}
	if l.ShareClass != "XX0000000003" || l.Shown != 4 || !strings.Contains(got["n1"], "a US-listed fund") || got["n2"] != "" ||
		got["n3"] != "another share class (ISIN US0000000002)" || got["n4"] != "" {
		t.Fatalf("%+v", l)
	}
	md := run(t, data, "news", "list", "TSTQ", "--dedupe", "--md")
	if !strings.Contains(md, "2 of 4 items") || !strings.Contains(md, "1 another share class (ISIN US0000000002)") || !strings.Contains(md, "Share class: XX0000000003") ||
		!strings.Contains(md, "\nn2 2030-03-02") || strings.Contains(md, "\nn1 ") || strings.Contains(md, "\nn3 ") {
		t.Errorf("dedupe:\n%s", md)
	}
	// A US fund: the UCITS headline is the other class.
	os.WriteFile(filepath.Join(data, "watchlist.yaml"), []byte("as_of: x\nsource: t\nitems:\n  - {ticker: TSTQ, kind: etf, isin: US0000000002}\n"), 0o644)
	json.Unmarshal([]byte(run(t, data, "news", "list", "TSTQ")), &v)
	for _, it := range v.Names[0].Items {
		if (it.ID == "n2") != strings.Contains(it.Class, "a UCITS line") {
			t.Errorf("US fund: %s %q", it.ID, it.Class)
		}
	}
}
