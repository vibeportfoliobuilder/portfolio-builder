package pbcli

// implied.go - pb implied: the growth today's price already assumes at the investor's hurdle return,
// on the dividend and on the free cash flow. Reverse arithmetic only: implied growth is what the
// price assumes, not a fair value, and no judgement lives here. No network; writes nothing.

import (
	"bytes"
	"cmp"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// impliedStepPct is the grid around the hurdle: hurdle − 2, hurdle and hurdle + 2 points.
const impliedStepPct = 2.0

// impliedYears is the first stage of the two-stage view.
const impliedYears = 10

const impliedConvention = "Implied growth is what the price assumes, not a fair value. Perpetual view: g = (r − y) / (1 + y), " +
	"r the hurdle return (strategy hurdle_return_pct, shown at −2, 0 and +2 points), y the yield (dividend yield, or FCF / EV with " +
	"EV = market cap + net debt), so price = next year's payout / (r − g). Two-stage view: the growth for years 1–10 that, with " +
	"terminal_growth_pct after year 10, discounts the FCF to the EV (solved by bisection). A negative g is an answer: the price " +
	"implies the payout shrinks."

// ImpliedAt is one point of the hurdle grid.
type ImpliedAt struct {
	HurdlePct float64  `yaml:"hurdle_pct" json:"hurdle_pct"`
	GrowthPct *float64 `yaml:"implied_growth_pct,omitempty" json:"implied_growth_pct,omitempty"`
	Gap       string   `yaml:"gap,omitempty" json:"gap,omitempty"`
}

// ImpliedRow is one view on one basis: the dividend on the gross or net yield, the FCF on the TTM
// or the three-year average (a REIT's AFFO), or the two-stage FCF view.
type ImpliedRow struct {
	View              string      `yaml:"view" json:"view"`
	Basis             string      `yaml:"basis" json:"basis"`
	YieldPct          *float64    `yaml:"yield_pct,omitempty" json:"yield_pct,omitempty"`
	TerminalGrowthPct *float64    `yaml:"terminal_growth_pct,omitempty" json:"terminal_growth_pct,omitempty"`
	Source            string      `yaml:"source" json:"source"`
	Gap               string      `yaml:"gap,omitempty" json:"gap,omitempty"`
	At                []ImpliedAt `yaml:"at,omitempty" json:"at,omitempty"`
}

// ImpliedOut is one name: its inputs with their sources, the views, and history beside them.
type ImpliedOut struct {
	Ticker   string                 `yaml:"ticker" json:"ticker"`
	Kind     string                 `yaml:"kind" json:"kind"`
	Note     string                 `yaml:"note,omitempty" json:"note,omitempty"`
	Currency string                 `yaml:"statements_currency,omitempty" json:"statements_currency,omitempty"`
	Inputs   map[string]*StartValue `yaml:"inputs,omitempty" json:"inputs,omitempty"`
	Rows     []ImpliedRow           `yaml:"rows,omitempty" json:"rows,omitempty"`
	History  map[string]*StartValue `yaml:"history,omitempty" json:"history,omitempty"`
	Gaps     []string               `yaml:"data_gaps,omitempty" json:"data_gaps,omitempty"`
}

// impliedGrowth is the perpetual growth g with price = payout × (1 + g) / (r − g): g = (r − y) / (1 + y),
// all in percent.
func impliedGrowth(rPct, yPct float64) float64 {
	r, y := rPct/100, yPct/100
	return (r - y) / (1 + y) * 100
}

// twoStageValue is the present value at r of a cash flow cf0 growing at g1 for impliedYears, then
// at gT for ever (rates as fractions; r > gT).
func twoStageValue(cf0, g1, gT, r float64) float64 {
	pv, cf := 0.0, cf0
	for t := 1; t <= impliedYears; t++ {
		cf *= 1 + g1
		pv += cf / math.Pow(1+r, float64(t))
	}
	return pv + cf*(1+gT)/(r-gT)/math.Pow(1+r, impliedYears)
}

// twoStageGrowth solves for the first-stage growth (percent) that makes the cash flow worth ev, by
// bisection over −50%..+100% a year; outside that range, or with r at or below gT, it is a gap.
func twoStageGrowth(cf0, ev, gTPct, rPct float64) (*float64, string) {
	r, gT := rPct/100, gTPct/100
	if r <= gT {
		return nil, fmt.Sprintf("hurdle %g%% is not above terminal_growth_pct %g%%", rPct, gTPct)
	}
	lo, hi := -0.5, 1.0
	f := func(g float64) float64 { return twoStageValue(cf0, g, gT, r) - ev }
	switch {
	case f(lo) > 0:
		return nil, "the EV is below the value at −50% a year for 10 years"
	case f(hi) < 0:
		return nil, "the EV is above the value at +100% a year for 10 years"
	}
	for range 200 {
		mid := (lo + hi) / 2
		if f(mid) > 0 {
			hi = mid
		} else {
			lo = mid
		}
		if hi-lo < 1e-9 {
			break
		}
	}
	return rounded((lo+hi)/2*100, 2), ""
}

// hurdles is the grid around the strategy's hurdle.
func hurdles(r float64) []float64 {
	return []float64{r - impliedStepPct, r, r + impliedStepPct}
}

// perpetualRow fills one perpetual row on the grid; a yield at or below zero is the row's gap.
func perpetualRow(row ImpliedRow, y *float64, grid []float64) ImpliedRow {
	if row.Gap != "" {
		return row
	}
	if y == nil {
		row.Gap = unavailable + ": no yield"
		return row
	}
	row.YieldPct = rounded(*y, 3)
	if *y <= 0 {
		row.Gap = fmt.Sprintf("yield %g%% is not positive: no implied growth", *row.YieldPct)
		return row
	}
	for _, r := range grid {
		row.At = append(row.At, ImpliedAt{HurdlePct: r, GrowthPct: rounded(impliedGrowth(r, *y), 2)})
	}
	return row
}

// impliedFlow is one cash-flow basis: the figure (millions, statements currency) and its source.
type impliedFlow struct {
	basis  string
	value  *float64
	source string
	gap    string
}

// impliedName builds one name's views.
func (e *env) impliedName(ticker, kind string, fx fxTable, hurdle, terminal *float64, sf *ScenarioFile, sfName string) ImpliedOut {
	t := dirName(ticker)
	out := ImpliedOut{Ticker: t, Kind: cmp.Or(kind, kindStock), Inputs: map[string]*StartValue{}, History: map[string]*StartValue{}}
	exists := func(p ...string) bool { _, err := os.Stat(e.path(p...)); return err == nil }
	if kind == "" && !exists("stocks", t) && exists("etfs", t) {
		out.Kind = kindETF
	}
	if out.Kind == kindETF {
		out.Note = "not applicable (fund): implied growth needs one company's dividend and cash flow"
		out.Inputs, out.History = nil, nil
		return out
	}
	var d eulerpool.Dossier
	okF, err := e.readYAML(&d, "stocks", t, "financial_data.yaml")
	if err != nil || !okF {
		out.Note = unavailable + ": no data/stocks/" + t + "/financial_data.yaml (run pb ep fetch)"
		out.Inputs, out.History = nil, nil
		return out
	}
	d.ToPriceDay()
	if h := d.Dividends; h != nil {
		file := h.Yield
		// A file states a yield beside a ledger in another currency only when it did not come from that
		// ledger (pb ep fetch writes none), so it stands; one struck on a wrong currency does not.
		if note := e.settleLedger(t, &d, fx); note == "" && d.Dividends.Yield == nil {
			d.Dividends.Yield = file
		}
	}
	var dv Derived
	okD, _ := e.readYAML(&dv, "stocks", t, "derived.yaml")
	if !okD {
		out.Gaps = append(out.Gaps, "no derived.yaml (run pb derive): yields from financial_data.yaml only, no net yield")
	}
	out.Currency = normCcy(d.Currency)
	var grid []float64
	if hurdle != nil {
		grid = hurdles(*hurdle)
	}

	// Dividend view, on the gross and the net yield.
	if h := d.Dividends; h != nil && h.TTMPerShare != nil {
		out.Inputs["ttm_dps"] = &StartValue{Value: *h.TTMPerShare, Currency: normCcy(h.Currency), Source: "financial_data.yaml dividend_history.ttm_per_share"}
	}
	var gross *StartValue
	switch {
	case okD && dv.YieldPct != nil:
		gross = &StartValue{Value: *dv.YieldPct, Source: "derived.yaml yield_pct"}
	case d.Dividends != nil && d.Dividends.Yield != nil:
		gross = &StartValue{Value: *d.Dividends.Yield, Source: "financial_data.yaml dividend_history.yield"}
	}
	var net *StartValue
	if okD && dv.Rules.NetYieldPct != nil {
		net = &StartValue{Value: *dv.Rules.NetYieldPct, Source: "derived.yaml rules.net_yield_pct"}
	}
	divRows := []struct {
		basis string
		v     *StartValue
		miss  string
	}{
		{"gross_yield", gross, "no gross yield (derived.yaml yield_pct, financial_data.yaml dividend_history.yield)"},
		{"net_yield", net, "no net yield (derived.yaml rules.net_yield_pct; run pb derive)"},
	}
	for _, r := range divRows {
		row := ImpliedRow{View: "dividend", Basis: r.basis}
		var y *float64
		if r.v != nil {
			out.Inputs[r.basis+"_pct"] = r.v
			row.Source, y = r.v.Source, &r.v.Value
		} else {
			row.Source, row.Gap = r.miss, unavailable+": "+r.miss
		}
		if grid != nil {
			out.Rows = append(out.Rows, perpetualRow(row, y, grid))
		}
	}

	// FCF view: EV = market cap (converted into the statements' currency) + net debt.
	fcfGap := ""
	sector, industry := d.Identity.Sector, d.Identity.Industry
	reit := rules.IsREIT(sector, industry)
	if !reit && rules.IsFinancial(sector, industry) {
		fcfGap = "bank, insurer or BDC: free cash flow is not meaningful, so no FCF view (the dividend view stands)"
	}
	var ev *float64
	if fcfGap == "" {
		ev, fcfGap = e.impliedEV(&out, d, dv, okD, t, fx)
	}
	var flows []impliedFlow
	if fcfGap == "" {
		if reit {
			flows = e.impliedAFFO(&out, t, fx)
		} else {
			flows = e.impliedFCF(&out, t)
		}
	}
	if fcfGap == "" && ev != nil {
		out.Inputs["ev"] = &StartValue{Value: *ev, Currency: out.Currency, Source: "computed: market_cap + net_debt (millions)"}
	}
	for _, fl := range flows {
		if fl.value != nil {
			out.Inputs[fl.basis] = &StartValue{Value: *fl.value, Currency: out.Currency, Source: fl.source}
		}
	}
	if grid != nil {
		if fcfGap != "" {
			out.Rows = append(out.Rows, ImpliedRow{View: "fcf", Basis: "fcf", Source: "financial_data.yaml", Gap: fcfGap})
		}
		for _, fl := range flows {
			row := ImpliedRow{View: "fcf", Basis: fl.basis, Source: fl.source + " / EV", Gap: fl.gap}
			var y *float64
			if fl.value != nil && row.Gap == "" {
				if *fl.value <= 0 {
					row.Gap = fmt.Sprintf("%s %g is not positive: no FCF view", fl.basis, *fl.value)
				} else {
					y = ptr(*fl.value / *ev * 100)
				}
			}
			out.Rows = append(out.Rows, perpetualRow(row, y, grid))
			if terminal == nil {
				continue
			}
			ts := ImpliedRow{View: "two_stage", Basis: fl.basis, TerminalGrowthPct: terminal, Source: fl.source + " discounted to the EV", Gap: row.Gap}
			if ts.Gap == "" {
				for _, r := range grid {
					g, gap := twoStageGrowth(*fl.value, *ev, *terminal, r)
					ts.At = append(ts.At, ImpliedAt{HurdlePct: r, GrowthPct: g, Gap: gap})
				}
			}
			out.Rows = append(out.Rows, ts)
		}
	}

	// History beside it.
	if h := d.Dividends; h != nil {
		if h.CAGR5y != nil {
			out.History["dividend_cagr_5y_pct"] = &StartValue{Value: *h.CAGR5y, Source: "financial_data.yaml dividend_history.cagr_5y"}
		}
		if h.CAGR10y != nil {
			out.History["dividend_cagr_10y_pct"] = &StartValue{Value: *h.CAGR10y, Source: "financial_data.yaml dividend_history.cagr_10y"}
		}
	}
	if v, gap := e.fcfCAGR(t); v != nil {
		out.History["fcf_cagr_pct"] = v
	} else if !reit {
		out.Gaps = append(out.Gaps, "FCF CAGR: "+gap)
	}
	if sf != nil {
		e.impliedScenarios(&out, sf, sfName)
	}
	if len(out.History) == 0 {
		out.History = nil
	}
	return out
}

// impliedEV is market cap, converted from the price currency into the statements' currency, plus
// the net debt of the TTM (else the latest fiscal year). A missing input or an EV at or below zero is
// the FCF view's gap.
func (e *env) impliedEV(out *ImpliedOut, d eulerpool.Dossier, dv Derived, okD bool, t string, fx fxTable) (*float64, string) {
	if d.Price.MarketCap == nil || *d.Price.MarketCap <= 0 {
		return nil, unavailable + ": no financial_data.yaml price.market_cap"
	}
	pc := cmp.Or(d.PriceCurrency, d.Currency)
	out.Inputs["market_cap"] = &StartValue{Value: *d.Price.MarketCap, Currency: normCcy(pc), Source: "financial_data.yaml price.market_cap (millions, price currency)"}
	mc, note, ok := fx.convert(*d.Price.MarketCap, pc, d.Currency)
	if !ok {
		return nil, fmt.Sprintf("%s: market cap in %s, statements in %s: %s", unavailable, normCcy(pc), out.Currency, note)
	}
	if note != "" {
		out.Inputs["market_cap_converted"] = &StartValue{Value: round2v(mc), Currency: out.Currency, Source: "market cap " + note}
	}
	var nd *float64
	src := ""
	if okD && dv.TTMUsed != nil && dv.TTMUsed.NetDebt != nil {
		nd, src = dv.TTMUsed.NetDebt, "derived.yaml ttm_used.net_debt"
	} else if d.TTM != nil && d.TTM.Statements.NetDebt != nil {
		nd, src = d.TTM.Statements.NetDebt, "financial_data.yaml ttm.statements.net_debt"
	} else if n := len(d.Years); n > 0 && d.Years[n-1].Statements.NetDebt != nil {
		nd, src = d.Years[n-1].Statements.NetDebt, fmt.Sprintf("financial_data.yaml years[fiscal_year=%d].statements.net_debt", d.Years[n-1].FiscalYear)
	}
	if nd == nil {
		return nil, unavailable + ": no net_debt (financial_data.yaml ttm.statements or years.-1.statements)"
	}
	out.Inputs["net_debt"] = &StartValue{Value: *nd, Currency: out.Currency, Source: src}
	ev := mc + *nd
	if ev <= 0 {
		return nil, fmt.Sprintf("EV %s (market cap + net debt) is not positive: no FCF view", strconv.FormatFloat(round2v(ev), 'f', -1, 64))
	}
	return &ev, ""
}

// impliedFCF is the two FCF bases: the TTM (the repaired one where derived.yaml has ttm_used) and
// the average of the last three fiscal years. Read through pb facts, so the fields match it.
func (e *env) impliedFCF(out *ImpliedOut, t string) []impliedFlow {
	fd, err := e.readUnder(filepath.Join("stocks", t, "financial_data.yaml"))
	if err != nil {
		return nil
	}
	ttm := impliedFlow{basis: "fcf_ttm", source: "financial_data.yaml ttm.statements.fcf"}
	if y := e.factsTTM(t, fd); y != nil {
		ttm.source = y.Source + ".fcf"
		ttm.value = y.FCF
	}
	if ttm.value == nil {
		ttm.gap = unavailable + ": no TTM fcf (" + ttm.source + ")"
	}
	avg := impliedFlow{basis: "fcf_avg_3y", source: "financial_data.yaml years.-3:.statements.fcf (mean)"}
	doc := e.facts(t, kindStock, 3)
	var sum float64
	n := 0
	var fys []string
	for _, y := range doc.Years {
		if y.FCF != nil {
			sum += *y.FCF
			n++
			fys = append(fys, strconv.Itoa(y.FY))
		}
	}
	switch {
	case n == 3:
		avg.value = ptr(round2v(sum / 3))
		avg.source = "financial_data.yaml years[fiscal_year=" + strings.Join(fys, ",") + "].statements.fcf (mean)"
	default:
		avg.gap = fmt.Sprintf("%s: %d of the last 3 fiscal years have fcf", unavailable, n)
	}
	return []impliedFlow{ttm, avg}
}

// impliedAFFO is a REIT's cash-flow view: edgar.yaml's AFFO (millions of USD) for the newest year and
// the mean of the three newest, converted into the statements' currency. Without AFFO it is a gap.
func (e *env) impliedAFFO(out *ImpliedOut, t string, fx fxTable) []impliedFlow {
	var ed EdgarDoc
	ok, _ := e.readYAML(&ed, "stocks", t, "edgar.yaml")
	var vals []float64
	var ends []string
	for _, f := range ed.FFO { // newest first
		if f.AFFOm != nil && len(vals) < 3 {
			vals = append(vals, *f.AFFOm)
			ends = append(ends, f.PeriodEnd)
		}
	}
	if !ok || len(vals) == 0 {
		return []impliedFlow{{basis: "affo", source: "edgar.yaml ffo[].affo_millions", gap: unavailable + ": a REIT's FCF view needs AFFO, and edgar.yaml ffo[].affo_millions has none"}}
	}
	conv := func(v float64) (*float64, string) {
		c, note, ok := fx.convert(v, "USD", out.Currency)
		if !ok {
			return nil, unavailable + ": AFFO in USD, statements in " + out.Currency + ": " + note
		}
		return ptr(round2v(c)), ""
	}
	latest := impliedFlow{basis: "affo_latest", source: "edgar.yaml ffo[period_end=" + ends[0] + "].affo_millions"}
	latest.value, latest.gap = conv(vals[0])
	avg := impliedFlow{basis: "affo_avg_3y", source: "edgar.yaml ffo[period_end=" + strings.Join(ends, ",") + "].affo_millions (mean)"}
	if len(vals) == 3 {
		avg.value, avg.gap = conv((vals[0] + vals[1] + vals[2]) / 3)
	} else {
		avg.gap = fmt.Sprintf("%s: %d of the 3 newest years have AFFO", unavailable, len(vals))
	}
	if out.Currency != "USD" {
		latest.source += " converted from USD"
		avg.source += " converted from USD"
	}
	return []impliedFlow{latest, avg}
}

// fcfCAGR is the FCF growth a year from the earliest positive FCF of the last six fiscal years to
// the latest (five years where the file has them), from pb facts' years.
func (e *env) fcfCAGR(t string) (*StartValue, string) {
	doc := e.facts(t, kindStock, 6)
	if len(doc.Years) < 2 {
		return nil, unavailable + ": fewer than two fiscal years with statements"
	}
	last := doc.Years[len(doc.Years)-1]
	if last.FCF == nil || *last.FCF <= 0 {
		return nil, fmt.Sprintf("%s: FY%d fcf is missing or not positive", unavailable, last.FY)
	}
	for _, y := range doc.Years[:len(doc.Years)-1] {
		if y.FCF == nil || *y.FCF <= 0 || y.FY >= last.FY {
			continue
		}
		n := float64(last.FY - y.FY)
		v := (math.Pow(*last.FCF / *y.FCF, 1/n) - 1) * 100
		return &StartValue{Value: *rounded(v, 2), Source: fmt.Sprintf("computed: (fcf FY%d / fcf FY%d)^(1/%d) − 1 from financial_data.yaml years[].statements.fcf", last.FY, y.FY, last.FY-y.FY)}, ""
	}
	return nil, unavailable + ": no earlier fiscal year with a positive fcf"
}

// impliedScenarios adds the scenario file's bull, base and bear div_growth for the name.
func (e *env) impliedScenarios(out *ImpliedOut, sf *ScenarioFile, file string) {
	for _, n := range sf.Names {
		if dirName(n.Ticker) != out.Ticker {
			continue
		}
		for _, k := range []string{"bull", "base", "bear"} {
			if c, ok := n.Cases[k]; ok && c.DivGrowth != nil {
				out.History["scenario_"+k+"_div_growth_pct"] = &StartValue{Value: *c.DivGrowth, Source: fmt.Sprintf("%s names[ticker=%s].cases.%s.div_growth", file, n.Ticker, k)}
			} else {
				out.Gaps = append(out.Gaps, fmt.Sprintf("%s: no %s case div_growth for %s", file, k, out.Ticker))
			}
		}
		return
	}
	out.Gaps = append(out.Gaps, fmt.Sprintf("%s: %s has no cases", file, out.Ticker))
}

func impliedCmd(e *env) *cobra.Command {
	var watch bool
	var tickers, scenarios string
	c := &cobra.Command{
		Use:   "implied <T ...> | --watchlist [--tickers T,…] [--scenarios <scenario_inputs.yaml>] [--md]",
		Short: "The growth today's price implies at your hurdle return (dividend and FCF views); implied growth is not a fair value",
		Long: `Reverse arithmetic: what growth the current price already assumes, at the total return you ask of a stock
(strategy hurdle_return_pct; shown at the hurdle −2, 0 and +2 points). Implied growth is not a fair value.
No network; writes nothing.
Inputs, each printed with its source:
  market cap   financial_data.yaml price.market_cap (price currency), converted into the statements'
               currency through data/macro.yaml's rates (the FX path pb derive uses)
  net debt     derived.yaml ttm_used.net_debt, else financial_data.yaml ttm.statements.net_debt, else
               years.-1.statements.net_debt
  FCF          the TTM (derived.yaml ttm_used, the repaired TTM, else financial_data.yaml ttm.statements)
               and the mean of years.-3: (the fields pb facts reads)
  dividend     derived.yaml yield_pct (gross) and rules.net_yield_pct (net), dividend_history.ttm_per_share
Views per stock:
  dividend     g = (r − y) / (1 + y) on the gross and on the net yield: at your hurdle the price implies
               the dividend grows g% a year for ever
  fcf          the same on y = FCF / EV, EV = market cap + net debt, on both FCF bases
  two_stage    the growth for years 1–10 that, with terminal_growth_pct after year 10, discounts the FCF
               to the EV (bisection over −50%..+100%); skipped while terminal_growth_pct is unset
History beside it: dividend_history.cagr_5y and cagr_10y, the FCF CAGR from years[] (pb facts), and with
--scenarios the bull, base and bear div_growth of that file.
Gaps, never zeros: FCF or EV at or below zero; a bank, insurer or BDC (FCF view only; the dividend view
stands); a REIT's FCF view is on edgar.yaml ffo[].affo_millions, else a gap; a fund is not applicable. A
negative g is an answer (the price implies shrinking), not a gap. With hurdle_return_pct unset there are
no implied rows and strategy_unset says so.
Examples:
  pb implied KO O --md
  pb implied --watchlist --tickers KO,MSFT --scenarios data/runs/<date>/scenario_inputs.yaml --md`,
		RunE: func(cmd *cobra.Command, args []string) error {
			type name struct{ ticker, kind string }
			var names []name
			switch {
			case watch:
				if len(args) > 0 {
					return fmt.Errorf("give tickers or --watchlist, not both (use --tickers to pick watchlist names)")
				}
				w, err := e.readWatchlist()
				if err != nil {
					return err
				}
				items, err := pickItems(w.Items, tickers)
				if err != nil {
					return err
				}
				for _, it := range items {
					names = append(names, name{it.Ticker, it.Kind})
				}
			case tickers != "":
				return fmt.Errorf("--tickers goes with --watchlist; otherwise name the tickers as arguments")
			case len(args) == 0:
				return fmt.Errorf("name one or more tickers, or pass --watchlist")
			default:
				for _, a := range args {
					names = append(names, name{a, ""})
				}
			}
			var sf *ScenarioFile
			if scenarios != "" {
				b, err := readGiven(scenarios)
				if err != nil {
					return err
				}
				sf = &ScenarioFile{}
				dec := yaml.NewDecoder(bytes.NewReader(b))
				dec.KnownFields(true)
				if err := dec.Decode(sf); err != nil {
					return fmt.Errorf("%s: %w", scenarios, err)
				}
			}
			s := pack.Active().Strategy
			var unset []string
			if s.HurdleReturnPct == nil {
				unset = append(unset, "hurdle_return_pct")
			}
			if s.TerminalGrowthPct == nil {
				unset = append(unset, "terminal_growth_pct")
			}
			fx := e.fxTable()
			var outs []ImpliedOut
			for _, n := range names {
				outs = append(outs, e.impliedName(n.ticker, n.kind, fx, s.HurdleReturnPct, s.TerminalGrowthPct, sf, filepath.Base(scenarios)))
			}
			doc := impliedDoc{Convention: impliedConvention, Hurdle: s.HurdleReturnPct, Terminal: s.TerminalGrowthPct, Unset: unset, Names: outs}
			if s.HurdleReturnPct != nil {
				doc.Grid = hurdles(*s.HurdleReturnPct)
			}
			if e.md {
				_, err := fmt.Fprint(e.out, impliedMarkdown(doc))
				return err
			}
			return e.printJSON(doc)
		},
	}
	c.Flags().BoolVar(&watch, "watchlist", false, "every name on data/watchlist.yaml")
	c.Flags().StringVar(&tickers, "tickers", "", "with --watchlist: only these names (comma-separated)")
	c.Flags().StringVar(&scenarios, "scenarios", "", "a scenario_inputs.yaml (pb scenario --file form): its bull, base and bear div_growth beside the implied rates")
	return c
}

// impliedDoc is the command's answer.
type impliedDoc struct {
	Convention string       `yaml:"convention" json:"convention"`
	Hurdle     *float64     `yaml:"hurdle_return_pct,omitempty" json:"hurdle_return_pct,omitempty"`
	Grid       []float64    `yaml:"hurdles_pct,omitempty" json:"hurdles_pct,omitempty"`
	Terminal   *float64     `yaml:"terminal_growth_pct,omitempty" json:"terminal_growth_pct,omitempty"`
	Unset      []string     `yaml:"strategy_unset,omitempty" json:"strategy_unset,omitempty"`
	Names      []ImpliedOut `yaml:"names" json:"names"`
}

// impliedMarkdown is the --md form: per name its inputs, one row per view and basis with the implied
// growth at each hurdle, the history and the gaps.
func impliedMarkdown(doc impliedDoc) string {
	var b strings.Builder
	b.WriteString("# Implied growth (what the price assumes, not a fair value)\n\n")
	for _, k := range doc.Unset {
		what := "no implied rows"
		if k == "terminal_growth_pct" {
			what = "no two-stage rows"
		}
		fmt.Fprintf(&b, "- %s: %s: %s\n", k, pack.UnsetNote, what)
	}
	if doc.Hurdle != nil {
		fmt.Fprintf(&b, "- hurdle_return_pct %g (strategy), grid %s\n", *doc.Hurdle, joinNums(doc.Grid, "%"))
	}
	if doc.Terminal != nil {
		fmt.Fprintf(&b, "- terminal_growth_pct %g (strategy)\n", *doc.Terminal)
	}
	b.WriteString("\n")
	val := func(v *StartValue) string {
		s := strconv.FormatFloat(v.Value, 'f', -1, 64)
		if v.Currency != "" {
			s += " " + v.Currency
		}
		return s + " (" + v.Source + ")"
	}
	for _, o := range doc.Names {
		if o.Note != "" {
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", o.Ticker, o.Note)
			continue
		}
		fmt.Fprintf(&b, "## %s (statements in %s, millions)\n\n", o.Ticker, cmp.Or(o.Currency, "–"))
		for _, k := range []string{"market_cap", "market_cap_converted", "net_debt", "ev", "fcf_ttm", "fcf_avg_3y", "affo_latest", "affo_avg_3y", "ttm_dps", "gross_yield_pct", "net_yield_pct"} {
			if v := o.Inputs[k]; v != nil {
				fmt.Fprintf(&b, "- %s: %s\n", k, val(v))
			}
		}
		if len(o.Rows) > 0 {
			head := []string{"View", "Basis", "Yield %"}
			for _, r := range doc.Grid {
				head = append(head, fmt.Sprintf("g at %g%%", r))
			}
			head = append(head, "Source")
			var rows [][]string
			for _, r := range o.Rows {
				basis := r.Basis
				if r.TerminalGrowthPct != nil {
					basis += fmt.Sprintf(" (then %g%%)", *r.TerminalGrowthPct)
				}
				row := []string{r.View, basis, num(r.YieldPct, 2)}
				for i := range doc.Grid {
					switch {
					case r.Gap != "" || i >= len(r.At):
						row = append(row, unavailable)
					case r.At[i].GrowthPct != nil:
						row = append(row, strconv.FormatFloat(*r.At[i].GrowthPct, 'f', 2, 64))
					default:
						row = append(row, unavailable+" ("+r.At[i].Gap+")")
					}
				}
				src := r.Source
				if r.Gap != "" {
					src = r.Gap
				}
				rows = append(rows, append(row, src))
			}
			b.WriteString("\n" + mdTable(head, rows))
		}
		if len(o.History) > 0 {
			b.WriteString("\nHistory:\n")
			for _, k := range []string{"dividend_cagr_5y_pct", "dividend_cagr_10y_pct", "fcf_cagr_pct", "scenario_bull_div_growth_pct", "scenario_base_div_growth_pct", "scenario_bear_div_growth_pct"} {
				if v := o.History[k]; v != nil {
					fmt.Fprintf(&b, "- %s: %s\n", k, val(v))
				}
			}
		}
		for _, g := range o.Gaps {
			if !strings.HasPrefix(g, unavailable) && !strings.Contains(g, unavailable) {
				g = unavailable + ": " + g
			}
			fmt.Fprintf(&b, "- %s\n", g)
		}
		b.WriteString("\n")
	}
	b.WriteString(impliedConvention + "\n")
	return b.String()
}

// joinNums prints numbers with a unit: "8%, 10%, 12%".
func joinNums(vs []float64, unit string) string {
	s := make([]string, len(vs))
	for i, v := range vs {
		s[i] = strconv.FormatFloat(v, 'f', -1, 64) + unit
	}
	return strings.Join(s, ", ")
}
