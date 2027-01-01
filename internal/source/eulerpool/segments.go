package eulerpool

// segments.go - two sections of financial_data.yaml only --sections asks for: revenue by segment, and
// links to a company's filings. Each is a second source behind the company's own report: the vendor has
// no segments for many names, and its filing lists differ in depth by country.

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	segmentYears = 5
	filingsKept  = 15
	filingMonths = 15
	// secondSource is what both sections say of themselves.
	secondSource = "eulerpool, second source: check a figure or a link against the company's own document"
)

// Segments is the revenue by reportable segment, the newest fiscal years.
type Segments struct {
	Note    string          `yaml:"note"`
	Periods []SegmentPeriod `yaml:"periods"`
}

// SegmentPeriod is one fiscal year; money in millions of Currency. SourceRef is the filing the vendor names.
type SegmentPeriod struct {
	PeriodEnd string    `yaml:"period_end"`
	Currency  string    `yaml:"currency"`
	Total     *float64  `yaml:"total_revenue,omitempty"`
	SourceRef string    `yaml:"source_ref,omitempty"`
	Segments  []Segment `yaml:"segments"`
}

// Segment is one segment's revenue, as the filing names it where the vendor's name differs.
type Segment struct {
	Name       string   `yaml:"name"`
	ReportedAs string   `yaml:"reported_as,omitempty"`
	Revenue    *float64 `yaml:"revenue,omitempty"`
	SharePct   *float64 `yaml:"share_pct,omitempty"`
}

// Filings are links to the company's documents, newest first.
type Filings struct {
	Note string       `yaml:"note"`
	Rows []FilingLink `yaml:"rows"`
}

// FilingLink is one document at its regulator or exchange.
type FilingLink struct {
	Published string `yaml:"published"`
	Type      string `yaml:"type,omitempty"`
	Title     string `yaml:"title,omitempty"`
	Country   string `yaml:"country,omitempty"`
	Source    string `yaml:"source,omitempty"`
	Language  string `yaml:"language,omitempty"`
	URL       string `yaml:"url"`
}

func (c *Client) fetchSegments(ctx context.Context, s *fetchState, isin string, now time.Time) {
	s.d.Segments = nil
	var v struct {
		Periods []struct {
			End      string `json:"period_end"`
			Currency string `json:"currency"`
			Total    Num    `json:"total_revenue"`
			Ref      string `json:"source_ref"`
			Segments []struct {
				Segment    string `json:"segment"`
				ReportedAs string `json:"reported_as"`
				Revenue    Num    `json:"revenue"`
				Share      Num    `json:"share_pct"`
			} `json:"segments"`
		} `json:"periods"`
	}
	q := url.Values{"basis": {"segment"}, "frequency": {"annual"}, "from": {day(now.AddDate(-segmentYears, 0, 0))}}
	if !s.soft(ctx, "revenue segments", c.getJSON(ctx, "equity/revenue-segments/"+seg(isin), q, c.fundamentTTL(), &v)) {
		return
	}
	mil := func(n Num) *float64 {
		if !n.OK {
			return nil
		}
		return round(f(n.V/1e6), 2)
	}
	out := &Segments{Note: secondSource}
	for _, p := range v.Periods {
		sp := SegmentPeriod{PeriodEnd: day10(p.End), Currency: p.Currency, Total: mil(p.Total), SourceRef: p.Ref}
		for _, g := range p.Segments {
			row := Segment{Name: g.Segment, Revenue: mil(g.Revenue), SharePct: round(g.Share.Ptr(), 2)}
			if !strings.EqualFold(g.ReportedAs, g.Segment) {
				row.ReportedAs = g.ReportedAs
			}
			sp.Segments = append(sp.Segments, row)
		}
		if len(sp.Segments) > 0 {
			out.Periods = append(out.Periods, sp)
		}
	}
	if len(out.Periods) == 0 {
		s.gap("eulerpool: no revenue segments for this name")
		return
	}
	slices.SortFunc(out.Periods, func(a, b SegmentPeriod) int { return strings.Compare(a.PeriodEnd, b.PeriodEnd) })
	s.d.Segments = out
}

