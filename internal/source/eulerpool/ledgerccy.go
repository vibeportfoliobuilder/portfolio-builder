package eulerpool

// ledgerccy.go - which money the dividend ledger is in. equity/dividends names the currency of each
// payment; equity/overview gives the price in the company's reporting currency. A European line of a
// dollar reporter pays in euro: its dividend is never divided by that price, nor set against its
// statements, without a rate. This package has no rates: pb derive sets one (SetLedgerRate).

import (
	"cmp"
	"fmt"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/core"
)

// sameMoney reports two currency codes of one currency (pence and pounds included); an empty one
// states nothing, so nothing is held against it.
func sameMoney(a, b string) bool {
	x, _ := core.NormaliseCurrency(a)
	y, _ := core.NormaliseCurrency(b)
	return x == "" || y == "" || x == y
}

// oneCurrency is the ledger (oldest first) in the currency the vendor states for its newest payment,
// reporting where it states none, and the payments it leaves out because they are in another one: two
// currencies are never added. A left-out payment within a week of a kept one is the same dividend
// stated twice, and is not returned. Amounts in a minor unit are put in the currency, unless pounds says the
// caller does that from the price; folded are their ex-dates.
func oneCurrency(ledger []Dividend, reporting string, pounds bool) (kept, other []Dividend, ccy string, folded []string) {
	for _, p := range ledger {
		if c, _ := core.CurrencyOf(p.Currency); c != "" {
			ccy = c
		}
	}
	if ccy == "" {
		return ledger, nil, reporting, nil
	}
	var apart []Dividend
	for _, p := range ledger {
		c, k := core.CurrencyOf(p.Currency)
		if c != "" && c != ccy {
			apart = append(apart, p)
			continue
		}
		if k != 1 && !(pounds && ccy == "GBP") {
			p.Amount.V *= k
			folded = append(folded, p.ExDate)
		}
		kept = append(kept, p)
	}
	for _, p := range apart {
		twice := false
		for _, q := range kept {
			twice = twice || daysBetween(p.ExDate, q.ExDate) <= 7
		}
		if !twice {
			other = append(other, p)
		}
	}
	return kept, other, ccy, folded
}

// TTMPerShareIn is the trailing dividend per share in ccy: the ledger's own figure when it is in that
// currency, else converted at the rate SetLedgerRate was given for the price's; nil when neither.
func (d *Dossier) TTMPerShareIn(ccy string) *float64 {
	h := d.Dividends
	switch {
	case h == nil || h.TTMPerShare == nil:
		return nil
	case *h.TTMPerShare == 0 || sameMoney(h.Currency, ccy):
		return h.TTMPerShare
	case h.priceRate > 0 && sameMoney(ccy, d.priceMoney()):
		return f(*h.TTMPerShare * h.priceRate)
	}
	return nil
}

func (d *Dossier) priceMoney() string { return cmp.Or(d.PriceCurrency, d.Currency) }

// DeclaredTTM is the trailing dividend in the currency the company declares in, its payments and that
// currency, where the ledger is in another one; ok false otherwise.
func (d *Dossier) DeclaredTTM() (ttm float64, ps []Payment, ccy string, ok bool) {
	if d.Dividends == nil || d.Dividends.Declared == nil || d.Dividends.TTMPerShare != nil && *d.Dividends.TTMPerShare == 0 {
		return 0, nil, "", false
	}
	k := d.Dividends.Declared
	from, to, ok := d.trailingWindow(k.Payments)
	if !ok {
		return 0, nil, "", false
	}
	for _, p := range k.Payments {
		if p.ExDate > from && p.ExDate <= to {
			ps = append(ps, p)
		}
	}
	// Another number of payments than the ledger's year: a row is missing or in another currency.
	return *round(f(sumDPS(ps)), 6), ps, k.Currency, len(ps) > 0 && len(ps) == len(d.TrailingPayments())
}

// SetDeclaredRate gives the units of the price's currency one unit of the declared currency is worth.
func (d *Dossier) SetDeclaredRate(rate float64) {
	if d.Dividends != nil {
		h := *d.Dividends
		h.declaredRate = rate
		d.Dividends = &h
	}
}

// YieldBasis is the trailing dividend the yield rests on, in the price's currency: the payments in the
// currency the company declares in where the file has them and the rate is known, else the ledger's.
// declared says which.
func (d *Dossier) YieldBasis() (ttm *float64, declared bool) {
	if v, _, ccy, ok := d.DeclaredTTM(); ok {
		switch {
		case sameMoney(ccy, d.priceMoney()):
			return &v, true
		case d.Dividends.declaredRate > 0:
			return f(v * d.Dividends.declaredRate), true
		}
	}
	return d.TTMPerShareIn(d.priceMoney()), false
}

// trailingYield is the trailing dividend over the price, both in the price's currency; nil without a
// price, a dividend or the rate between them.
func (d *Dossier) trailingYield() *float64 {
	ttm, _ := d.YieldBasis()
	p := d.Price.Current
	if ttm == nil || p == nil || *p <= 0 {
		return nil
	}
	return round(f(*ttm / *p * 100), 2)
}

// perShareText is the trailing dividend as a note quotes it, with the ledger's own figure beside a
// converted one.
func (d *Dossier) perShareText(v float64) string {
	h := d.Dividends
	if sameMoney(h.Currency, d.priceMoney()) {
		return fmt.Sprintf("%g", v)
	}
	return fmt.Sprintf("%.4g %s (%g %s at %.4f)", v, d.priceMoney(), *h.TTMPerShare, h.Currency, h.priceRate)
}

// SetLedgerCurrency corrects, in memory, the currency an older file states for its ledger.
func (d *Dossier) SetLedgerCurrency(ccy string) {
	if d.Dividends != nil {
		h := *d.Dividends
		h.Currency = ccy
		d.Dividends = &h
	}
}

// SetLedgerRate gives the units of the price's currency one unit of the ledger's is worth (0: no rate
// known), and recomputes the two ratios that set the dividend against the price: the yield and PEGY.
func (d *Dossier) SetLedgerRate(rate float64) {
	if d.Dividends == nil {
		return
	}
	h := *d.Dividends
	h.priceRate = rate
	d.Dividends = &h
	h.Yield = d.trailingYield()
	d.Ratios.DividendYield, d.Ratios.PEGY, d.Ratios.PEGYBasis = h.Yield, nil, ""
	finishPEGY(d)
}
