package eulerpool

// secondsource_test.go - the parts that stand behind a better source, on made-up answers: revenue segments,
// filing links, meeting dates and the market's exchange rate.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSegmentsAndFilingsOnlyOnRequest(t *testing.T) {
	b := londonStock()
	b["equity/revenue-segments"] = `{"periods":[{"period_end":"2025-12-31","currency":"GBP","total_revenue":120000000,"source_ref":"TEST-1","segments":[{"segment":"Tools","reported_as":"tools","revenue":90000000,"share_pct":75},{"segment":"Toys","reported_as":"Play","revenue":30000000,"share_pct":25}]},{"period_end":"2024-12-31","currency":"GBP","segments":[]}]}`
	rows := []string{`{"published":"2026-03-01","type":"annual report","title":"Annual Report 2025","country":"GB","source":"TEST","language":"en","url":"https://example.com/ar"}`, `{"published":"2026-09-09","type":"results","title":"no link","url":"ftp://example.com/r"}`}
	for i := range 20 {
		rows = append(rows, fmt.Sprintf(`{"published":"2026-10-%02d","type":"holding","title":"Holding notice","url":"https://example.com/h%d"}`, i+1, i))
	}
	b["events/filings"] = "[" + strings.Join(rows, ",") + "]"
	d := fetched(t, context.Background(), b)
	if d.Segments != nil || d.Filings != nil {
		t.Fatal("a full fetch asked for them")
	}
	d, err := answers(t, b).Refresh(context.Background(), d, []string{SectionSegments, SectionFilings})
	if err != nil {
		t.Fatal(err)
	}
	if s := d.Segments; s == nil || len(s.Periods) != 1 || val(s.Periods[0].Total) != "120" || s.Periods[0].Segments[0].ReportedAs != "" || s.Periods[0].Segments[1].ReportedAs != "Play" || !strings.Contains(s.Note, "second source") {
		t.Errorf("segments %+v", s)
	}
	// Fifteen rows, the annual report among them though twenty notices are newer; no link that is not one.
	last := FilingLink{}
	if f := d.Filings; f == nil || len(f.Rows) != filingsKept || !strings.Contains(f.Note, "second source") {
		t.Fatalf("filings %+v", f)
	} else {
		last = f.Rows[len(f.Rows)-1]
		for _, r := range f.Rows {
			if !strings.HasPrefix(r.URL, "https://") {
				t.Errorf("a link of another kind: %+v", r)
			}
		}
	}
	if last.Title != "Annual Report 2025" || last.Published != "2026-03-01" {
		t.Errorf("last %+v", last)
	}
	// A vendor without them leaves a gap each, and no block.
	d, err = answers(t, londonStock()).Refresh(context.Background(), d, []string{SectionSegments, SectionFilings})
	if gaps := strings.Join(d.DataGaps, "\n"); err != nil || d.Segments != nil || d.Filings != nil || !strings.Contains(gaps, "revenue segments") || !strings.Contains(gaps, "company filings") {
		t.Errorf("%v %q", err, gaps)
	}
}

func macroOf(t *testing.T, body map[string]string, opt MacroOptions) *Macro {
	t.Helper()
	m, err := answers(t, body).Macro(context.Background(), nil, opt)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTheMarketsRateStandsInForAMissingFixing(t *testing.T) {
	ms := func(day string) int64 { d, _ := time.Parse(time.DateOnly, day); return d.UnixMilli() }
	b := map[string]string{
		"ecb/exchange-rates": `{"data":[{"date":"2020-10-01","rate":2}]}`, // stopped years ago
		"market/fx/EUR":      fmt.Sprintf(`{"from":"EUR","to":"USD","rates":[[%d,1.2],[%d,1.25]]}`, ms("2026-10-01"), ms("2026-11-02")),
	}
	opt := MacroOptions{Home: "EUR", BaseAreas: []string{"US"}}
	m := macroOf(t, b, opt)
	if len(m.FX) != 1 || m.FX[0].Rate != 0.8 || m.FX[0].AsOf != "2026-11-02" || m.FX[0].Source != "market/fx" || !strings.Contains(strings.Join(m.DataGaps, "\n"), "the USD rate is market/fx of 2026-11-02, a market rate, not an ECB fixing (the fixings end 2020-10-01)") {
		t.Errorf("%+v %q", m.FX, m.DataGaps)
	}
	// A fresh fixing is used, and its row names no other source.
	b["ecb/exchange-rates"] = `{"data":[{"date":"2026-11-02","rate":2}]}`
	if m = macroOf(t, b, opt); len(m.FX) != 1 || m.FX[0].Rate != 0.5 || m.FX[0].Source != "" {
		t.Errorf("%+v", m.FX)
	}
	// An answer for another pair is none.
	b["ecb/exchange-rates"], b["market/fx/EUR"] = `{"data":[]}`, strings.Replace(b["market/fx/EUR"], "USD", "XTS", 1)
	if m = macroOf(t, b, opt); len(m.FX) != 0 {
		t.Errorf("%+v", m.FX)
	}
}

func TestComingMeetingsOfTheCentralBanks(t *testing.T) {
	b := map[string]string{"calendar": `[{"bank":"Bank B","meeting_date":"2026-12-17","tentative":true,"source_url":"https://example.com/b"},{"bank":"Bank A","meeting_date":"2026-11-05","effective_date":"2026-11-06"},{"bank":"Bank A","meeting_date":"2026-10-01"}]`}
	m := macroOf(t, b, MacroOptions{Home: "EUR"})
	if len(m.BankMeetings) != 2 || m.BankMeetings[0].Decision != "2026-11-05" || !m.BankMeetings[1].Tentative || !strings.Contains(strings.Join(m.DataGaps, "\n"), "central_bank_meetings is a second source") {
		t.Errorf("%+v %q", m.BankMeetings, m.DataGaps)
	}
	if m = macroOf(t, b, MacroOptions{Home: "EUR", NoMeetings: true}); len(m.BankMeetings) != 0 {
		t.Errorf("%+v", m.BankMeetings)
	}
}
