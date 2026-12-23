package pbcli

// scenario_fund.go - pb scenario for a fund (the yield path from its trailing distributions or yield),
// the fair value the two-phase path reverts to, and the home-currency view (the country pack's
// currency, today's macro.yaml rate and the broker pack's FX cost).

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// ScenarioHome is the home-currency view of a name priced in another currency: the rate held at
// today's, the broker pack's FX cost charged on the buy, on each dividend and on the sale.
type ScenarioHome struct {
	Currency     string  `yaml:"currency" json:"currency"`
	Rate         float64 `yaml:"rate" json:"rate"`
	RateSource   string  `yaml:"rate_source" json:"rate_source"`
	FXCostPct    float64 `yaml:"fx_cost_pct" json:"fx_cost_pct"`
	FXCostSource string  `yaml:"fx_cost_source" json:"fx_cost_source"`
	Note         string  `yaml:"note" json:"note"`
}

// year fills one year's home-currency columns; withNet says the net dividend columns exist.
func (h *ScenarioHome) year(y *ScenarioYear, price0, price, cum float64, withNet bool) {
	if h == nil {
		return
	}
	c := h.FXCostPct / 100
	in := price0 * h.Rate * (1 + c)
	y.PriceHome = ptr(roundN(price*h.Rate, 2))
	cumHome := cum * h.Rate * (1 - c)
	if withNet && y.NetYoCPct != nil {
		y.NetYoCHomePct = ptr(roundN(*y.NetYoCPct*(1-c)/(1+c), 2))
		y.CumNetDivHome = ptr(roundN(cumHome, 2))
	} else {
		cumHome = 0
	}
	y.TotalReturnHomePct = ptr(roundN(((price*h.Rate*(1-c)+cumHome)/in-1)*100, 1))
}

// scenarioHome is the home view for a price in ccy; nil (and no gap) when ccy is the home currency.
func (e *env) scenarioHome(ccy string) (*ScenarioHome, string) {
	home := pack.Home()
	c := normCcy(ccy)
	if c == "" || home == "" || c == home {
		return nil, ""
	}
	r, ok := e.fxTable()[c]
	if !ok || r <= 0 {
		return nil, fmt.Sprintf("no %s/%s rate in data/macro.yaml: the %s columns are DATA UNAVAILABLE (run pb ep macro)", c, home, home)
	}
	b := pack.Active().Broker
	return &ScenarioHome{Currency: home, Rate: r * minorUnit(ccy), RateSource: e.fxSource(c), FXCostPct: b.FXCostPct,
		FXCostSource: "broker pack " + b.Name + ": fx_cost_pct",
		Note:         fmt.Sprintf("in %s at today's rate (data/macro.yaml holds no FX path): the buy and every dividend are converted at the broker's fx_cost_pct, the year's value as if sold and converted back", home)}, ""
}

// scenarioFairValue is the human view's fair value in the price's currency, from derived.yaml.
func scenarioFairValue(d Derived, ccy string) *StartValue {
	hv := d.HumanView
	if hv == nil || hv.FairValue <= 0 {
		return nil
	}
	src := "derived.yaml: human_view.fair_value_in_price_currency"
	if hv.FairValueAsOf != "" {
		src += " (fair value " + gnum(hv.FairValue) + " " + hv.Currency + " as of " + hv.FairValueAsOf + ")"
	}
	if v := hv.FairValueInPriceCurrency; v != nil && *v > 0 {
		return &StartValue{Value: *v, Currency: normCcy(ccy), Source: src}
	}
	if c := normCcy(hv.Currency); c == "" || c == normCcy(ccy) {
		return &StartValue{Value: hv.FairValue * minorUnit(hv.Currency), Currency: normCcy(ccy), Source: "derived.yaml: human_view.fair_value"}
	}
	return nil
}

// scenarioIsFund reports a name whose files live under data/etfs/ only.
func (e *env) scenarioIsFund(ticker string) bool {
	for _, f := range []string{"derived.yaml", "financial_data.yaml"} {
		if _, err := os.Stat(e.path("stocks", ticker, f)); err == nil {
			return false
		}
	}
	return e.isFund(target{Ticker: ticker})
}

