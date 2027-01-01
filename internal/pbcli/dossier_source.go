package pbcli

// dossier_source.go - where a name's connector blocks come from (a registered dossier source, else
// its broker.yaml), and the merge's inputs for one name.

import (
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/dossier"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// DossierSource returns one name's dossier blocks (price_history, dividend_payments, statements,
// ratios, estimates, fund.holdings_all) from wherever the connector saved them. kind is "stock"
// or "etf", ticker the data folder's name for it. nil blocks and a nil error: the connector has
// nothing for this name, and its broker.yaml is read instead. It reads files only: nothing runs
// on the network inside pb.
type DossierSource func(dataDir, kind, ticker string) (*broker.Blocks, error)

var dossierSources = map[string]DossierSource{}

// RegisterDossierSource installs the dossier source the merge reads while the broker pack named
// key is active. With none, the blocks are the ones in the name's broker.yaml.
func RegisterDossierSource(key string, f DossierSource) {
	dossierSources[strings.ToLower(strings.TrimSpace(key))] = f
}

// connectorBlocks are one name's connector blocks, with the lines a rule cannot use as written
// (broker.Blocks.Check). A block whose figures would be wrong is dropped; an unknown adjusted
// value is read as unknown.
func (e *env) connectorBlocks(kind, ticker string) (broker.Blocks, string, []string) {
	dir := "stocks"
	if kind == kindETF {
		dir = "etfs"
	}
	file := broker.File
	var b broker.Blocks
	var notes []string
	got := false
	if f := dossierSources[strings.ToLower(pack.Active().Broker.Key)]; f != nil {
		bl, err := f(e.data, kind, ticker)
		if err != nil {
			return broker.Blocks{}, file, []string{"dossier source: " + err.Error()}
		}
		if bl != nil {
			b, got, file = *bl, true, "dossier source "+pack.Active().Broker.Key
		}
	}
	if !got {
		if kind == kindETF {
			var f broker.ETF
			ok, err := e.readYAML(&f, dir, ticker, broker.File)
			if ok {
				b = f.Blocks()
			}
			notes = append(notes, brokenNote(broker.File, err)...)
		} else {
			var s broker.Stock
			ok, err := e.readYAML(&s, dir, ticker, broker.File)
			if ok {
				b = s.Blocks()
			}
			notes = append(notes, brokenNote(broker.File, err)...)
		}
	}
	issues := b.Check()
	if b.Holdings != nil && !b.Holdings.InPercent() {
		b.Holdings = nil
	}
	if p := b.PriceHistory; p != nil && !strings.EqualFold(strings.TrimSpace(p.Interval), broker.IntervalMonth) {
		b.PriceHistory = nil
	}
	if p := b.PriceHistory; p != nil {
		if a, ok := p.Adjustment(); !ok {
			c := *p
			c.Adjusted = a
			b.PriceHistory = &c
		}
	}
	for _, s := range issues {
		notes = append(notes, file+": "+s)
	}
	return b, file, notes
}

// brokenMark is in the note of a file that is there but cannot be used.
const brokenMark = " is not used: the file is broken"

// brokenNote names a file that could not be read; a missing one gives no error and no note.
func brokenNote(file string, err error) []string {
	if err == nil {
		return nil
	}
	return []string{file + brokenMark + " (not valid YAML, or a field of the wrong kind); fetch or write it again"}
}

// brokenNotes are the notes about broken files among notes, with financial_data.yaml's first: the
// other source that then gives the figures must not look like the usual one.
func (e *env) brokenNotes(kind, ticker string, notes []string) []string {
	var out []string
	if kind != kindETF {
		var d eulerpool.Dossier
		_, err := e.readYAML(&d, "stocks", ticker, "financial_data.yaml")
		out = brokenNote("financial_data.yaml", err)
	}
	for _, n := range notes {
		if strings.Contains(n, brokenMark) {
			out = append(out, n)
		}
	}
	return out
}

// mergeInputs gathers one name's sources for the merge: its connector blocks, edgar_facts.yaml
// and the vendor dossier (nil when there is none). notes are the connector blocks' problems.
func (e *env) mergeInputs(kind, ticker string, vendor *eulerpool.Dossier) (dossier.Inputs, []string) {
	b, file, notes := e.connectorBlocks(kind, ticker)
	in := dossier.Inputs{Connector: b, ConnectorFile: file, Vendor: vendor, AsOf: e.now().UTC()}
	if kind != kindETF {
		var f edgar.FactsDoc
		ok, err := e.readYAML(&f, "stocks", ticker, edgarFactsFile)
		if ok {
			in.SEC = &f
		}
		notes = append(notes, brokenNote(edgarFactsFile, err)...)
	}
	o, err := dossier.LoadOrder(e.data)
	if err != nil {
		notes = append(notes, err.Error())
	}
	in.Order = o
	return in, notes
}

// MonthlyCloses is one name's merged monthly closes for a rule that needs years of them (for
// pb portfolio check, the screen's stage 2 and any command): the connector's price_history first,
// else Eulerpool's monthly closes, with the origin naming the source and line.
func (e *env) MonthlyCloses(kind, ticker string, years int) (dossier.Series, bool) {
	in, _ := e.mergeInputs(kind, ticker, e.vendorDossier(kind, ticker))
	return dossier.MonthlyCloses(in, years)
}

// DividendLedger is one name's merged dividend ledger for a rule that needs years fully paid
// years: the connector's payments first, then the SEC's dividends per share, then Eulerpool's.
func (e *env) DividendLedger(kind, ticker string, years int) (dossier.Ledger, bool) {
	in, _ := e.mergeInputs(kind, ticker, e.vendorDossier(kind, ticker))
	return dossier.Dividends(in, years)
}

// vendorDossier is a stock's financial_data.yaml with its dividend ledger in its own currency
// (settleLedger), nil for a fund or with no file.
func (e *env) vendorDossier(kind, ticker string) *eulerpool.Dossier {
	if kind == kindETF {
		return nil
	}
	var d eulerpool.Dossier
	if ok, err := e.readYAML(&d, "stocks", ticker, "financial_data.yaml"); !ok || err != nil {
		return nil
	}
	e.settleLedger(ticker, &d, e.fxTable())
	return &d
}
