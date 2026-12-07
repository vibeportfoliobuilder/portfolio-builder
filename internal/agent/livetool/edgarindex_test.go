package livetool

// edgarindex_test.go - a filing's index URL from edgar.yaml opens, and records the filing's own
// documents so an exhibit can be read next; an EDGAR address of another registrant stays refused.
// The filing is made up (CIK 9999901).

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	indexPath   = "/Archives/edgar/data/9999901/000999990128000092/0009999901-28-000092-index.htm"
	exhibitPath = "/Archives/edgar/data/9999901/000999990128000092/tstf-ex161.htm"
	otherCIK    = "/Archives/edgar/data/8888802/000888880228000001/other.htm"
)

// edgarServer serves the made-up index and a page for every other path, and an edgar.yaml that
// names the filing as pb edgar writes it.
func edgarServer(t *testing.T) (srv *httptest.Server, dir, edgarYAML string) {
	t.Helper()
	index, err := os.ReadFile(filepath.Join("testdata", "edgar", "index.htm"))
	if err != nil {
		t.Fatal(err)
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == indexPath {
			_, _ = w.Write(index)
			return
		}
		_, _ = w.Write([]byte("<html><body><p>Document " + r.URL.Path + "</p></body></html>"))
	}))
	t.Cleanup(srv.Close)
	tmpl, err := os.ReadFile(filepath.Join("testdata", "edgar", "edgar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	edgarYAML = filepath.Join(dir, "edgar.yaml")
	if err := os.WriteFile(edgarYAML, []byte(strings.ReplaceAll(string(tmpl), "BASE", srv.URL)), 0o644); err != nil {
		t.Fatal(err)
	}
	return srv, dir, edgarYAML
}

func TestAFilingIndexFromEdgarYAMLOpensAndRecordsItsDocuments(t *testing.T) {
	srv, dir, input := edgarServer(t)
	f := NewFetcher(nil, dir, []string{input}, day("2028-11-19"))

	out, err := f.Fetch(context.Background(), FetchArgs{URL: srv.URL + indexPath})
	if err != nil {
		t.Fatalf("the index URL edgar.yaml names was refused: %v", err)
	}
	for _, want := range []string{
		"3 LETTER OF THE FORMER AUDITOR tstf-ex161.htm EX-16.1 4100: " + srv.URL + exhibitPath,
		srv.URL + "/Archives/edgar/data/9999901/000999990128000092/tstf-8k-20280519.htm",
		srv.URL + "/Archives/edgar/data/9999901/000999990128000092/tstf-ex991.htm",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the answer does not list %q:\n%s", want, out)
		}
	}
	_, listed, ok := strings.Cut(out, "The filing's documents")
	if !ok {
		t.Fatalf("no document list:\n%s", out)
	}
	if strings.Contains(listed, "8888802") || strings.Contains(listed, "browse-edgar") {
		t.Errorf("a document outside the filing's folder was listed:\n%s", listed)
	}
	if strings.Contains(listed, ".xsd") || strings.Contains(listed, "logo.jpg") {
		t.Errorf("an XBRL schema or an image was listed:\n%s", listed)
	}

	// The auditor's letter was never in a data file; the index made it evidence.
	got, err := f.Fetch(context.Background(), FetchArgs{URL: srv.URL + exhibitPath})
	if err != nil {
		t.Fatalf("an exhibit the index listed was refused: %v", err)
	}
	if !strings.Contains(got, "Document "+exhibitPath) {
		t.Errorf("exhibit text: %s", got)
	}
}

func TestAnEDGARAddressOfAnotherRegistrantIsRefused(t *testing.T) {
	srv, dir, input := edgarServer(t)
	f := NewFetcher(nil, dir, []string{input}, day("2028-11-19"))
	if _, err := f.Fetch(context.Background(), FetchArgs{URL: srv.URL + indexPath}); err != nil {
		t.Fatal(err)
	}
	// Linked from the index, but not this filing's: still not evidence.
	for _, p := range []string{otherCIK, "/Archives/edgar/data/8888802/000888880228000001/0008888802-28-000001-index.htm"} {
		if _, err := f.Fetch(context.Background(), FetchArgs{URL: srv.URL + p}); !errors.Is(err, ErrNoProvenance) {
			t.Errorf("%s: want ErrNoProvenance, got %v", p, err)
		}
	}
}

func TestOnlyAFilingIndexListsDocuments(t *testing.T) {
	srv, dir, input := edgarServer(t)
	f := NewFetcher(nil, dir, []string{input}, day("2028-11-19"))
	out, err := f.Fetch(context.Background(), FetchArgs{URL: srv.URL + "/Archives/edgar/data/9999901/000999990128000092/tstf-8k-20280519.htm"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "The filing's documents") {
		t.Errorf("a primary document was read as an index:\n%s", out)
	}
}