// scenarioFundStart reads a fund's start values: the listed line's price and currency
// (data/etfs/<T>/financial_data.yaml), the trailing distributions or the yield (broker.yaml, else
// returns.yaml), and the withholding by its domicile (the country pack's fund rates).
func (e *env) scenarioFundStart(ticker string) (ScenarioOut, error) {
	out := ScenarioOut{Ticker: ticker, Kind: kindETF}
	var f eulerpool.ETFDossier
	okF, err := e.readYAML(&f, "etfs", ticker, "financial_data.yaml")
	if err != nil {
		return out, err
	}
	var ly broker.ETF
	okB, err := e.readYAML(&ly, "etfs", ticker, broker.File)
	if err != nil {
		return out, err
	}
	var rf returns.Figures
	okR, _ := e.readYAML(&rf, "etfs", ticker, "returns.yaml")
	switch {
	case okF && f.Price.Current != nil && *f.Price.Current > 0:
		out.Price = &StartValue{Value: *f.Price.Current, Currency: normCcy(f.Currency),
			Source: "data/etfs/" + ticker + "/financial_data.yaml: price.current (price_as_of " + f.Price.AsOf + "; currency: the listed line's)"}
	case okB && ly.PriceHistory != nil && len(ly.PriceHistory.Closes) > 0:
		last := ly.PriceHistory.Closes[0]
		for _, c := range ly.PriceHistory.Closes {
			if c.Date > last.Date {
				last = c
			}
		}
		ccy := ly.Instrument.Currency
		if ly.PriceHistory.Line != nil {
			ccy = cmp.Or(ly.PriceHistory.Line.Currency, ccy)
		}
		out.Price = &StartValue{Value: last.Close, Currency: normCcy(ccy), Source: "data/etfs/" + ticker + "/broker.yaml: price_history.closes (" + last.Date + ")"}
	default:
		return out, fmt.Errorf("%s: no price in data/etfs/%s/financial_data.yaml or broker.yaml price_history: DATA UNAVAILABLE (run pb ep etf)", ticker, ticker)
	}
	ccy := out.Price.Currency
	if okB && ly.Instrument.Currency != "" && normCcy(ly.Instrument.Currency) != ccy {
		out.Gaps = append(out.Gaps, fmt.Sprintf("broker.yaml trades the %s line in %s, the price is the %s line's: another listing of the fund, so the price and the dividend may not be the line the investor buys",
			cmp.Or(ly.Instrument.Symbol, ticker), normCcy(ly.Instrument.Currency), ccy))
	}
	isin := f.ISIN
	var fund *broker.Fund
	if okB {
		fund = ly.Fund
	}
	if fund != nil {
		if fund.ISIN != "" && isin != "" && !strings.EqualFold(fund.ISIN, isin) {
			out.Gaps = append(out.Gaps, fmt.Sprintf("broker.yaml fund.isin %s is not financial_data.yaml's %s: two share classes, cite each figure with its ISIN", fund.ISIN, isin))
		}
		isin = cmp.Or(isin, fund.ISIN)
	}
	acc := fund != nil && strings.HasPrefix(strings.ToLower(fund.DistributionPolicy), "acc")
	switch ttm, n, other := trailingDistributions(ly.DividendPayments, ccy, e.now()); {
	case acc:
		out.Gaps = append(out.Gaps, "accumulating fund (broker.yaml fund.distribution_policy): it pays no distributions, so the dividend columns are DATA UNAVAILABLE and the total return is the price path")
	case ttm > 0:
		out.DPS = &StartValue{Value: roundN(ttm, 4), Currency: ccy, Source: fmt.Sprintf("broker.yaml: dividend_payments, %d paid in the last 12 months", n)}
		if other > 0 {
			out.Gaps = append(out.Gaps, fmt.Sprintf("%d distributions of the last 12 months are in another currency than the price and are left out of the start dividend", other))
		}
	case fund != nil && fund.YieldPct != nil && *fund.YieldPct > 0:
		out.DPS = &StartValue{Value: roundN(*fund.YieldPct/100*out.Price.Value, 4), Currency: ccy, Source: "broker.yaml: fund.yield_pct × price"}
	case okR && rf.YieldPct != nil && *rf.YieldPct > 0:
		out.DPS = &StartValue{Value: roundN(*rf.YieldPct/100*out.Price.Value, 4), Currency: ccy, Source: "returns.yaml: yield_pct × price"}
	default:
		out.Gaps = append(out.Gaps, "no distributions or yield (broker.yaml dividend_payments, fund.yield_pct; returns.yaml yield_pct): dividend columns DATA UNAVAILABLE")
	}
	if w := rules.FundWithholding(isin); w != nil {
		out.WithholdingPct = &StartValue{Value: w.RatePct, Source: "the country pack's fund withholding for domicile " + w.Country + " (pb packs)"}
	} else if !acc {
		out.Gaps = append(out.Gaps, "no fund withholding for the fund's domicile (an ISIN is needed; pb packs): net columns DATA UNAVAILABLE")
	}
	if g, basis := distributionGrowth(ly.DividendPayments, ccy, e.now()); g != nil {
		out.References = append(out.References, fmt.Sprintf("broker.yaml dividend_payments: distribution growth %g%% a year (%s)", *g, basis))
	}
	if okR {
		for _, k := range []string{"3y", "5y", "10y"} {
			if v := rf.DividendGrowth[k]; v != nil {
				out.References = append(out.References, fmt.Sprintf("returns.yaml dividend_growth_pct.%s %g", k, *v))
			}
		}
	}
	if fund != nil && fund.YieldPct != nil {
		out.References = append(out.References, fmt.Sprintf("broker.yaml fund.yield_pct %g", *fund.YieldPct))
	}
	return out, nil
}

