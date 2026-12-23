package pbcli

// derive_fresh.go - one currency for the price and the fair value, and how fresh each is: the
// human view's fair value in the price's currency (with the FX source), its age, a newer fair value
// from a dated analyst note (the older one kept as history), and a price older than the broker's file.

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

const (
	// stalePriceDays is how far the broker's file may run ahead of the price before it is flagged.
	stalePriceDays = 7
	// oldFairValueDays is the age past which the fair value's date is named in data_gaps.
	oldFairValueDays = 365
)

// FairValuePoint is one dated fair value the human view stated, newest first in a history.
type FairValuePoint struct {
	FairValue float64 `yaml:"fair_value" json:"fair_value"`
	Currency  string  `yaml:"currency,omitempty" json:"currency,omitempty"`
	AsOf      string  `yaml:"as_of,omitempty" json:"as_of,omitempty"`
	Source    string  `yaml:"source" json:"source"`
}

// StalePrice is a price older than the broker's file by more than stalePriceDays: both dates, and the
// broker's price when its file states or implies one.
type StalePrice struct {
	PriceAsOf      string   `yaml:"price_as_of" json:"price_as_of"`
	Price          *float64 `yaml:"price,omitempty" json:"price,omitempty"`
	PriceSource    string   `yaml:"price_source" json:"price_source"`
	BrokerAsOf     string   `yaml:"broker_as_of" json:"broker_as_of"`
	BrokerPrice    *float64 `yaml:"broker_price,omitempty" json:"broker_price,omitempty"`
	BrokerCurrency string   `yaml:"broker_currency,omitempty" json:"broker_currency,omitempty"`
	BrokerSource   string   `yaml:"broker_source" json:"broker_source"`
	DaysBehind     int      `yaml:"days_behind" json:"days_behind"`
	// ChangePct is the broker's price against the stored one, when both are in one currency.
	ChangePct *float64 `yaml:"change_pct,omitempty" json:"change_pct,omitempty"`
}

// humanViewSummary is the human view's headline for derived.yaml: the newest dated fair value, its
// age, and the price against it in the price's currency.
func (e *env) humanViewSummary(out *Derived, d eulerpool.Dossier, hv HumanView, fx fxTable) *HumanViewSummary {
	m := &HumanViewSummary{Moat: hv.Moat, MoatTrend: hv.MoatTrend, FairValue: hv.FairValue, Currency: hv.FairValueCurrency, Uncertainty: hv.Uncertainty}
	if hv.FairValue <= 0 {
		return m
	}
	base := FairValuePoint{FairValue: hv.FairValue, Currency: hv.FairValueCurrency, AsOf: hv.FairValueAsOf, Source: "human_view.yaml: fair_value"}
	if base.AsOf == "" && hv.ReportDate != "" {
		base.AsOf, base.Source = hv.ReportDate, "human_view.yaml: fair_value (dated by report_date)"
	}
	cur := base
	if n, gap := newestNoteFairValue(hv, base); n != nil {
		cur = *n
		m.FairValueHistory = []FairValuePoint{base}
		out.DataGaps = append(out.DataGaps, fmt.Sprintf("pb derive: the fair value is %s %s from %s, newer than human_view.yaml fair_value %s %s (%s), kept under fair_value_history",
			gnum(cur.FairValue), cur.Currency, cur.Source, gnum(base.FairValue), base.Currency, cmp.Or(base.AsOf, "undated")))
	} else if gap != "" {
		out.DataGaps = append(out.DataGaps, gap)
	}
	m.FairValue, m.Currency, m.FairValueCurrency, m.FairValueAsOf, m.FairValueSource = cur.FairValue, cur.Currency, normCcy(cur.Currency), cur.AsOf, cur.Source
	if m.FairValueCurrency == "" && d.PriceCurrency != "" {
		m.FairValueCurrency = normCcy(d.PriceCurrency)
		out.DataGaps = append(out.DataGaps, "pb derive: human_view.yaml states no fair_value_currency: read as the price's "+m.FairValueCurrency+" (financial_data.yaml price_currency)")
	}
	if cur.AsOf == "" {
		out.DataGaps = append(out.DataGaps, "pb derive: human_view.yaml states no fair_value_as_of or report_date: the fair value's age is DATA UNAVAILABLE")
	} else if age, ok := daysSince(cur.AsOf, e.now()); ok {
		m.FairValueAgeDays = &age
		if age > oldFairValueDays {
			out.DataGaps = append(out.DataGaps, fmt.Sprintf("pb derive: the fair value dates from %s, %d days ago: an old anchor, look for a newer note before citing it", cur.AsOf, age))
		}
	}
	if d.Price.Current == nil {
		return m
	}
	p, note, ok := fx.priceToFairValue(*d.Price.Current, d.PriceCurrency, cur.FairValue, cur.Currency)
	if !ok {
		out.DataGaps = append(out.DataGaps, note)
		return m
	}
	m.PriceToFairValue, m.FXNote = p, note
	if v, _, ok := fx.convert(cur.FairValue, cur.Currency, d.PriceCurrency); ok {
		m.FairValueInPriceCurrency = rounded(v, 2)
	}
	if note != "" {
		m.FXSource = e.fxSource(normCcy(cur.Currency), normCcy(d.PriceCurrency))
	}
	return m
}

