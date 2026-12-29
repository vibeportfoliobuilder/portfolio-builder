package edgar

// resolve_test.go - which registrant a line is: the ticker's holder when the names agree, the
// holder that opens like a shortened name (said so), never a holder of another name.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type tickerFile string

func (f tickerFile) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(f)))}, nil
}

func TestResolveNeverTakesAnotherCompanysTicker(t *testing.T) {
	c := New(&http.Client{Transport: tickerFile(`{
		"0": {"cik_str": 1, "ticker": "CS", "title": "ALEXANDERS INC"},
		"1": {"cik_str": 2, "ticker": "LMT", "title": "LOCKHEED MARTIN CORP"},
		"2": {"cik_str": 3, "ticker": "PRU", "title": "PRUDENTIAL FINANCIAL INC"},
		"3": {"cik_str": 4, "ticker": "PUK", "title": "PRUDENTIAL PLC"},
		"4": {"cik_str": 5, "ticker": "TSM", "title": "TAIWAN SEMICONDUCTOR MANUFACTURING CO LTD"},
		"5": {"cik_str": 6, "ticker": "LD", "title": "LD HOLDINGS INC"}}`)})
	c.Pacer = nil
	for _, x := range []struct {
		ticker, name string
		cik          int
		how          string
	}{
		{"LMT", "Lockheed Martin", 2, "ticker"},
		{"LMT", "", 2, "ticker"},
		{"LMT", "Lockheed", 2, "ticker (the SEC's name LOCKHEED MARTIN CORP opens like Lockheed)"},
		{"PRU", "Prudential plc", 4, "name"},
		{"PRU", "Prudential Financial", 3, "ticker"},
		{"TSM", "TAIWAN SEMICONDUCTOR MFG", 5, "ticker"},
	} {
		r, how, err := c.Resolve(context.Background(), x.ticker, x.name)
		if err != nil || r.CIK != x.cik || how != x.how {
			t.Errorf("%s %q: CIK %d by %q (%v), want %d by %q", x.ticker, x.name, r.CIK, how, err, x.cik, x.how)
		}
	}
	if r, how, err := c.Resolve(context.Background(), "CS", "AXA"); !errors.Is(err, ErrNotARegistrant) {
		t.Errorf("CS as AXA resolved to %+v by %q (%v)", r, how, err)
	}
}

func TestCompanyFactsReadBothCIKShapes(t *testing.T) {
	for _, cik := range []string{`42`, `"0000000042"`} {
		var f CompanyFacts
		if err := json.Unmarshal([]byte(`{"cik": `+cik+`, "entityName": "Example Realty", "facts": {}}`), &f); err != nil || f.CIK != 42 || f.EntityName != "Example Realty" {
			t.Errorf("cik %s: %+v (%v)", cik, f, err)
		}
	}
}
