package eulerpool

// macrocalendar_test.go - a macro calendar whose data stops before today is a named data gap, not an
// empty month. Made-up events in the vendor's shape (Unix-millisecond timestamps, numbers or strings).

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// calNow is the fake clock: 2026-11-03 12:00 UTC.
var calNow = time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)

func ms(y int, m time.Month, d int) int64 {
	return time.Date(y, m, d, 12, 0, 0, 0, time.UTC).UnixMilli()
}

// fakeCalendar serves body on macro/calendar and records the countries asked; every other route is a 404.
func fakeCalendar(t *testing.T, body string, asked *string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimPrefix(r.URL.Path, "/api/1/") == "macro/calendar" {
			*asked = r.URL.Query().Get("countries")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not here"}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClientWithKey(fakeKey)
	c.Base = srv.URL + "/api/1/"
	c.Now = func() time.Time { return calNow }
	c.Backoff = []time.Duration{}
	c.Pacer = nil
	return c
}

func calendarGapsOf(m *Macro) []string {
	var out []string
	for _, g := range m.DataGaps {
		if strings.Contains(g, "macro calendar has no event after") || strings.Contains(g, "actuals stop") || strings.Contains(g, "no actual value") {
			out = append(out, g)
		}
	}
	return out
}

func TestAStaleCalendarIsADataGap(t *testing.T) {
	body := fmt.Sprintf(`[
{"timestamp":%d,"country_code":"us","name":"Inflation Rate YoY","reference_date":"8","actual_value":2.9,"previous_value":3.0},
{"timestamp":%d,"country_code":"tw","name":"Interest Rate Decision","actual_value":2.0},
{"timestamp":%d,"country_code":"tw","name":"Unemployment Rate"}]`, ms(2026, 9, 10), ms(2026, 9, 20), ms(2026, 10, 1))
	var asked string
	m, err := fakeCalendar(t, body, &asked).Macro(context.Background(), []string{"TW", "us", "TW"}, MacroOptions{BaseAreas: []string{"US"}})
	if err != nil {
		t.Fatal(err)
	}
	if asked != "us,tw" {
		t.Errorf("countries asked %q, want us,tw (each once)", asked)
	}
	if len(m.Calendar) != 0 {
		t.Errorf("calendar %+v, want empty", m.Calendar)
	}
	gaps := calendarGapsOf(m)
	want := "eulerpool: the macro calendar has no event after 2026-10-01 (newest actual 2026-09-20) for a window to 2026-12-01; the upcoming calendar is empty because the vendor's data stops there, not because nothing is scheduled"
	if len(gaps) != 1 || gaps[0] != want {
		t.Errorf("gaps %q\nwant %q", gaps, want)
	}
	// The existing gaps stay: TW has a decision but no inflation print.
	if !strings.Contains(strings.Join(m.DataGaps, "\n"), "no inflation print for TW") {
		t.Errorf("the inflation gap went missing: %q", m.DataGaps)
	}
}

func TestANormalCalendarHasNoNewGap(t *testing.T) {
	body := fmt.Sprintf(`[
{"timestamp":%d,"country_code":"us","name":"Inflation Rate YoY","reference_date":"9","actual_value":2.8},
{"timestamp":%d,"country_code":"us","name":"Interest Rate Decision","actual_value":4.0},
{"timestamp":%d,"country_code":"us","name":"Inflation Rate YoY","previous_value":2.8,"consensus_value":2.7},
{"timestamp":%d,"country_code":"us","name":"Inflation Rate YoY","previous_value":2.8}]`, ms(2026, 10, 15), ms(2026, 10, 29), ms(2026, 11, 13), ms(2026, 11, 13))
	var asked string
	m, err := fakeCalendar(t, body, &asked).Macro(context.Background(), nil, MacroOptions{BaseAreas: []string{"US"}})
	if err != nil {
		t.Fatal(err)
	}
	if g := calendarGapsOf(m); len(g) != 0 {
		t.Errorf("unexpected calendar gaps %q", g)
	}
	if len(m.Calendar) != 1 || m.Calendar[0].Date != "2026-11-13" || m.Calendar[0].Consensus == nil {
		t.Errorf("calendar %+v, want the one upcoming CPI with its consensus", m.Calendar)
	}
}

func TestLaggingActualsAreADataGap(t *testing.T) {
	body := fmt.Sprintf(`[
{"timestamp":%d,"country_code":"us","name":"Inflation Rate YoY","reference_date":"8","actual_value":2.9},
{"timestamp":%d,"country_code":"us","name":"Unemployment Rate"},
{"timestamp":%d,"country_code":"us","name":"Inflation Rate YoY","previous_value":2.9}]`, ms(2026, 9, 10), ms(2026, 10, 30), ms(2026, 11, 13))
	var asked string
	m, err := fakeCalendar(t, body, &asked).Macro(context.Background(), nil, MacroOptions{BaseAreas: []string{"US"}})
	if err != nil {
		t.Fatal(err)
	}
	g := calendarGapsOf(m)
	if len(g) != 1 || !strings.Contains(g[0], "actuals stop at 2026-09-10") || len(m.Calendar) != 1 {
		t.Errorf("gaps %q calendar %+v", g, m.Calendar)
	}
}

func TestCalendarReadsStringTimestamps(t *testing.T) {
	body := fmt.Sprintf(`[
{"timestamp":"%d","country_code":"us","name":"Inflation Rate YoY","reference_date":"9","actual_value":"2.8"},
{"timestamp":"%d","country_code":"us","name":"Interest Rate Decision","previous_value":"4.0"}]`, ms(2026, 10, 15), ms(2026, 11, 20))
	var asked string
	m, err := fakeCalendar(t, body, &asked).Macro(context.Background(), nil, MacroOptions{BaseAreas: []string{"US"}})
	if err != nil {
		t.Fatal(err)
	}
	if g := calendarGapsOf(m); len(g) != 0 {
		t.Errorf("unexpected calendar gaps %q", g)
	}
	if len(m.Calendar) != 1 || m.Calendar[0].Date != "2026-11-20" || len(m.CPI) != 1 || m.CPI[0].Released != "2026-10-15" || m.CPI[0].Value != 2.8 {
		t.Errorf("calendar %+v cpi %+v", m.Calendar, m.CPI)
	}
}