func (c *Client) fetchFilings(ctx context.Context, s *fetchState, isin string, now time.Time) {
	s.d.Filings = nil
	var v []struct {
		Published string `json:"published"`
		Type      string `json:"type"`
		Title     string `json:"title"`
		Country   string `json:"country"`
		Source    string `json:"source"`
		Language  string `json:"language"`
		URL       string `json:"url"`
	}
	q := url.Values{"limit": {"400"}, "from": {day(now.AddDate(0, -filingMonths, 0))}}
	if !s.soft(ctx, "company filings", c.getJSON(ctx, "events/filings/"+seg(isin), q, c.fundamentTTL(), &v)) {
		return
	}
	out := &Filings{Note: secondSource}
	for _, r := range v {
		u, err := url.Parse(strings.TrimSpace(r.URL))
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
			continue
		}
		out.Rows = append(out.Rows, FilingLink{Published: day10(r.Published), Type: r.Type, Title: clip(r.Title, 160), Country: r.Country, Source: r.Source, Language: r.Language, URL: u.String()})
	}
	if len(out.Rows) == 0 {
		s.gap("eulerpool: no company filings for this name in the last %d months", filingMonths)
		return
	}
	// The reports first: a year's list is mostly holdings notices.
	rank := func(f FilingLink) int {
		for i, t := range []string{"annual report", "interim report", "results", "dividend"} {
			if strings.EqualFold(f.Type, t) {
				return i
			}
		}
		return 9
	}
	slices.SortStableFunc(out.Rows, func(a, b FilingLink) int { return rank(a) - rank(b) })
	out.Rows = out.Rows[:min(filingsKept, len(out.Rows))]
	slices.SortStableFunc(out.Rows, func(a, b FilingLink) int { return strings.Compare(b.Published, a.Published) })
	s.d.Filings = out
}

// BankMeeting is one rate decision of a central bank, from calendar/central-bank-meetings.
type BankMeeting struct {
	Bank      string `yaml:"bank"`
	Decision  string `yaml:"decision"`
	Effective string `yaml:"effective,omitempty"`
	Tentative bool   `yaml:"tentative,omitempty"`
	URL       string `yaml:"url,omitempty"`
}

// bankMeetings reads the coming rate decisions of the Fed, the ECB and the Bank of England. The vendor
// misses a meeting now and then, so the gap names the banks' own calendars as the first source.
func (c *Client) bankMeetings(ctx context.Context, s *fetchState, now time.Time) []BankMeeting {
	var v []struct {
		Bank      string `json:"bank"`
		Date      string `json:"meeting_date"`
		Effective string `json:"effective_date"`
		Tentative bool   `json:"tentative"`
		URL       string `json:"source_url"`
	}
	q := url.Values{"from": {day(now)}, "to": {day(now.AddDate(1, 0, 0))}}
	err := c.getJSON(ctx, "calendar/central-bank-meetings", q, TTLMacro, &v)
	if errors.Is(err, ErrNotFound) || !s.soft(ctx, "central-bank meetings", err) {
		return nil
	}
	var out []BankMeeting
	for _, r := range v {
		if r.Bank != "" && day10(r.Date) >= day(now) {
			out = append(out, BankMeeting{Bank: r.Bank, Decision: day10(r.Date), Effective: day10(r.Effective), Tentative: r.Tentative, URL: r.URL})
		}
	}
	slices.SortStableFunc(out, func(a, b BankMeeting) int { return strings.Compare(a.Decision, b.Decision) })
	if len(out) > 0 {
		s.gap("eulerpool: central_bank_meetings is a second source and can miss a meeting: the bank's own calendar (url) decides")
	}
	return out
}
