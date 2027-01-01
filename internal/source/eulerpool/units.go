package eulerpool

// units.go - which money a price series is in. equity/overview gives the price in the company's
// reporting currency; charting/ohlcv gives the closes in the unit the listing is quoted in (pence in
// London, euro in Paris) and names it. The two are the same money for most names, not for a London or
// Paris line of a company that reports in dollars: there the price growth is the closes' own, from
// the first close to the last, never from a close to the price.

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/core"
)

// hundredfold is how far apart two prices of one stock must be to be in two units (pence and pounds,
// or a currency worth far less), not a fall or a rise.
const hundredfold = 30

// suffixUnit is the unit each venue quotes in, by the vendor ticker's suffix: for a file stored
// without the unit of its closes. A suffix not listed is unknown.
var suffixUnit = map[string]string{
	".L": "GBX", ".JO": "ZAC", ".TA": "ILA",
	".PA": "EUR", ".AS": "EUR", ".BR": "EUR", ".LS": "EUR", ".IR": "EUR", ".DE": "EUR", ".F": "EUR", ".MI": "EUR",
	".MC": "EUR", ".VI": "EUR", ".HE": "EUR", ".AT": "EUR", ".VS": "EUR",
	".SW": "CHF", ".ST": "SEK", ".CO": "DKK", ".OL": "NOK", ".WA": "PLN", ".PR": "CZK", ".BD": "HUF",
	".TO": "CAD", ".V": "CAD", ".AX": "AUD", ".NZ": "NZD", ".T": "JPY", ".HK": "HKD", ".SI": "SGD",
}

// listingUnit is the unit a vendor ticker's venue quotes in, "" when its suffix does not say.
func listingUnit(ticker string) string {
	if i := strings.LastIndex(ticker, "."); i >= 0 {
		return suffixUnit[strings.ToUpper(strings.TrimSpace(ticker[i:]))]
	}
	return ""
}

// closesUnit is the currency of a series and the factor that puts its closes in it, as the vendor
// states it; with none stated, "" and the caller's scale.
func closesUnit(o OHLCV, scale float64) (ccy string, factor float64) {
	if c, k := core.CurrencyOf(o.Currency); c != "" {
		return c, k
	}
	return "", scale
}

// sortedMonths is a stored map of closes in month order.
func sortedMonths(m map[string]float64) []Close {
	out := make([]Close, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, Close{Month: k, Close: m[k]})
	}
	return out
}

// ClosesApart reports monthly closes in another unit or currency than the price: one cannot be read
// against the other. The unit is the one the file states, else the venue's; closes a hundredfold off
// are in another unit whatever is stated.
func (d *Dossier) ClosesApart() bool {
	p := d.Price
	if p.Current == nil || *p.Current <= 0 || len(p.MonthlyCloses) == 0 {
		return false
	}
	last := p.MonthlyCloses[slices.Max(slices.Collect(maps.Keys(p.MonthlyCloses)))]
	if last <= 0 {
		return false
	}
	r := last / *p.Current
	if r > hundredfold || r < 1.0/hundredfold {
		return true
	}
	ccy := p.ClosesCurrency
	if ccy == "" {
		if math.Abs(r-1) < 1e-4 {
			return false // the last close is the price: the vendor converted the series
		}
		ccy = listingUnit(d.Ticker)
	}
	c, _ := core.NormaliseCurrency(ccy)
	price, _ := core.NormaliseCurrency(cmp.Or(d.PriceCurrency, d.Currency))
	return c != "" && price != "" && c != price
}

// repairPriceUnits recomputes the price growth of a stored dossier whose closes are in another unit or
// currency than its price (from the closes alone), or mix pence and pounds (put on the latest unit).
func repairPriceUnits(d *Dossier) []string {
	p := &d.Price
	months := sortedMonths(p.MonthlyCloses)
	if len(months) == 0 {
		return nil
	}
	var notes []string
	if _, k := core.NormaliseCurrency(listingUnit(d.Ticker)); k != 1 {
		if n := alignUnits(months); n > 0 {
			p.MonthlyCloses = make(map[string]float64, len(months))
			for _, m := range months {
				p.MonthlyCloses[m.Month] = m.Close
			}
			notes = append(notes, fmt.Sprintf("pb repair: %d monthly closes jumped about 100x against the next month (two units mixed); they were rescaled to the latest unit", n))
		}
	}
	apart := d.ClosesApart()
	if !apart && len(notes) == 0 {
		return nil
	}
	old := [3]*float64{p.CAGR1y, p.CAGR5y, p.CAGR10y}
	last := months[len(months)-1]
	to := last.Close
	if !apart && p.Current != nil {
		to = *p.Current
	}
	p.growth(months, to)
	if apart && !(sameNum(old[0], p.CAGR1y) && sameNum(old[1], p.CAGR5y) && sameNum(old[2], p.CAGR10y)) {
		notes = append(notes, fmt.Sprintf("pb repair: the monthly closes (last %s, %s) are in another unit or currency than the price %s %s: the price growth is read from the closes alone, in the listing's currency (1y %s, was %s; 5y %s, was %s; 10y %s, was %s)",
			num(last.Close), last.Month, num(*p.Current), cmp.Or(d.PriceCurrency, d.Currency),
			pctText(p.CAGR1y), pctText(old[0]), pctText(p.CAGR5y), pctText(old[1]), pctText(p.CAGR10y), pctText(old[2])))
	}
	return notes
}

// GrowthAcrossUnits reports a stored price growth that ran from a close to a price in another unit or
// currency; pb derive corrects it in derived.yaml, never in the file.
func (d *Dossier) GrowthAcrossUnits() bool {
	c := *d
	return d.ClosesApart() && len(repairPriceUnits(&c)) > 0
}

func pctText(v *float64) string {
	if v == nil {
		return "none"
	}
	return strconv.FormatFloat(*v, 'f', -1, 64) + "%"
}
