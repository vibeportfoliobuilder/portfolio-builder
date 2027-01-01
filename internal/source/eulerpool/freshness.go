package eulerpool

// freshness.go - what a cached body may answer for one call, and how old the answer was: a refresh
// asks again whatever the body's age, an earnings date expires the bodies fetched before it, and a
// fetch log keeps the oldest fetchedAt of the bodies a document was built from.

import (
	"context"
	"strings"
	"sync"
	"time"
)

type ctxKey int

const (
	refreshKey ctxKey = iota
	notBeforeKey
	fetchLogKey
	hintsKey
)

// Hints are what the other sources in data/ say about a name, which this vendor is not asked for.
type Hints struct {
	// DeclaredCurrency is the currency the company declares its dividend in, as its filing states it.
	DeclaredCurrency string
}

// WithHints gives the fetch under ctx what other sources say about the name.
func WithHints(ctx context.Context, h Hints) context.Context {
	return context.WithValue(ctx, hintsKey, h)
}

func hintsOf(ctx context.Context) Hints {
	h, _ := ctx.Value(hintsKey).(Hints)
	return h
}

// WithRefresh makes every route asked under ctx skip the cache (the answer is still stored).
func WithRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, refreshKey, true)
}

func refreshing(ctx context.Context) bool {
	v, _ := ctx.Value(refreshKey).(bool)
	return v
}

// WithNotBefore treats a cached body fetched before t as expired under ctx: a name that reported
// results at t is asked again for what it had before. A zero t changes nothing.
func WithNotBefore(ctx context.Context, t time.Time) context.Context {
	if t.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, notBeforeKey, t)
}

func expiredBy(ctx context.Context, at time.Time) bool {
	t, ok := ctx.Value(notBeforeKey).(time.Time)
	return ok && at.Before(t)
}

// FetchLog records, per route key, when the body a call used was fetched: a cached body's
// fetchedAt, or now for one just asked. Logs nest: a route noted under an inner log is noted in
// every outer one.
type FetchLog struct {
	mu sync.Mutex
	at map[string]time.Time
}

// WithFetchLog starts a log under ctx.
func WithFetchLog(ctx context.Context) (context.Context, *FetchLog) {
	l := &FetchLog{at: map[string]time.Time{}}
	outer, _ := ctx.Value(fetchLogKey).([]*FetchLog)
	logs := append(append([]*FetchLog(nil), outer...), l)
	return context.WithValue(ctx, fetchLogKey, logs), l
}

func noteFetched(ctx context.Context, key string, at time.Time) {
	logs, _ := ctx.Value(fetchLogKey).([]*FetchLog)
	for _, l := range logs {
		l.mu.Lock()
		if old, ok := l.at[key]; !ok || at.Before(old) {
			l.at[key] = at
		}
		l.mu.Unlock()
	}
}

// Oldest is the oldest fetchedAt of the routes whose key starts with one of the prefixes (all
// routes when none is given); ok is false when no such body was used.
func (l *FetchLog) Oldest(prefixes ...string) (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var oldest time.Time
	for k, at := range l.at {
		match := len(prefixes) == 0
		for _, p := range prefixes {
			if strings.HasPrefix(k, p) {
				match = true
				break
			}
		}
		if match && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
	}
	return oldest, !oldest.IsZero()
}

// OldestDay is Oldest as a UTC date, "" when no body was used.
func (l *FetchLog) OldestDay(prefixes ...string) string {
	if t, ok := l.Oldest(prefixes...); ok {
		return day(t.UTC())
	}
	return ""
}
