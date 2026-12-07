package livetool

// edgarindex.go - an EDGAR filing index lists the filing's own documents: an 8-K's press release,
// a 4.01's auditor letter (Exhibit 16.1). Opening the index records those documents, and only
// those (the same accession folder), so they can be opened next: each address is still evidence,
// never a wildcard over sec.gov.

import (
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// readableDocs are the extensions of the filing documents worth recording.
var readableDocs = []string{".htm", ".html", ".txt", ".pdf"}

var (
	// filingIndexPath is an index page's path; the first group is the accession folder.
	filingIndexPath = regexp.MustCompile(`^(/Archives/edgar/data/\d+/\d{18})/\d{10}-\d{2}-\d{6}-index\.html?$`)
	tableRow        = regexp.MustCompile(`(?is)<tr\b.*?</tr>`)
	hrefAttr        = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*["']([^"']+)["']`)
	spaces          = regexp.MustCompile(`\s+`)
)

// filingDocuments are the documents an EDGAR filing index at u lists, one per table row, titled by
// the row (sequence, description, document, type). Nil for any other page.
func filingDocuments(u *url.URL, body []byte) []Source {
	m := filingIndexPath.FindStringSubmatch(u.Path)
	if m == nil {
		return nil
	}
	folder := m[1] + "/"
	var out []Source
	seen := map[string]bool{u.String(): true}
	for _, row := range tableRow.FindAll(body, -1) {
		h := hrefAttr.FindSubmatch(row)
		if h == nil {
			continue
		}
		href := html.UnescapeString(string(h[1]))
		// An inline-XBRL document is linked through the viewer; the document is its doc parameter.
		href = strings.TrimPrefix(href, "/ix?doc=")
		ref, err := url.Parse(href)
		if err != nil {
			continue
		}
		doc := u.ResolveReference(ref)
		if doc.Scheme != u.Scheme || doc.Host != u.Host || !strings.HasPrefix(doc.Path, folder) || doc.RawQuery != "" || doc.Fragment != "" {
			continue
		}
		// Documents a reader can read; not the XBRL schemas, instance files and images.
		if ext := strings.ToLower(path.Ext(doc.Path)); !slices.Contains(readableDocs, ext) {
			continue
		}
		if s := doc.String(); !seen[s] {
			seen[s] = true
			title := html.UnescapeString(anyTag.ReplaceAllString(string(row), " "))
			out = append(out, Source{URL: s, Title: strings.TrimSpace(spaces.ReplaceAllString(title, " "))})
		}
	}
	return out
}
