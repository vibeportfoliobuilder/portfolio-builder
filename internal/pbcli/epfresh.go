package pbcli

// epfresh.go - refreshing only what changed: pb ep fetch --sections renews some blocks of a dossier,
// --reported picks the names that published results since their file, and --stale-days skips the
// names whose data is still young.

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// reportedSections are what a name that just reported renews: about 13 requests against 20 cold.
var reportedSections = []string{eulerpool.SectionQuarterly, eulerpool.SectionPrice, eulerpool.SectionRatios, eulerpool.SectionAnalyst, eulerpool.SectionDividends}

// The fallback rule of --reported when the broker gives no earnings dates: the newest quarter
// ended over quarterStaleDays ago and the quarterly data is over dataStaleDays old.
const (
	quarterStaleDays = 100
	dataStaleDays    = 30
)

// skipped is a name a fetch left out, and why.
type skipped struct {
	Ticker string `json:"ticker"`
	Reason string `json:"reason"`
}

// fetchPlan is what one name's fetch does: a full fetch (no sections) or a refresh of an existing file.
type fetchPlan struct {
	t        target
	old      *eulerpool.Dossier
	sections []string
}

// readDossier reads a name's financial_data.yaml; nil when there is none.
func (e *env) readDossier(t target) *eulerpool.Dossier {
	var d eulerpool.Dossier
	if ok, err := e.readYAML(&d, "stocks", t.Ticker, "financial_data.yaml"); !ok || err != nil {
		return nil
	}
	return &d
}

// sectionAsOf is the date of a section's data: its own refresh, else the last full fetch.
func sectionAsOf(d *eulerpool.Dossier, sec string) string {
	return cmp.Or(d.SectionsAsOf[sec], d.AsOf)
}

// dataAge is the age of the data a fetch would renew: the oldest of the sections, or the full fetch.
func dataAge(d *eulerpool.Dossier, sections []string) string {
	if len(sections) == 0 {
		return d.AsOf
	}
	oldest := ""
	for _, s := range sections {
		if a := sectionAsOf(d, s); oldest == "" || a < oldest {
			oldest = a
		}
	}
	return oldest
}

// planFetch decides each name's fetch from --sections, --reported and --stale-days.
func (e *env) planFetch(ts []target, sections []string, reported bool, staleDays int) ([]fetchPlan, []skipped) {
	now := e.now().UTC()
	var plans []fetchPlan
	var skips []skipped
	for _, t := range ts {
		old := e.readDossier(t)
		secs := sections
		if reported {
			if old == nil {
				skips = append(skips, skipped{t.Ticker, "no financial_data.yaml yet: fetch it in full first"})
				continue
			}
			why, ok := e.hasReported(t, old, now)
			if !ok {
				skips = append(skips, skipped{t.Ticker, why})
				continue
			}
			if len(secs) == 0 {
				secs = slices.Clone(reportedSections)
				if fiscalYearEnded(old, now) {
					secs = append(secs, eulerpool.SectionAnnual)
				}
			}
		}
		if old == nil || old.ISIN == "" {
			secs = nil // a refresh needs a file; without one the fetch is full
		}
		if staleDays > 0 && old != nil {
			if asOf, ok := parseDate(dataAge(old, secs)); ok && now.Sub(asOf) < time.Duration(staleDays)*24*time.Hour {
				skips = append(skips, skipped{t.Ticker, "data from " + dataAge(old, secs) + " is younger than --stale-days"})
				continue
			}
		}
		plans = append(plans, fetchPlan{t: t, old: old, sections: secs})
	}
	return plans, skips
}

// hasReported says whether a name published results since its quarterly data: the broker's
// EARNINGS dates when it has any, else the fallback rule. The reason says which.
func (e *env) hasReported(t target, d *eulerpool.Dossier, now time.Time) (string, bool) {
	asOf := sectionAsOf(d, eulerpool.SectionQuarterly)
	today := now.Format("2006-01-02")
	var b broker.Stock
	if ok, _ := e.readYAML(&b, "stocks", t.Ticker, broker.File); ok {
		dates := 0
		for _, ev := range b.Events {
			if !strings.EqualFold(ev.Type, "EARNINGS") || len(ev.Time) < 10 {
				continue
			}
			dates++
			if day := ev.Time[:10]; day > asOf && day <= today {
				return "", true
			}
		}
		if dates > 0 {
			return "no earnings date in broker.yaml between " + asOf + " and today", false
		}
	}
	// No broker dates: the newest quarter is old and so is the data.
	if n := len(d.Quarters); n > 0 {
		end, ok1 := parseDate(d.Quarters[n-1].PeriodEnd)
		at, ok2 := parseDate(asOf)
		if ok1 && ok2 && now.Sub(end) > quarterStaleDays*24*time.Hour && now.Sub(at) > dataStaleDays*24*time.Hour {
			return "", true
		}
	}
	return "no earnings date in broker.yaml, and the newest quarter or the data is too recent for new results", false
}

// fiscalYearEnded reports a fiscal year that ended after the newest annual row: a year past its end.
func fiscalYearEnded(d *eulerpool.Dossier, now time.Time) bool {
	if len(d.Years) == 0 {
		return false
	}
	end, ok := parseDate(d.Years[len(d.Years)-1].PeriodEnd)
	return ok && !end.AddDate(1, 0, 0).After(now)
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", s[:min(10, len(s))])
	return t, err == nil
}

// young reports a file whose as_of is less than days old, for --stale-days on any target list.
func (e *env) young(days int, parts ...string) (string, bool) {
	if days <= 0 {
		return "", false
	}
	var doc struct {
		AsOf string `yaml:"as_of"`
	}
	if ok, err := e.readYAML(&doc, parts...); !ok || err != nil {
		return "", false
	}
	at, ok := parseDate(doc.AsOf)
	return doc.AsOf, ok && e.now().UTC().Sub(at) < time.Duration(days)*24*time.Hour
}

// lastEarnings is the newest EARNINGS time in the name's broker.yaml that is not after now (zero
// when there is none): results published then make every body fetched before it out of date.
func (e *env) lastEarnings(ticker string, now time.Time) time.Time {
	var b broker.Stock
	if strings.TrimSpace(ticker) == "" {
		return time.Time{}
	}
	if ok, _ := e.readYAML(&b, "stocks", ticker, broker.File); !ok {
		return time.Time{}
	}
	var last time.Time
	for _, ev := range b.Events {
		if !strings.EqualFold(ev.Type, "EARNINGS") {
			continue
		}
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(ev.Time))
		if err != nil {
			d, ok := parseDate(strings.TrimSpace(ev.Time))
			if !ok {
				continue
			}
			at = d
		}
		if !at.After(now) && at.After(last) {
			last = at
		}
	}
	return last
}

// epNameCtx is the context one stock's Eulerpool reads run under: a cached body from before its
// last earnings date (broker.yaml) is out of date, and with refresh one from before today (UTC) is
// too, whatever its lifetime. A body from today still answers, so a step resumed on the same day
// does not pay twice.
func (e *env) epNameCtx(ctx context.Context, t target, refresh bool) context.Context {
	now := e.now().UTC()
	nb := e.lastEarnings(t.Ticker, now)
	if refresh {
		if today := now.Truncate(24 * time.Hour); today.After(nb) {
			nb = today
		}
	}
	filed, _ := e.filedDividendCurrency(t.Ticker, t.ID)
	return eulerpool.WithNotBefore(eulerpool.WithHints(ctx, eulerpool.Hints{DeclaredCurrency: filed}), nb)
}
