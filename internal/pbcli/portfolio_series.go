package pbcli

// portfolio_series.go - the series pb portfolio check reads from data/ for its correlation and
// income-by-month blocks: each line's monthly closes, the benchmark's, and its dividend calendar.

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// seriesDossier is the part of a line's financial_data.yaml (stock or fund) the blocks read.
type seriesDossier struct {
	Price struct {
		MonthlyCloses map[string]float64 `yaml:"monthly_closes"`
	} `yaml:"price"`
	Dividends *struct {
		Payments []eulerpool.Payment `yaml:"payments"`
		Upcoming []eulerpool.Payment `yaml:"upcoming"`
	} `yaml:"dividend_history"`
}

// seriesBroker is the part of a line's broker.yaml (stock or fund) the blocks read.
type seriesBroker struct {
	Events           []broker.CorporateEvent  `yaml:"upcoming_events"`
	PriceHistory     *broker.PriceHistory     `yaml:"price_history"`
	DividendPayments *broker.DividendPayments `yaml:"dividend_payments"`
}

// lineFiles reads a line's financial_data.yaml and broker.yaml; a missing or unreadable file is empty.
func (e *env) lineFiles(l rules.Line) (seriesDossier, seriesBroker) {
	kind := "stocks"
	if l.IsETF() {
		kind = "etfs"
	}
	var d seriesDossier
	var b seriesBroker
	_, _ = e.readYAML(&d, kind, dirName(l.Ticker), "financial_data.yaml")
	_, _ = e.readYAML(&b, kind, dirName(l.Ticker), broker.File)
	return d, b
}

// addSeriesBlocks adds the correlation and income-by-month blocks to a check of the filled mix.
func (e *env) addSeriesBlocks(a rules.Allocation, r *rules.Report) {
	in := rules.CorrInput{}
	var cals []rules.Calendar
	for _, l := range a.Lines {
		d, b := e.lineFiles(l)
		closes, src := lineCloses(d, b)
		in.Lines = append(in.Lines, rules.CorrSeries{Ticker: l.Ticker, Source: src, Closes: closes})
		cals = append(cals, rules.LineCalendar(l.Ticker, calendarSources(d, b), e.now()))
	}
	var bm Benchmark
	if ok, _ := e.readYAML(&bm, "benchmark.yaml"); ok {
		in.Benchmark = monthCloses(bm.MonthlyCloses)
		in.BenchmarkSource = strings.TrimSpace("benchmark.yaml monthly_closes " + parenthesised(bm.Name))
	}
	r.AddCorrelation(in)
	target := rules.DefaultTargetMonthly()
	if r.Switch != nil && r.Switch.Params.TargetMonthly > 0 {
		target = r.Switch.Params.TargetMonthly
	}
	r.AddIncomeByMonth(cals, target)
}

// lineCloses is the one place a line's monthly closes are read: broker.yaml price_history first
// (the listing the investor buys, from a connector), else financial_data.yaml price.monthly_closes.
func lineCloses(d seriesDossier, b seriesBroker) ([]rules.MonthClose, string) {
	if ph := b.PriceHistory; ph != nil && len(ph.Closes) > 0 {
		last := map[string]broker.DatedClose{}
		for _, c := range ph.Closes {
			if len(c.Date) < 7 {
				continue
			}
			m := c.Date[:7]
			if prev, ok := last[m]; !ok || c.Date > prev.Date {
				last[m] = c
			}
		}
		out := make(map[string]float64, len(last))
		for m, c := range last {
			out[m] = c.Close
		}
		adj := ph.Adjusted
		if adj == "" {
			adj = broker.AdjustedUnknown
		}
		return monthCloses(out), fmt.Sprintf("broker.yaml price_history (%s, adjusted: %s)", firstNonEmpty(ph.Source, "source not stated"), adj)
	}
	if len(d.Price.MonthlyCloses) > 0 {
		return monthCloses(d.Price.MonthlyCloses), "financial_data.yaml price.monthly_closes"
	}
	return nil, ""
}

