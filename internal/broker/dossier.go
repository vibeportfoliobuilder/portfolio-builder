package broker

// dossier.go - the dossier blocks as one value (what a connector's dossier source returns and
// the merge reads), the checks a block must pass before a rule may use it, and the weight-scale
// conversion a connector applies to its fund holdings.

import (
	"fmt"
	"math"
	"strings"
)

// Blocks are the dossier blocks of one name, from wherever the connector keeps them. Every block
// is optional; a fund has no statements, ratios or estimates, a stock no holdings.
type Blocks struct {
	PriceHistory     *PriceHistory     `yaml:"price_history,omitempty" json:"price_history,omitempty"`
	DividendPayments *DividendPayments `yaml:"dividend_payments,omitempty" json:"dividend_payments,omitempty"`
	Statements       *Statements       `yaml:"statements,omitempty" json:"statements,omitempty"`
	Ratios           *Ratios           `yaml:"ratios,omitempty" json:"ratios,omitempty"`
	Estimates        *Estimates        `yaml:"estimates,omitempty" json:"estimates,omitempty"`
	Holdings         *Holdings         `yaml:"holdings_all,omitempty" json:"holdings_all,omitempty"`
	// Second is a second provider's blocks behind the same connector (a research connector beside
	// the broker), from SecondFile. The merge never chooses them over these: where both give a
	// figure and they differ, it keeps both and flags sources_disagree, never averaging.
	Second     *Blocks `yaml:"-" json:"-"`
	SecondFile string  `yaml:"-" json:"-"`
}

// Blocks are a stock file's dossier blocks.
func (s Stock) Blocks() Blocks {
	return Blocks{PriceHistory: s.PriceHistory, DividendPayments: s.DividendPayments, Statements: s.Statements, Ratios: s.Ratios, Estimates: s.Estimates}
}

// Blocks are a fund file's dossier blocks.
func (e ETF) Blocks() Blocks {
	b := Blocks{PriceHistory: e.PriceHistory, DividendPayments: e.DividendPayments}
	if e.Fund != nil {
		b.Holdings = e.Fund.HoldingsAll
	}
	return b
}

// Empty reports no block at all.
func (b Blocks) Empty() bool { return b == Blocks{} }

// IntervalMonth is the one price_history interval the merge reads.
const IntervalMonth = "month"

// Adjustment is a price history's adjusted value when it is one of the three this schema names,
// else AdjustedUnknown with ok false: a connector's own word is never read as split or total.
func (p PriceHistory) Adjustment() (string, bool) {
	switch v := strings.ToLower(strings.TrimSpace(p.Adjusted)); v {
	case AdjustedSplit, AdjustedTotal, AdjustedUnknown:
		return v, true
	}
	return AdjustedUnknown, false
}

// holdingsSumFraction is the most a fund's weights may sum to and still read as fractions of one:
// a list in percent that sums under 1.5 would hold less than 1.5% of the fund.
const holdingsSumFraction = 1.5

// Check lists what in the blocks a rule cannot use as written, one line per problem, each naming
// the block and field. The merge drops a block whose problem makes its figures wrong (weights
// not in percent, a price history whose interval is not month) and keeps the rest with the line.
func (b Blocks) Check() []string {
	var out []string
	meta := func(block string, m Meta) {
		if strings.TrimSpace(m.Source) == "" {
			out = append(out, block+": no source (the connector that wrote it)")
		}
		if strings.TrimSpace(m.AsOf) == "" {
			out = append(out, block+": no as_of")
		}
	}
	if p := b.PriceHistory; p != nil {
		meta("price_history", p.Meta)
		if _, ok := p.Adjustment(); !ok {
			out = append(out, fmt.Sprintf("price_history.adjusted: %q is not split, total or unknown: read as unknown", p.Adjusted))
		}
		if !strings.EqualFold(strings.TrimSpace(p.Interval), IntervalMonth) {
			out = append(out, fmt.Sprintf("price_history.interval: %q is not month: the series is not used", p.Interval))
		}
	}
	if d := b.DividendPayments; d != nil {
		meta("dividend_payments", d.Meta)
		for i, p := range d.Payments {
			if p.ExDate == "" && p.PayDate == "" {
				out = append(out, fmt.Sprintf("dividend_payments.payments[%d]: neither ex_date nor pay_date: the row is not used", i))
			}
		}
	}
	if s := b.Statements; s != nil {
		meta("statements", s.Meta)
	}
	if r := b.Ratios; r != nil {
		meta("ratios", r.Meta)
	}
	if e := b.Estimates; e != nil {
		meta("estimates", e.Meta)
	}
	if h := b.Holdings; h != nil {
		meta("fund.holdings_all", h.Meta)
		if !h.InPercent() {
			out = append(out, fmt.Sprintf("fund.holdings_all: the weights sum to %s: fractions of one, not percent (the connector converts with broker.WeightsToPercent): not used", trim(h.WeightSum())))
		}
	}
	return out
}

// WeightSum is the holdings' weights added up.
func (h Holdings) WeightSum() float64 {
	s := 0.0
	for _, r := range h.Rows {
		s += r.WeightPct
	}
	return s
}

// InPercent reports weights that read as percent: an empty list does, and so does any list whose
// weights sum past holdingsSumFraction, or that has a weight above 1.
func (h Holdings) InPercent() bool {
	if len(h.Rows) == 0 {
		return true
	}
	for _, r := range h.Rows {
		if r.WeightPct > 1 {
			return true
		}
	}
	return h.WeightSum() > holdingsSumFraction
}

// WeightsToPercent converts a connector's weights to percent: full is what the connector writes
// for the whole fund (1 for fractions of one, 100 for percent, 10000 for basis points).
func WeightsToPercent(rows []Holding, full float64) []Holding {
	out := make([]Holding, len(rows))
	for i, r := range rows {
		r.WeightPct = math.Round(r.WeightPct/full*100*1e6) / 1e6
		out[i] = r
	}
	return out
}

func trim(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", v), "0"), ".")
}
