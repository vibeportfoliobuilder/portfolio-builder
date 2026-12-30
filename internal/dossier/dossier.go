// Package dossier merges one name's data from its sources, block by block: a connector's blocks
// (broker.yaml, or what a registered dossier source returns), the SEC's XBRL facts
// (edgar_facts.yaml) and Eulerpool's dossier (financial_data.yaml), in that order unless
// data/config.yaml sources: reorders a block. The first source that covers the window a rule
// needs wins; with none, the longest is used and the result says "only K years from <source>"
// (needs_look, never a pass or a fail). Two sources are never averaged: where they disagree
// beyond a tolerance both values are kept and the field is flagged sources_disagree.
package dossier

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// The sources, as data/config.yaml sources: names them.
const (
	Connector = "connector"
	SEC       = "sec"
	Vendor    = "eulerpool"
)

// DefaultOrder is the order with no sources: key: the connector, the SEC, Eulerpool.
var DefaultOrder = []string{Connector, SEC, Vendor}

// The blocks an order applies to (the keys of data/config.yaml sources:).
const (
	BlockPrices     = "price_history"
	BlockDividends  = "dividend_payments"
	BlockStatements = "statements"
)

// BlockNames are the blocks data/config.yaml sources: may reorder.
var BlockNames = []string{BlockPrices, BlockDividends, BlockStatements}

// Order is data/config.yaml sources: the source order per block; a block not named keeps
// DefaultOrder.
type Order map[string][]string

// For is the order of one block. A source the config leaves out is never used for that block.
func (o Order) For(block string) []string {
	if l, ok := o[block]; ok && len(l) > 0 {
		return l
	}
	return DefaultOrder
}

// LoadOrder reads data/config.yaml sources:; absent is the default order. An unknown block or
// source is an error, never a silent reordering.
func LoadOrder(dataDir string) (Order, error) {
	p := filepath.Join(dataDir, "config.yaml")
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Sources map[string][]string `yaml:"sources"`
	}
	if err := yaml.NewDecoder(bytes.NewReader(b)).Decode(&cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	out := Order{}
	for _, block := range slices.Sorted(maps.Keys(cfg.Sources)) {
		list := cfg.Sources[block]
		if !slices.Contains(BlockNames, block) {
			return nil, fmt.Errorf("%s: sources.%s: not a block (blocks: %s)", p, block, strings.Join(BlockNames, ", "))
		}
		var norm []string
		for _, s := range list {
			s = strings.ToLower(strings.TrimSpace(s))
			if !slices.Contains(DefaultOrder, s) {
				return nil, fmt.Errorf("%s: sources.%s: %q is not a source (sources: %s)", p, block, s, strings.Join(DefaultOrder, ", "))
			}
			if !slices.Contains(norm, s) {
				norm = append(norm, s)
			}
		}
		out[block] = norm
	}
	return out, nil
}

// Inputs are one name's sources. ConnectorFile names where the connector blocks came from
// ("broker.yaml", or the registered dossier source).
type Inputs struct {
	Connector     broker.Blocks
	ConnectorFile string
	SEC           *edgar.FactsDoc
	Vendor        *eulerpool.Dossier
	Order         Order
	AsOf          time.Time
}

// OnlyVendor reports inputs with nothing but Eulerpool's dossier: every merged figure is then
// Eulerpool's, as it always was.
func (in Inputs) OnlyVendor() bool {
	return in.Connector.Empty() && (in.SEC == nil || (len(in.SEC.Annual) == 0 && len(in.SEC.Quarterly) == 0))
}

func (in Inputs) connectorFile() string {
	if in.ConnectorFile != "" {
		return in.ConnectorFile
	}
	return broker.File
}

// Origin is where one merged field came from: derived.yaml sources: {field: origin}.
type Origin struct {
	// Source is the file and block, e.g. "broker.yaml dividend_payments".
	Source string `yaml:"source" json:"source"`
	// Kind is connector, sec or eulerpool.
	Kind string `yaml:"kind" json:"kind"`
	// By is the connector that wrote the block, Provider the vendor behind it when stated.
	By       string `yaml:"by,omitempty" json:"by,omitempty"`
	Provider string `yaml:"provider,omitempty" json:"provider,omitempty"`
	AsOf     string `yaml:"as_of,omitempty" json:"as_of,omitempty"`
	// Years is how many years the source covers (fully paid years, fiscal years, or the series).
	Years int    `yaml:"years" json:"years"`
	From  string `yaml:"from,omitempty" json:"from,omitempty"`
	To    string `yaml:"to,omitempty" json:"to,omitempty"`
	// NeedsLook says the window the rule needs is not covered: "only K years from <source>".
	NeedsLook string `yaml:"needs_look,omitempty" json:"needs_look,omitempty"`
	// SourcesDisagree are the other sources' values where they differ beyond the tolerance.
	SourcesDisagree []Disagreement `yaml:"sources_disagree,omitempty" json:"sources_disagree,omitempty"`
}

// Disagreement is another source's value for the field, kept beside the chosen one.
type Disagreement struct {
	Source string  `yaml:"source" json:"source"`
	Period string  `yaml:"period,omitempty" json:"period,omitempty"`
	Value  float64 `yaml:"value" json:"value"`
	Chosen float64 `yaml:"chosen" json:"chosen"`
}

// String is the disagreement as a data gap line's tail.
func (d Disagreement) String() string {
	p := ""
	if d.Period != "" {
		p = " for " + d.Period
	}
	return fmt.Sprintf("%s says %s%s against %s", d.Source, trim(d.Value), p, trim(d.Chosen))
}

func trim(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", v), "0"), ".")
}

// ShortNote is the needs_look of a source that covers K of the N years a rule needs.
func ShortNote(k int, source string) string { return fmt.Sprintf("only %d years from %s", k, source) }

// candidate is one source's answer for a block.
type candidate[T any] struct {
	origin Origin
	value  T
}

// pick is the first candidate, in the block's order, that covers need years; with none, the
// longest (the order breaks a tie), marked short when it covers fewer than need. ok is false
// when no source has the block at all.
func pick[T any](order []string, cs []candidate[T], need int) (candidate[T], bool) {
	byKind := map[string]candidate[T]{}
	for _, c := range cs {
		byKind[c.origin.Kind] = c
	}
	var best candidate[T]
	found := false
	for _, k := range order {
		c, ok := byKind[k]
		if !ok {
			continue
		}
		if c.origin.Years >= need {
			return c, true
		}
		if !found || c.origin.Years > best.origin.Years {
			best, found = c, true
		}
	}
	if found && need > 0 && best.origin.Years < need {
		best.origin.NeedsLook = ShortNote(best.origin.Years, best.origin.Source)
	}
	return best, found
}

// differ reports two values apart by more than rel of the larger and more than abs.
func differ(a, b, rel, abs float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	m := max(a, -a, b, -b)
	return d > abs && d > rel*m
}

func metaOrigin(kind, source string, m broker.Meta) Origin {
	return Origin{Source: source, Kind: kind, By: m.Source, Provider: m.Provider, AsOf: m.AsOf, From: m.From, To: m.To}
}