// fxSource names the macro.yaml rates a conversion used, with their dates.
func (e *env) fxSource(ccys ...string) string {
	var m eulerpool.Macro
	_, _ = e.readYAML(&m, "macro.yaml")
	home := pack.Home()
	var parts []string
	for _, c := range ccys {
		if c == "" || c == home {
			continue
		}
		for _, r := range m.FX {
			if base, quote, ok := strings.Cut(r.Pair, "/"); ok && strings.EqualFold(base, c) && strings.EqualFold(quote, home) {
				parts = append(parts, fmt.Sprintf("%s %s as of %s", r.Pair, gnum(r.Rate), cmp.Or(r.AsOf, m.AsOf)))
			}
		}
	}
	return "data/macro.yaml fx: " + strings.Join(parts, ", ")
}

// fvMention finds a fair value in an analyst note's text: "fair value estimate to $90", "fair value of
// USD 90", "$90 fair value". amountRe reads every amount of the sentence.
var (
	fvMention = regexp.MustCompile(`(?i)fair[- ]value`)
	amountRe  = regexp.MustCompile(`(?:^|[^A-Za-z])(to\s+)?([$€£]|\b(?:USD|EUR|GBP|GBX|GBp|CAD|CHF|AUD|NZD|JPY|SEK|NOK|DKK|HKD|SGD|XTS)\b)\s?(\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:\.\d+)?)`)
	sentence  = regexp.MustCompile(`[.!?;](\s+|$)|\n`)
)

// newestNoteFairValue is the newest analyst note (commentary with a date after the base fair value's)
// that states a fair value: its fair_value field, else one figure read from its text. A note that
// names a fair value pb cannot read as one figure is a gap line, never a silent skip.
func newestNoteFairValue(hv HumanView, base FairValuePoint) (*FairValuePoint, string) {
	notes := slices.Clone(hv.Commentary)
	slices.SortStableFunc(notes, func(a, b Comment) int { return strings.Compare(b.Date, a.Date) })
	for _, c := range notes {
		if c.Date == "" || (base.AsOf != "" && c.Date <= base.AsOf) {
			continue
		}
		src := fmt.Sprintf("human_view.yaml: commentary[title=%s] (%s)", c.Title, c.Date)
		if c.FairValue > 0 {
			return &FairValuePoint{FairValue: c.FairValue, Currency: cmp.Or(c.FairValueCurrency, base.Currency), AsOf: c.Date, Source: src}, ""
		}
		v, ccy, found, ok := fairValueInText(c.Text, base.Currency)
		switch {
		case ok:
			return &FairValuePoint{FairValue: v, Currency: ccy, AsOf: c.Date, Source: src + ", read from its text"}, ""
		case found:
			return nil, fmt.Sprintf("pb derive: %s, newer than the fair value, names a fair value pb cannot read as one figure: read the note before citing human_view.yaml fair_value", src)
		}
	}
	return nil, ""
}

// fairValueInText reads one fair value from a note: the sentence naming it, its "to <amount>" figure
// when it states a change, else its only amount. found says a sentence named a fair value at all.
func fairValueInText(text, baseCcy string) (v float64, ccy string, found, ok bool) {
	for _, s := range sentence.Split(text, -1) {
		if !fvMention.MatchString(s) {
			continue
		}
		ms := amountRe.FindAllStringSubmatch(s, -1)
		if len(ms) == 0 {
			continue
		}
		found = true
		pick := -1
		for i, m := range ms {
			if strings.TrimSpace(m[1]) != "" {
				pick = i // the last "to <amount>"
			}
		}
		if pick < 0 {
			for i := range ms {
				if ms[i][3] != ms[0][3] || ms[i][2] != ms[0][2] {
					return 0, "", true, false
				}
			}
			pick = 0
		}
		f, err := strconv.ParseFloat(strings.ReplaceAll(ms[pick][3], ",", ""), 64)
		if err != nil || f <= 0 {
			return 0, "", true, false
		}
		return f, symbolCurrency(ms[pick][2], baseCcy), true, true
	}
	return 0, "", found, false
}

