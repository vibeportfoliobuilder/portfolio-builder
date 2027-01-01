package pbcli

// derive_priceday.go - what derived.yaml says about a ledger that runs past the price's day: the trailing
// dividend to that day where the stored one counts a later payment, the payments still to come with the
// status their source gives them, and the currency the company declares in beside the one it pays in.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
	"go.yaml.in/yaml/v4"
)

// TTMDividend is the trailing dividend every figure of derived.yaml uses, written when it is not the one
// financial_data.yaml dividend_history states.
type TTMDividend struct {
	PerShare *float64 `yaml:"per_share,omitempty" json:"per_share,omitempty"`
	Currency string   `yaml:"currency" json:"currency"`
	Payments int      `yaml:"payments" json:"payments"`
	LastEx   string   `yaml:"last_ex_date,omitempty" json:"last_ex_date,omitempty"`
	Note     string   `yaml:"note" json:"note"`
}

// StatusNotStated is the status of an upcoming payment whose source does not say: it is not "declared".
const StatusNotStated = "not stated"

// UpcomingDividend is a payment that goes ex after the price's day. No yield, sum, streak or growth rate
// counts it. Status is declared, estimated (only the next one is listed) or "not stated".
type UpcomingDividend struct {
	ExDate   string  `yaml:"ex_date" json:"ex_date"`
	PayDate  string  `yaml:"pay_date,omitempty" json:"pay_date,omitempty"`
	PerShare float64 `yaml:"per_share" json:"per_share"`
	Currency string  `yaml:"currency,omitempty" json:"currency,omitempty"`
	Status   string  `yaml:"status" json:"status"`
}

// ledgerInput is the ledger for the search for specials: what is paid, and what is announced, which can
// confirm a raise. An estimate confirms nothing.
func ledgerInput(h *eulerpool.DividendHistory) []returns.Payment {
	var ps []returns.Payment
	for _, p := range h.Payments {
		ps = append(ps, returns.Payment{ExDate: p.ExDate, Amount: p.DPS})
	}
	for _, p := range h.Upcoming {
		if p.Status != eulerpool.StatusEstimated {
			ps = append(ps, returns.Payment{ExDate: p.ExDate, Amount: p.DPS})
		}
	}
	return ps
}

// priceDayBlocks writes the upcoming payments and, when note says the stored sum was corrected, the
// trailing dividend used.
func priceDayBlocks(out *Derived, d eulerpool.Dossier, note string) {
	h := d.Dividends
	if h == nil {
		return
	}
	estimates := 0
	for _, p := range h.Upcoming {
		if p.Status == eulerpool.StatusEstimated {
			if estimates++; estimates > 1 {
				continue // the next one is enough; the file has the vendor's whole year of them
			}
		}
		out.UpcomingDividends = append(out.UpcomingDividends, UpcomingDividend{ExDate: p.ExDate, PayDate: p.PayDate, PerShare: p.DPS,
			Currency: normCcy(h.Currency), Status: cmp.Or(p.Status, StatusNotStated)})
	}
	if _, declared := d.YieldBasis(); declared {
		ttm, ps, ccy, _ := d.DeclaredTTM()
		out.TTMDividendUsed = &TTMDividend{PerShare: &ttm, Currency: normCcy(ccy), Payments: len(ps), LastEx: ps[len(ps)-1].ExDate,
			Note: "the yield only: " + out.YieldCurrencyNote}
	} else if note != "" {
		out.TTMDividendUsed = &TTMDividend{PerShare: h.TTMPerShare, Currency: normCcy(h.Currency), Payments: len(d.TrailingPayments()), LastEx: h.LastExDate, Note: note}
	}
}

// filedDividendCurrency is the currency the company's own filing states its dividend per share in, and
// where: the newest annual dps of edgar_facts.yaml. A depositary receipt (a US-numbered line) pays in
// dollars per receipt whatever the company declares per share, so it has none here.
func (e *env) filedDividendCurrency(ticker, isin string) (ccy, where string) {
	var f edgar.FactsDoc
	if ok, _ := e.readYAML(&f, "stocks", ticker, edgarFactsFile); !ok || strings.HasPrefix(strings.ToUpper(isin), "US") {
		return "", ""
	}
	end := ""
	for _, r := range f.Annual {
		if c := cmp.Or(r.DPSCurrency, r.Currency); r.DPS != nil && c != "" && r.PeriodEnd >= end {
			end, ccy = r.PeriodEnd, normCcy(c)
		}
	}
	if ccy == "" {
		return "", ""
	}
	return ccy, fmt.Sprintf("%s annual dps, year to %s", edgarFactsFile, end)
}

