package pbcli

// get_merged.go - pb get <T> --merged: one name's merged view (the dividend history, the monthly
// closes, the statements and the trailing ratios, each from the first source in the merge order,
// plus the connector-only ratios, estimates and fund holdings), and --source: which file each
// field came from.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/dossier"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

// mergedView is pb get --merged's document. Every block carries its origin.
type mergedView struct {
	Ticker         string                    `yaml:"ticker"`
	Notes          []string                  `yaml:"notes,omitempty"`
	Dividends      *mergedDividends          `yaml:"dividend_history,omitempty"`
	Prices         *mergedPrices             `yaml:"price_history,omitempty"`
	Statements     *mergedStatements         `yaml:"statements,omitempty"`
	TrailingRatios map[string]mergedRatio    `yaml:"trailing_ratios,omitempty"`
	Connector      map[string]any            `yaml:"connector,omitempty"`
	Sources        map[string]dossier.Origin `yaml:"sources"`
}

type mergedDividends struct {
	Currency string              `yaml:"currency,omitempty"`
	Streaks  map[string]int      `yaml:"streak_years"`
	AtLeast  map[string]string   `yaml:"streak_at_least,omitempty"`
	CAGR     map[string]*float64 `yaml:"cagr_pct"`
	ByYear   []map[string]any    `yaml:"by_year"`
	Payments []dossier.Payment   `yaml:"payments,omitempty"`
}

type mergedPrices struct {
	Adjusted string           `yaml:"adjusted"`
	Line     any              `yaml:"line,omitempty"`
	Closes   []map[string]any `yaml:"closes"`
}

type mergedStatements struct {
	Units   string           `yaml:"units,omitempty"`
	Annual  []map[string]any `yaml:"annual,omitempty"`
	Interim []map[string]any `yaml:"interim,omitempty"`
}

type mergedRatio struct {
	Value  *float64 `yaml:"value"`
	Source string   `yaml:"source"`
}

// mergedDoc builds one stock's or fund's merged view, as generic YAML for pb get's paths.
func (e *env) mergedDoc(ticker string) (any, error) {
	t := dirName(ticker)
	kind := kindStock
	if _, err := e.readUnder(filepath.Join("etfs", t, "broker.yaml")); err == nil {
		kind = kindETF
	}
	mi, notes := e.mergeInputs(kind, t, e.vendorDossier(kind, t))
	broken := e.brokenNotes(kind, t, notes)
	notes = append(broken, slices.DeleteFunc(notes, func(s string) bool { return slices.Contains(broken, s) })...)
	v := mergedView{Ticker: t, Notes: notes, Sources: map[string]dossier.Origin{}}
	if l, ok := dossier.Dividends(mi, dividendYearsNeeded(pack.Active().Strategy)); ok {
		h := l.History
		md := &mergedDividends{Currency: l.Currency, Streaks: map[string]int{"payment": h.PaymentYears, "no_cut": h.NoCutYears, "increase": h.IncreaseStreakYears},
			AtLeast: l.Floors, CAGR: map[string]*float64{"1y": h.CAGR1y, "3y": h.CAGR3y, "5y": h.CAGR5y, "10y": h.CAGR10y}, Payments: l.Payments}
		for _, y := range h.ByFY {
			md.ByYear = append(md.ByYear, map[string]any{"year": y.FiscalYear, "total": y.Total, "count": y.Count, "fully_paid": y.FullyPaid})
		}
		v.Dividends, v.Sources["dividend_history"] = md, l.Origin
	}
	if s, ok := dossier.MonthlyCloses(mi, 0); ok {
		mp := &mergedPrices{Adjusted: s.Adjusted}
		if s.Line != nil {
			mp.Line = s.Line
		}
		for _, c := range s.Closes {
			mp.Closes = append(mp.Closes, map[string]any{"month": c.Month, "close": c.Close})
		}
		v.Prices, v.Sources["price_history"] = mp, s.Origin
	}
	if s, ok := dossier.AnnualStatements(mi, factsGateYears); ok {
		ms := &mergedStatements{Units: s.Units}
		row := func(r dossier.Row) map[string]any {
			m := map[string]any{"period_end": r.PeriodEnd, "fiscal_year": r.FiscalYear, "currency": r.Currency, "path": r.Path}
			if r.FiscalQuarter > 0 {
				m["fiscal_quarter"] = r.FiscalQuarter
			}
			for k, x := range r.Fields {
				if x != nil {
					m[k] = *x
				}
			}
			return m
		}
		for _, x := range s.Ignored {
			v.Notes = append(v.Notes, "ignored: "+x)
		}
		for _, r := range s.Annual {
			ms.Annual = append(ms.Annual, row(r))
		}
		for _, r := range s.Interim {
			ms.Interim = append(ms.Interim, row(r))
		}
		v.Statements, v.Sources["statements"] = ms, s.Origin
	}
	for f, r := range dossier.TrailingRatios(mi) {
		if v.TrailingRatios == nil {
			v.TrailingRatios = map[string]mergedRatio{}
		}
		v.TrailingRatios[f] = mergedRatio{Value: r.Value, Source: r.Origin.Source}
		v.Sources["trailing_ratios."+f] = r.Origin
	}
	// The blocks only a connector has, as it wrote them.
	c := map[string]any{}
	if b := mi.Connector.Ratios; b != nil {
		c["ratios"] = b
	}
	if b := mi.Connector.Estimates; b != nil {
		c["estimates"] = b
	}
	if b := mi.Connector.Holdings; b != nil {
		c["holdings_all"] = b
	}
	if len(c) > 0 {
		v.Connector = c
		v.Sources["connector"] = dossier.Origin{Source: mi.ConnectorFile, Kind: dossier.Connector}
	}
	if len(v.Sources) == 0 {
		if len(broken) > 0 {
			return nil, fmt.Errorf("%s: no source has a dossier block; %s", t, strings.Join(broken, "; "))
		}
		return nil, fmt.Errorf("%s: no source has a dossier block (financial_data.yaml, edgar_facts.yaml or a connector's)", t)
	}
	b, err := docfmt.MarshalYAML(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := yaml.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return dropNaN(out), nil
}

// derivedSourceKey maps derived.yaml's dividend fields to their sources: entry.
var derivedSourceKey = map[string]string{"streak_years": srcDividendHistory, "streak_at_least": srcDividendHistory, "dividend_growth_pct": srcDividendHistory}

// fieldSource is the --source column of one field: the merged block's origin, derived.yaml's
// sources: entry for a merged field, else the file itself.
func fieldSource(doc any, file, field string) string {
	top := strings.SplitN(field, ".", 2)[0]
	top, _, _ = strings.Cut(top, "[")
	if src, ok := dig(doc, "sources").(map[string]any); ok {
		for _, k := range []string{field, top, derivedSourceKey[top], "trailing_ratios." + strings.TrimPrefix(field, "trailing_ratios.")} {
			if o, ok := src[k].(map[string]any); ok {
				s, _ := o["source"].(string)
				if look, _ := o["needs_look"].(string); look != "" {
					s += " (needs_look: " + look + ")"
				}
				if _, dis := o["sources_disagree"]; dis {
					s += " (sources_disagree)"
				}
				return s
			}
		}
		if top == "connector" {
			if o, ok := src["connector"].(map[string]any); ok {
				s, _ := o["source"].(string)
				return s
			}
		}
	}
	return file
}
