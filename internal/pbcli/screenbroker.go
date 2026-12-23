package pbcli

// screenbroker.go - the broker's own fund figures on the screen's fund rows (broker_facts): yield,
// last dividend, the broker's 5-year return with its basis, the launch date and the line, from the
// fund data a connector saved. A screen enricher may fill them from its own pages; pb screen enrich
// fills any row still without them from data/etfs/<T>/broker.yaml.

import (
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
)

// BrokerFacts is one fund row's figures as the broker states them.
type BrokerFacts struct {
	YieldPct         *float64 `yaml:"yield_pct,omitempty" json:"yield_pct,omitempty"`
	Dividend         *float64 `yaml:"dividend,omitempty" json:"dividend,omitempty"`
	DividendCurrency string   `yaml:"dividend_currency,omitempty" json:"dividend_currency,omitempty"`
	// Return5YPct is the broker's 5-year return; ReturnBasis says whether it includes
	// distributions (total, price or unknown): never call it a total return unless it is total.
	Return5YPct *float64     `yaml:"return_5y_pct,omitempty" json:"return_5y_pct,omitempty"`
	ReturnBasis string       `yaml:"return_basis,omitempty" json:"return_basis,omitempty"`
	Launched    string       `yaml:"launched,omitempty" json:"launched,omitempty"`
	Line        *broker.Line `yaml:"line,omitempty" json:"line,omitempty"`
	AsOf        string       `yaml:"as_of,omitempty" json:"as_of,omitempty"`
	Source      string       `yaml:"source,omitempty" json:"source,omitempty"`
}

// FundBrokerFacts reads a fund's broker_facts from what a connector saved for it (broker.yaml's
// instrument and fund blocks); nil when the file has no fund block. A screen enricher calls it on
// the fund data it holds.
func FundBrokerFacts(etf broker.ETF) *BrokerFacts {
	f := etf.Fund
	if f == nil {
		return nil
	}
	b := &BrokerFacts{YieldPct: f.YieldPct, Dividend: f.Dividend, DividendCurrency: f.DividendCurrency,
		Launched: f.Launched, AsOf: etf.AsOf, Source: cmpOr(etf.Source, "broker.yaml") + " (fund)"}
	if f.Return5YPct != 0 {
		// broker.yaml writes an absent return as 0 (omitempty): only a non-zero one is stated.
		r := f.Return5YPct
		b.Return5YPct = &r
		b.ReturnBasis = returnBasis(f.ReturnBasis)
	}
	in := etf.Instrument
	if in.Exchange != "" || in.MIC != "" || in.Currency != "" {
		b.Line = &broker.Line{Exchange: in.Exchange, MIC: in.MIC, Currency: in.Currency}
	}
	return b
}

// returnBasis is the connector's basis, unknown when it states none or one outside the three.
func returnBasis(s string) string {
	switch b := strings.ToLower(strings.TrimSpace(s)); b {
	case broker.ReturnTotal, broker.ReturnPrice:
		return b
	}
	return broker.ReturnUnknown
}

// fillBrokerFacts gives every fund row without broker_facts those of data/etfs/<T>/broker.yaml when
// that file is the same fund (same ISIN); it returns how many rows it filled. No network.
func (e *env) fillBrokerFacts(doc *ScreenDoc) int {
	n := 0
	for i := range doc.Funds {
		c := &doc.Funds[i]
		if c.BrokerFacts != nil {
			if c.BrokerFacts.Return5YPct != nil {
				c.BrokerFacts.ReturnBasis = returnBasis(c.BrokerFacts.ReturnBasis)
			}
			continue
		}
		var etf broker.ETF
		if ok, err := e.readYAML(&etf, "etfs", dirName(c.Ticker), broker.File); !ok || err != nil {
			continue
		}
		if isin := cmpOr(etf.Instrument.ISIN, fundISIN(etf)); isin != "" && c.ISIN != "" && !strings.EqualFold(isin, c.ISIN) {
			continue
		}
		if b := FundBrokerFacts(etf); b != nil {
			b.Source = "data/etfs/" + dirName(c.Ticker) + "/broker.yaml fund"
			c.BrokerFacts = b
			n++
		}
	}
	return n
}

func fundISIN(etf broker.ETF) string {
	if etf.Fund != nil {
		return etf.Fund.ISIN
	}
	return ""
}