// declaredNote says what the yield rests on when the ledger may not be in the currency the company
// declares in: "" when a filing states the ledger's own, or nothing suggests another.
func (e *env) declaredNote(ticker string, d eulerpool.Dossier) string {
	h := d.Dividends
	if h == nil || h.TTMPerShare == nil || *h.TTMPerShare == 0 || strings.HasPrefix(strings.ToUpper(d.ISIN), "US") {
		return ""
	}
	paid, reports := normCcy(h.Currency), normCcy(d.Currency)
	const basis = "the yield uses the amounts as paid, each converted at its own date's rate if it was declared in another currency"
	filed, where := e.filedDividendCurrency(ticker, d.ISIN)
	if _, declared := d.YieldBasis(); declared {
		k := h.Declared
		note := fmt.Sprintf("the yield is struck on the payments in %s, the currency the company declares in (%s): financial_data.yaml dividend_history.declared, from Eulerpool %s", normCcy(k.Currency), cmp.Or(where, "stated by a filing when it was fetched"), k.Source)
		if k.Converted > 0 {
			note += fmt.Sprintf("; the vendor restated %d of them at the rates of their own dates, so they are near the declared amounts, not equal", k.Converted)
		}
		return note + "; the years, streaks and growth stay on the " + paid + " ledger, where a currency move can look like a rise or a cut"
	}
	switch {
	case filed != "" && filed != paid:
		return fmt.Sprintf("the company declares in %s (%s); no source here states its payments of the trailing year in %s, only in %s: %s", filed, where, filed, paid, basis)
	case filed == "" && paid != "" && reports != "" && paid != reports:
		return fmt.Sprintf("the ledger is in %s and the company reports in %s; no source here states the currency it declares its dividend in: %s", paid, reports, basis)
	}
	return ""
}

const specialsDisagree = "the sources disagree on which payments are specials"

// specialMarks compares the vendor's mark on a payment with the connector's (frequency: SPECIAL) for the
// same ex-date: a disagreement is for the reader to settle, and neither mark changes a figure.
func specialMarks(h *eulerpool.DividendHistory, dp *broker.DividendPayments) string {
	if h == nil || dp == nil || h.Source != eulerpool.SourceDesk {
		return ""
	}
	var rows []string
	for _, p := range h.Payments {
		same := func(q broker.DividendPayment) bool {
			return !q.Estimated && daysApart(q.ExDate, p.ExDate) <= sameExDays
		}
		i := slices.IndexFunc(dp.Payments, same)
		if i < 0 {
			continue
		}
		theirs := slices.ContainsFunc(dp.Payments, func(q broker.DividendPayment) bool { return same(q) && strings.EqualFold(q.Frequency, "SPECIAL") })
		ours := slices.ContainsFunc(h.Payments, func(q eulerpool.Payment) bool {
			return q.VendorType != "" && daysApart(q.ExDate, p.ExDate) <= sameExDays
		})
		if theirs == ours {
			continue
		}
		who := "the broker's ledger marks it special, Eulerpool regular"
		if ours {
			who = "Eulerpool marks it special, the broker's ledger " + strings.ToLower(cmp.Or(dp.Payments[i].Frequency, "regular"))
		}
		rows = append(rows, fmt.Sprintf("ex %s (%g: %s)", p.ExDate, p.DPS, who))
	}
	if len(rows) == 0 {
		return ""
	}
	return qualityPrefix + specialsDisagree + ": " + strings.Join(rows, "; ") + "; the company's announcement settles it, and no figure uses either mark"
}

// dividendsByPriceDay is a stored financial_data.yaml as read, with its dividend_history as it stands at
// the price's day where an older file counts a later payment; for a reader of the file's raw fields.
func (e *env) dividendsByPriceDay(ticker string, fd any) any {
	m, ok := fd.(map[string]any)
	if !ok || m["dividend_history"] == nil {
		return fd
	}
	var d eulerpool.Dossier
	if ok, err := e.readYAML(&d, "stocks", ticker, "financial_data.yaml"); !ok || err != nil || d.ToPriceDay() == "" {
		return fd
	}
	b, err := docfmt.MarshalYAML(d.Dividends)
	var h map[string]any
	if err != nil || yaml.Unmarshal(b, &h) != nil {
		return fd
	}
	m["dividend_history"] = h
	return m
}

// financialByPriceDay is a name's financial_data.yaml for the report page (a fund's has no ledger).
func (e *env) financialByPriceDay(dir, t string) any {
	v := e.readAny(dir, t, "financial_data.yaml")
	if dir != "stocks" {
		return v
	}
	return e.dividendsByPriceDay(t, v)
}

// upcomingCut is a payment still to come that is lower than the one a year before it. A declared one is a
// cut already; an estimate is none; one whose source states no status is said to be that.
func upcomingCut(h *eulerpool.DividendHistory, src string) []VetoHit {
	var out []VetoHit
	for _, p := range h.Upcoming {
		t, ok := parseDay(p.ExDate)
		if !ok || p.Status == eulerpool.StatusEstimated || p.DPS <= 0 {
			continue
		}
		target, best := t.AddDate(-1, 0, 0), -1
		for j, q := range h.Payments {
			u, ok := parseDay(q.ExDate)
			if !ok || absDays(u, target) > 45 {
				continue
			}
			if b, _ := parseDay(h.Payments[max(best, 0)].ExDate); best < 0 || absDays(u, target) < absDays(b, target) {
				best = j
			}
		}
		if best < 0 || p.DPS >= h.Payments[best].DPS*0.99 {
			continue
		}
		q := h.Payments[best]
		hit := VetoHit{Detail: fmt.Sprintf("%s: ex %s %g, not paid yet (%s), against %g a year earlier (ex %s), %+.1f%%", src, p.ExDate, p.DPS,
			cmp.Or(p.Status, "status "+StatusNotStated), q.DPS, q.ExDate, (p.DPS/q.DPS-1)*100)}
		if p.Status == "" {
			hit.PossibleArtifact = "the vendor does not say whether the payment is declared or estimated"
		}
		out = append(out, hit)
	}
	return out
}