func monthCloses(m map[string]float64) []rules.MonthClose {
	out := make([]rules.MonthClose, 0, len(m))
	for k, v := range m {
		out = append(out, rules.MonthClose{Month: k, Close: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Month < out[j].Month })
	return out
}

// calendarSources are a line's dividend calendars, each named by its file and field.
func calendarSources(d seriesDossier, b seriesBroker) rules.CalendarSources {
	s := rules.CalendarSources{
		LedgerSource:    "financial_data.yaml dividend_history.payments",
		DeclaredSource:  "broker.yaml upcoming_events[].payment_date",
		ConnectorSource: "broker.yaml dividend_payments",
	}
	if d.Dividends != nil {
		for _, p := range d.Dividends.Payments {
			s.Ledger = append(s.Ledger, rules.DatedPayment{ExDate: p.ExDate, PayDate: p.PayDate, PerShare: positive(p.DPS)})
		}
		// Ex after the price's day and paid by today: LineCalendar's window keeps the rest out.
		for _, p := range d.Dividends.Upcoming {
			if p.Status != eulerpool.StatusEstimated {
				s.Ledger = append(s.Ledger, rules.DatedPayment{ExDate: p.ExDate, PayDate: p.PayDate, PerShare: positive(p.DPS)})
			}
		}
	}
	// Connectors name their event types differently: a row with a payment date is a payment.
	for _, ev := range b.Events {
		if ev.PaymentDate != "" {
			s.Declared = append(s.Declared, rules.DatedPayment{ExDate: ev.ExDate, PayDate: ev.PaymentDate, PerShare: positive(ev.Amount)})
		}
	}
	if dp := b.DividendPayments; dp != nil {
		s.ConnectorSource += " " + parenthesised(dp.Source)
		for _, p := range dp.Payments {
			s.Connector = append(s.Connector, rules.DatedPayment{ExDate: p.ExDate, PayDate: p.PayDate, PerShare: positive(p.PerShare), Estimated: p.Estimated})
		}
	}
	return s
}

func positive(v float64) *float64 {
	if v <= 0 {
		return nil
	}
	return &v
}

func parenthesised(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return "(" + s + ")"
}

const dataUnavailable = "DATA UNAVAILABLE"

func numOr(p *float64, dp int) string {
	if p == nil {
		return dataUnavailable
	}
	return fmt.Sprintf("%.*f", dp, *p)
}

// correlationMD writes the correlation section of the markdown check.
func correlationMD(b *strings.Builder, c *rules.Correlation) {
	if c == nil {
		return
	}
	b.WriteString("\n### Correlation\n\n")
	win := dataUnavailable
	if w := c.Window; w != nil {
		win = fmt.Sprintf("%s to %s, %d months", w.From, w.To, w.Months)
	}
	fmt.Fprintf(b, "Monthly returns %s: weighted avg ρ %s · down-market ρ %s (%d months the benchmark fell) · effective bets %s (equal volatility assumed) · lines with history %.1f%% of the weight\n\n",
		win, numOr(c.WeightedAvg, 2), numOr(c.DownMarketWeightedAvg, 2), c.DownMarketMonths, numOr(c.EffectiveBets, 1), c.CoveredWeightPct)
	var rows [][]string
	for _, l := range c.Lines {
		with := dataUnavailable
		if m := l.MaxCorrWith; m != nil {
			with = fmt.Sprintf("%s %.2f", m.Ticker, m.Rho)
		}
		rows = append(rows, []string{l.Ticker, fmt.Sprint(l.Months), with, cmpOr(l.Source, dataUnavailable), l.Gap})
	}
	b.WriteString(mdTable([]string{"Ticker", "Months", "Max ρ with", "Source", "Gap"}, rows))
	pairs := func(ps []rules.CorrPair) string {
		var xs []string
		for _, p := range ps {
			xs = append(xs, fmt.Sprintf("%s/%s %.2f", p.A, p.B, p.Rho))
		}
		return listOrNone(xs)
	}
	if c.MaxPairCorrelation != nil {
		fmt.Fprintf(b, "\nPairs over max_pair_correlation %g: %s\n", *c.MaxPairCorrelation, pairs(c.PairsOver))
	} else {
		fmt.Fprintf(b, "\nHighest pairs (max_pair_correlation not set, judged by nothing): %s\n", pairs(c.TopPairs))
	}
	if len(c.InsufficientHistory) > 0 {
		b.WriteString("\nInsufficient history: " + strings.Join(c.InsufficientHistory, "; ") + "\n")
	}
	for _, g := range slices.Concat(c.Gaps, c.Notes) {
		b.WriteString("- " + g + "\n")
	}
}

// incomeByMonthMD writes the income-by-month section of the markdown check.
func incomeByMonthMD(b *strings.Builder, ib *rules.IncomeByMonth) {
	if ib == nil {
		return
	}
	fmt.Fprintf(b, "\n### Income by month (%s, year 1, judged by nothing)\n\n", ib.Currency)
	ext := func(m *rules.MonthExtreme) string {
		if m == nil {
			return dataUnavailable
		}
		return fmt.Sprintf("%s %s (%.1f%%)", m.Name, numOr(m.NetIncome, 0), m.SharePct)
	}
	line := fmt.Sprintf("Lowest %s · highest %s · unplaced %s%%", ext(ib.MinMonth), ext(ib.MaxMonth), numOr(ib.UnplacedPct, 1))
	if len(ib.UnplacedLines) > 0 {
		line += " (" + strings.Join(ib.UnplacedLines, ", ") + ")"
	}
	if ib.TargetMonthly != nil {
		var below []string
		for _, m := range ib.MonthsBelowTarget {
			below = append(below, ib.Months[m-1].Name)
		}
		line += fmt.Sprintf(" · below target_monthly %g: %s", *ib.TargetMonthly, listOrNone(below))
	}
	b.WriteString(line + "\n\n")
	var rows [][]string
	for _, m := range ib.Months {
		var ls []string
		for _, l := range m.Lines {
			x := l.Ticker + " " + l.Date
			if len(l.Flags) > 0 {
				x += " [" + strings.Join(l.Flags, ", ") + "]"
			}
			ls = append(ls, x)
		}
		rows = append(rows, []string{m.Name, numOr(m.NetIncome, 0), fmt.Sprintf("%.1f", m.SharePct), strings.Join(ls, "; ")})
	}
	b.WriteString(mdTable([]string{"Month", "Net income", "Share %", "Paid by"}, rows))
	for _, g := range slices.Concat(ib.Gaps, ib.Notes) {
		b.WriteString("- " + g + "\n")
	}
}
