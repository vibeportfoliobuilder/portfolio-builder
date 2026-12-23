package pbcli

// newsclass.go - a fund's headlines tagged by share class: the same strategy often trades as a US
// fund and a UCITS line under one ticker, and the other line's news and distributions are not this
// one's. An item is another class's when the feed tagged it with another ISIN, or its headline names
// a listing of the other domicile; pb news list labels it, and with --dedupe drops it (counted).

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/agent/livetool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

var (
	// usListing is a headline naming a US exchange listing: "(NASDAQ:TSTQ)", "NYSE Arca: TSTQ".
	usListing = regexp.MustCompile(`(?i)\b(nasdaq|nyse ?arca|nyse ?american|nyse|bats|cboe)\s*:\s*[A-Z][A-Z.]{0,6}\b`)
	// ucitsLine is a headline naming a UCITS (European) share class.
	ucitsLine = regexp.MustCompile(`(?i)\bucits\b`)
)

// fundISIN is the fund's ISIN: the watchlist row's, else broker.yaml fund.isin, else financial_data.yaml's.
func (e *env) fundISIN(t target) string {
	if t.Item != nil && t.Item.ISIN != "" {
		return strings.ToUpper(t.Item.ISIN)
	}
	var ly broker.ETF
	if ok, _ := e.readYAML(&ly, "etfs", t.Ticker, broker.File); ok && ly.Fund != nil && ly.Fund.ISIN != "" {
		return strings.ToUpper(ly.Fund.ISIN)
	}
	var f eulerpool.ETFDossier
	if ok, _ := e.readYAML(&f, "etfs", t.Ticker, "financial_data.yaml"); ok {
		return strings.ToUpper(f.ISIN)
	}
	return ""
}

// otherClass says why a fund's item is another share class's, or "".
func otherClass(r livetool.NewsRecord, isin string) string {
	if isin == "" {
		return ""
	}
	if r.ISIN != "" {
		if !strings.EqualFold(r.ISIN, isin) {
			return "another share class (ISIN " + strings.ToUpper(r.ISIN) + ")"
		}
		return ""
	}
	us := strings.HasPrefix(isin, "US")
	switch {
	case !us && usListing.MatchString(r.Headline):
		return "another share class (a US-listed fund; this line's ISIN is " + isin + ")"
	case us && ucitsLine.MatchString(r.Headline):
		return "another share class (a UCITS line; this fund's ISIN is " + isin + ")"
	}
	return ""
}

// splitClasses takes out a fund's items of another share class when drop is set (counting each under
// its reason), and returns every such item's label by article id either way.
func splitClasses(rows []livetool.NewsRecord, isin string, drop bool, dropped map[string]int) ([]livetool.NewsRecord, map[string]string) {
	labels := map[string]string{}
	var keep []livetool.NewsRecord
	for _, r := range rows {
		why := otherClass(r, isin)
		if why == "" {
			keep = append(keep, r)
			continue
		}
		labels[r.ArticleID] = why
		if drop {
			dropped[why]++
			continue
		}
		keep = append(keep, r)
	}
	return keep, labels
}

// classNote is the listing's line on share classes, for --md.
func classNote(l NewsListing) string {
	if l.ShareClass == "" {
		return ""
	}
	return fmt.Sprintf("Share class: %s; items of another class are labelled, and dropped with --dedupe.\n", l.ShareClass)
}