// trailingDistributions sums the paid distributions in ccy with an ex-date (else pay date) in the
// twelve months to now, and counts those in another currency.
func trailingDistributions(dp *broker.DividendPayments, ccy string, now time.Time) (sum float64, n, other int) {
	if dp == nil {
		return 0, 0, 0
	}
	from, to := now.UTC().AddDate(-1, 0, 0).Format("2006-01-02"), now.UTC().Format("2006-01-02")
	for _, p := range dp.Payments {
		d := cmp.Or(p.ExDate, p.PayDate)
		if p.Estimated || p.PerShare <= 0 || d <= from || d > to {
			continue
		}
		if normCcy(p.Currency) != ccy {
			other++
			continue
		}
		sum += p.PerShare
		n++
	}
	return sum, n, other
}

// distributionGrowth is the compound growth of calendar-year distributions in ccy, from the oldest
// to the latest full calendar year before now, at most five years apart; nil with under two years.
func distributionGrowth(dp *broker.DividendPayments, ccy string, now time.Time) (*float64, string) {
	if dp == nil {
		return nil, ""
	}
	cur := now.UTC().Year()
	years, count := map[int]float64{}, map[int]int{}
	for _, p := range dp.Payments {
		d := cmp.Or(p.ExDate, p.PayDate)
		if p.Estimated || p.PerShare <= 0 || len(d) < 4 || normCcy(p.Currency) != ccy {
			continue
		}
		var y int
		if _, err := fmt.Sscanf(d[:4], "%d", &y); err != nil || y >= cur {
			continue
		}
		years[y] += p.PerShare
		count[y]++
	}
	var ys []int
	for y := range years {
		ys = append(ys, y)
	}
	sort.Ints(ys)
	// The ledger's first year is often partial: fewer payments than the year after it.
	if len(ys) > 2 && count[ys[0]] < count[ys[1]] {
		ys = ys[1:]
	}
	if len(ys) < 2 {
		return nil, ""
	}
	last := ys[len(ys)-1]
	first := ys[0]
	if last-first > 5 {
		first = last - 5
	}
	a, b := years[first], years[last]
	if a <= 0 || b <= 0 || first == last {
		return nil, ""
	}
	g := rounded((math.Pow(b/a, 1/float64(last-first))-1)*100, 2)
	return g, fmt.Sprintf("calendar %d %s to %d %s %s", first, gnum(roundN(a, 4)), last, gnum(roundN(b, 4)), ccy)
}
