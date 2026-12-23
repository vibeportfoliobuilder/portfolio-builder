package edgar

// insiders.go - Form 4 (pb edgar --insiders): the open-market purchases and sales an insider
// reported, read from the filing's own XML document, with a 10b5-1 plan sale marked when the
// form says so (the checkbox filed since 2023, or a footnote naming the rule).

import (
	"context"
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Form4 is the insider form; an amendment is "4/A".
const Form4 = "4"

// The transaction codes of an open-market trade (Form 4, General Instruction 8).
const (
	CodePurchase = "P" // open-market or private purchase
	CodeSale     = "S" // open-market or private sale
)

// InsiderTrade is one open-market purchase or sale on a Form 4.
type InsiderTrade struct {
	Insider string `yaml:"insider" json:"insider"`
	Role    string `yaml:"role,omitempty" json:"role,omitempty"`
	Date    string `yaml:"date" json:"date"`
	// Side is buy or sell; Code the form's transaction code (P or S).
	Side   string   `yaml:"side" json:"side"`
	Code   string   `yaml:"code" json:"code"`
	Shares float64  `yaml:"shares" json:"shares"`
	Price  *float64 `yaml:"price,omitempty" json:"price,omitempty"`
	// SharesAfter is what the insider owned after the trade, as reported.
	SharesAfter *float64 `yaml:"shares_after,omitempty" json:"shares_after,omitempty"`
	Security    string   `yaml:"security,omitempty" json:"security,omitempty"`
	// Plan10b51 marks a trade the form says was made under a Rule 10b5-1 plan.
	Plan10b51 bool   `yaml:"plan_10b5_1,omitempty" json:"plan_10b5_1,omitempty"`
	Accession string `yaml:"accession" json:"accession"`
	URL       string `yaml:"url" json:"url"`
}

// form4Doc is the part of the ownershipDocument schema read here.
type form4Doc struct {
	XMLName   xml.Name `xml:"ownershipDocument"`
	Aff10b5   string   `xml:"aff10b5One"`
	Owners    []owner  `xml:"reportingOwner"`
	NonDeriv  []txn    `xml:"nonDerivativeTable>nonDerivativeTransaction"`
	Footnotes []struct {
		ID   string `xml:"id,attr"`
		Text string `xml:",chardata"`
	} `xml:"footnotes>footnote"`
}

type owner struct {
	Name string `xml:"reportingOwnerId>rptOwnerName"`
	Rel  struct {
		Director  string `xml:"isDirector"`
		Officer   string `xml:"isOfficer"`
		TenPct    string `xml:"isTenPercentOwner"`
		Other     string `xml:"isOther"`
		Title     string `xml:"officerTitle"`
		OtherText string `xml:"otherText"`
	} `xml:"reportingOwnerRelationship"`
}

type txn struct {
	Security string `xml:"securityTitle>value"`
	Date     string `xml:"transactionDate>value"`
	Code     string `xml:"transactionCoding>transactionCode"`
	Shares   string `xml:"transactionAmounts>transactionShares>value"`
	Price    string `xml:"transactionAmounts>transactionPricePerShare>value"`
	AD       string `xml:"transactionAmounts>transactionAcquiredDisposedCode>value"`
	After    string `xml:"postTransactionAmounts>sharesOwnedFollowingTransaction>value"`
	Inner    string `xml:",innerxml"`
}

var footnoteRef = regexp.MustCompile(`footnoteId\s+id="([^"]+)"`)

// ParseForm4 reads a Form 4 XML document's open-market trades (codes P and S, the non-derivative
// table). The accession and URL are the caller's, copied onto each trade.
func ParseForm4(b []byte, accession, url string) ([]InsiderTrade, error) {
	var d form4Doc
	if err := xml.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("edgar: form 4 %s: %w", accession, err)
	}
	var names, roles []string
	for _, o := range d.Owners {
		names = append(names, strings.TrimSpace(o.Name))
		roles = append(roles, o.role())
	}
	notes := map[string]string{}
	for _, f := range d.Footnotes {
		notes[f.ID] = f.Text
	}
	plan := isTrue(d.Aff10b5)
	var out []InsiderTrade
	for _, t := range d.NonDeriv {
		code := strings.ToUpper(strings.TrimSpace(t.Code))
		if code != CodePurchase && code != CodeSale {
			continue
		}
		shares, ok := number(t.Shares)
		if !ok {
			continue
		}
		tr := InsiderTrade{Insider: strings.Join(names, "; "), Role: strings.Join(nonEmpty(roles), "; "), Date: day10(t.Date),
			Code: code, Side: "buy", Shares: shares, Security: strings.TrimSpace(t.Security), Accession: accession, URL: url}
		if code == CodeSale {
			tr.Side = "sell"
		}
		if p, ok := number(t.Price); ok {
			tr.Price = &p
		}
		if a, ok := number(t.After); ok {
			tr.SharesAfter = &a
		}
		tr.Plan10b51 = plan && code == CodeSale
		for _, m := range footnoteRef.FindAllStringSubmatch(t.Inner, -1) {
			if mentions10b51(notes[m[1]]) {
				tr.Plan10b51 = true
			}
		}
		out = append(out, tr)
	}
	return out, nil
}

func (o owner) role() string {
	var r []string
	if isTrue(o.Rel.Director) {
		r = append(r, "director")
	}
	if isTrue(o.Rel.Officer) {
		r = append(r, strings.TrimSpace("officer "+strings.TrimSpace(o.Rel.Title)))
	}
	if isTrue(o.Rel.TenPct) {
		r = append(r, "10% owner")
	}
	if isTrue(o.Rel.Other) {
		r = append(r, strings.TrimSpace("other "+strings.TrimSpace(o.Rel.OtherText)))
	}
	return strings.Join(r, ", ")
}

var plan10b51 = regexp.MustCompile(`(?i)10b5-1`)

func mentions10b51(s string) bool { return plan10b51.MatchString(s) }

func isTrue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "y", "yes":
		return true
	}
	return false
}

func number(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", ""), 64)
	return v, err == nil
}

func day10(s string) string {
	s = strings.TrimSpace(s)
	return s[:min(10, len(s))]
}

func nonEmpty(xs []string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

// Form4s lists the Form 4 filings (amendments included) filed since from, newest first.
func (s Submissions) Form4s(from time.Time) []Filing {
	var out []Filing
	for _, f := range s.Rows() {
		if sameForm(f.Form, Form4) && !f.Filed.Before(from) {
			out = append(out, f)
		}
	}
	return out
}

// xslPrefix is the rendering directory EDGAR puts before a Form 4's XML (xslF345X05/…): the
// document without it is the filed XML itself.
var xslPrefix = regexp.MustCompile(`/xsl[^/]*/`)

// Form4XMLURL is the address of a Form 4's raw XML, from its primary document's address.
func Form4XMLURL(f Filing) string {
	return xslPrefix.ReplaceAllString(f.DocURL, "/")
}

// DocCache keeps filing documents across runs; a filed document never changes, so an entry
// never expires. nil is no cache.
type DocCache interface {
	Get(url string) ([]byte, bool)
	Put(url string, body []byte)
}

// CachedDocument reads a filing document through c.Docs: a hit makes no request.
func (c *Client) CachedDocument(ctx context.Context, url string) ([]byte, error) {
	if c.Docs != nil {
		if b, ok := c.Docs.Get(url); ok {
			return b, nil
		}
	}
	b, err := c.fetch(ctx, url)
	if err != nil {
		return nil, err
	}
	if c.Docs != nil {
		c.Docs.Put(url, b)
	}
	return b, nil
}
