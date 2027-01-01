package pbcli

// derive_ledgerccy.go - which currency financial_data.yaml's dividend ledger is in, and the ledger
// against a price in another one. pb ep fetch stores the currency the vendor states; an older file
// carries the company's reporting currency there, also where the amounts are in the listing's. A second
// source settles it: one that names a currency and states the same amounts. Nothing is written back.

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

const (
	// Two sources state one amount when their median ratio is this close to 1.
	sameAmountRel = 0.02
	// Two currencies closer than this cannot be told apart by their amounts.
	tellApartRel = 0.04
	// A payment is the same one in both sources when its ex-dates are this many days apart at most.
	sameExDays = 3
)

// ledgerCurrency is the currency the dividend ledger is in, and why, when a second source shows that
// it is not the one the file states: the connector's payments by ex-date, else the SEC's dividends per
// share by fiscal year. "" when the file's stands or nothing contradicts it.
func (e *env) ledgerCurrency(ticker string, h *eulerpool.DividendHistory, fx fxTable) (ccy, why string) {
	stated := normCcy(h.Currency)
	// amounts are a source's own figures with the ledger's, by the source's currency.
	type amounts map[string][]float64
	add := func(m amounts, c string, theirs, ours float64) {
		if k := normCcy(c); k != "" && theirs > 0 && ours > 0 {
			m[k] = append(m[k], ours/(theirs*minorUnit(c)))
		}
	}
	// settle reads one source: done when it says anything, c the currency when it is not the stated one.
	settle := func(m amounts) (c string, ratio float64, done bool) {
		same := func(c string) bool { return len(m[c]) > 0 && math.Abs(medianOf(m[c])-1) <= sameAmountRel }
		if same(stated) {
			return "", 0, true
		}
		keys := make([]string, 0, len(m))
		for c := range m {
			keys = append(keys, c)
		}
		slices.Sort(keys)
		for _, c := range keys {
			if c == stated || !same(c) {
				continue
			}
			if r, _, ok := fx.convert(1, c, stated); ok && math.Abs(r-1) < tellApartRel {
				continue
			}
			return c, medianOf(m[c]), true
		}
		return "", 0, false
	}

	if b, file, _ := e.connectorBlocks(kindStock, ticker); b.DividendPayments != nil {
		m := amounts{}
		for _, p := range b.DividendPayments.Payments {
			if p.Estimated || p.ExDate == "" {
				continue
			}
			best, off := 0.0, sameExDays+1
			for _, q := range h.Payments {
				if n := daysApart(q.ExDate, p.ExDate); n < off {
					best, off = q.DPS, n
				}
			}
			add(m, p.Currency, p.PerShare, best)
		}
		if c, r, done := settle(m); done {
			return c, fmt.Sprintf("%d of its payments match %s dividend_payments in %s (median ratio %.3f)", len(m[c]), file, c, r)
		}
	}
	var f edgar.FactsDoc
	if ok, _ := e.readYAML(&f, "stocks", ticker, edgarFactsFile); ok {
		m, years := amounts{}, map[string][]int{}
		for _, r := range f.Annual {
			i := slices.IndexFunc(h.ByFY, func(y eulerpool.FYTotal) bool { return y.FiscalYear == r.FiscalYear && y.FullyPaid })
			if r.DPS == nil || i < 0 {
				continue
			}
			c := cmp.Or(r.DPSCurrency, r.Currency)
			add(m, c, *r.DPS, h.ByFY[i].Total)
			years[normCcy(c)] = append(years[normCcy(c)], r.FiscalYear)
		}
		if c, r, done := settle(m); done {
			return c, fmt.Sprintf("its total of fiscal year %s matches %s annual dps in %s (median ratio %.3f)", joinInts(years[c]), edgarFactsFile, c, r)
		}
	}
	return "", ""
}

// settleLedger puts a stored dossier's dividend ledger in its own currency, in memory, and sets the
// yield (and PEGY) through data/macro.yaml's rate when the price is in another one: no rate, no yield.
// The note says when the file's currency was not the ledger's; "" changes nothing. Every reader of a
// stored ledger comes through here, so this is also where it ends at the price's day.
func (e *env) settleLedger(ticker string, d *eulerpool.Dossier, fx fxTable) string {
	d.ToPriceDay()
	h := d.Dividends
	if h == nil || h.Currency == "" {
		return ""
	}
	note := ""
	if c, why := e.ledgerCurrency(ticker, h, fx); c != "" {
		note = fmt.Sprintf("%sthe dividend ledger is in %s, not the %s financial_data.yaml dividend_history.currency says: %s", qualityPrefix, c, normCcy(h.Currency), why)
		d.SetLedgerCurrency(c)
	}
	price := cmp.Or(d.PriceCurrency, d.Currency)
	if k := d.Dividends.Declared; k != nil {
		if r, _, ok := fx.convert(1, k.Currency, price); ok {
			d.SetDeclaredRate(r)
		}
	}
	if from, to := normCcy(d.Dividends.Currency), normCcy(price); note == "" && (to == "" || from == to) {
		return ""
	}
	rate, _, ok := fx.convert(1, d.Dividends.Currency, price)
	if !ok {
		rate = 0
	}
	d.SetLedgerRate(rate)
	return note
}

// ledgerYield notes how derived.yaml's yield sets a dividend in one currency against a price in
// another: the rates and their dates, or why there is no yield.
func (e *env) ledgerYield(out *Derived, d eulerpool.Dossier, fx fxTable) {
	h, price := d.Dividends, cmp.Or(d.PriceCurrency, d.Currency)
	if h == nil || d.Price.Current == nil {
		return
	}
	if _, declared := d.YieldBasis(); declared {
		ttm, _, ccy, _ := d.DeclaredTTM()
		if normCcy(ccy) != normCcy(price) {
			_, note, _ := fx.convert(ttm, ccy, price)
			out.YieldFXNote, out.YieldFXSource = "trailing dividend "+note, e.fxSource(normCcy(ccy), normCcy(price))
		}
		return
	}
	if h.TTMPerShare == nil && len(h.Payments) > 0 {
		out.NA = map[string]string{"yield_pct": "financial_data.yaml dividend_history states no trailing dividend in one currency"}
		return
	}
	if h.TTMPerShare == nil || *h.TTMPerShare == 0 || normCcy(price) == "" || normCcy(h.Currency) == normCcy(price) {
		return
	}
	_, note, ok := fx.convert(*h.TTMPerShare, h.Currency, price)
	if !ok {
		out.NA = map[string]string{"yield_pct": fmt.Sprintf("the dividend is in %s, the price in %s: %s", normCcy(h.Currency), normCcy(price), note)}
		out.DataGaps = append(out.DataGaps, "pb derive: no yield: "+out.NA["yield_pct"])
		return
	}
	out.YieldFXNote = "trailing dividend " + note
	out.YieldFXSource = e.fxSource(normCcy(h.Currency), normCcy(price))
}

// ledgerCcy is the currency of a stock's stored dividend ledger as a second source settles it, for a
// reader of the file's raw fields; "" without a ledger.
func (e *env) ledgerCcy(ticker string) string {
	if d := e.vendorDossier(kindStock, ticker); d != nil && d.Dividends != nil {
		return d.Dividends.Currency
	}
	return ""
}

func medianOf(v []float64) float64 {
	s := slices.Sorted(slices.Values(v))
	n := len(s)
	if n == 0 {
		return 0
	}
	return (s[(n-1)/2] + s[n/2]) / 2
}