// symbolCurrency is a currency sign's code: "$" is the base currency when that is a dollar, else USD.
func symbolCurrency(sym, base string) string {
	switch sym {
	case "$":
		if b := normCcy(base); strings.HasSuffix(b, "D") && b != "" {
			return b
		}
		return "USD"
	case "€":
		return "EUR"
	case "£":
		return "GBP"
	}
	return sym
}

// deriveFreshness states the price's date and flags it when broker.yaml is newer by more than
// stalePriceDays, with the broker's own price (its price_history's last close, else its trailing
// dividend over its yield).
func deriveFreshness(out *Derived, d eulerpool.Dossier, ly broker.Stock, lyOK bool) {
	out.PriceAsOf = d.Price.AsOf
	if !lyOK || out.Price == nil {
		return
	}
	if d.Price.AsOf == "" {
		out.DataGaps = append(out.DataGaps, "pb derive: financial_data.yaml states no price_as_of: the price's age against broker.yaml is DATA UNAVAILABLE")
		return
	}
	s := &StalePrice{PriceAsOf: d.Price.AsOf, Price: out.Price, PriceSource: "financial_data.yaml: price.current", BrokerAsOf: day10s(ly.AsOf), BrokerSource: "broker.yaml: as_of"}
	if ph := ly.PriceHistory; ph != nil && len(ph.Closes) > 0 {
		last := ph.Closes[0]
		for _, c := range ph.Closes {
			if c.Date > last.Date {
				last = c
			}
		}
		if last.Date > s.BrokerAsOf || last.Date > d.Price.AsOf {
			s.BrokerAsOf = day10s(last.Date)
		}
		if last.Date > d.Price.AsOf {
			s.BrokerPrice, s.BrokerSource = &last.Close, "broker.yaml: price_history.closes ("+last.Date+")"
			if ph.Line != nil {
				s.BrokerCurrency = normCcy(ph.Line.Currency)
			}
		}
	}
	if s.BrokerPrice == nil {
		// Only when the dividend is declared in the line's currency, or the ratio mixes two currencies.
		decl, _ := brokerDeclaredCurrency(ly)
		if co := ly.Company; co != nil && co.TTMDividend != nil && co.DividendYieldPct != nil && *co.DividendYieldPct > 0 && *co.TTMDividend > 0 &&
			(decl == "" || decl == normCcy(ly.Instrument.Currency)) {
			s.BrokerPrice = rounded(*co.TTMDividend / *co.DividendYieldPct * 100, 2)
			s.BrokerSource = "broker.yaml: company.ttm_dividend / dividend_yield_pct (as_of " + day10s(ly.AsOf) + ")"
		}
	}
	if s.BrokerCurrency == "" {
		s.BrokerCurrency = normCcy(ly.Instrument.Currency)
	}
	days, ok := daysBetweenDays(d.Price.AsOf, s.BrokerAsOf)
	if !ok || days <= stalePriceDays {
		return
	}
	s.DaysBehind = days
	if s.BrokerPrice != nil && *out.Price > 0 && (s.BrokerCurrency == "" || s.BrokerCurrency == normCcy(out.PriceCurrency)) {
		s.ChangePct = rounded((*s.BrokerPrice / *out.Price - 1)*100, 1)
	}
	out.StalePrice = s
	line := fmt.Sprintf("pb derive: stale price: financial_data.yaml price %s %s is from %s, %d days before broker.yaml (%s)",
		gnum(*out.Price), out.PriceCurrency, d.Price.AsOf, days, s.BrokerAsOf)
	if s.BrokerPrice != nil {
		line += fmt.Sprintf(", whose price is %s %s (%s)", gnum(*s.BrokerPrice), s.BrokerCurrency, s.BrokerSource)
	}
	out.DataGaps = append(out.DataGaps, line+": the yield, P/E and P/FV use the older price; refresh with pb ep fetch --sections price")
}

// daysSince is the whole days from a YYYY-MM-DD date to now.
func daysSince(date string, now time.Time) (int, bool) {
	return daysBetweenDays(date, now.UTC().Format("2006-01-02"))
}

// daysBetweenDays is b − a in days for two YYYY-MM-DD dates.
func daysBetweenDays(a, b string) (int, bool) {
	ta, e1 := time.Parse("2006-01-02", day10s(a))
	tb, e2 := time.Parse("2006-01-02", day10s(b))
	if e1 != nil || e2 != nil {
		return 0, false
	}
	return int(tb.Sub(ta).Hours() / 24), true
}

// gnum prints a figure without trailing zeros.
func gnum(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
