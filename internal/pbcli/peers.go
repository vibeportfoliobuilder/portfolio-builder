package pbcli

// peers.go - pb peers: a name and its cited peers side by side, at no request. A peer is read only
// from what the run already holds: a watchlist name's dossier (data/stocks/<T>/), else a stage-2
// screen row (the broker screener's figures and the row's Eulerpool returns). A cited competitor
// outside both is "not in stage 2: DATA UNAVAILABLE", never fetched. The table tests a human view
// of the moat; it never sets a rating.

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
)

// MaxPeers is the most peers one name may list in peer_inputs.yaml.
const MaxPeers = 4

// PeerInputs is data/runs/<date>/peer_inputs.yaml: each name's peers, each with where it is named.
type PeerInputs struct {
	Names []PeerName `yaml:"names" json:"names"`
}

// PeerName is one name and its peers (at most MaxPeers).
type PeerName struct {
	Ticker string    `yaml:"ticker" json:"ticker"`
	Peers  []PeerRef `yaml:"peers" json:"peers"`
}

// PeerRef is one peer. Source is where it is named as a competitor: the 10-K's competition section
// (pb edgar <T> --md, Item 1), the human view's commentary, a cited pb search, or the investor.
type PeerRef struct {
	Ticker string `yaml:"ticker" json:"ticker"`
	ISIN   string `yaml:"isin,omitempty" json:"isin,omitempty"`
	Source string `yaml:"source" json:"source"`
}

// Validate refuses a name with more than MaxPeers peers, and a peer without a ticker or a source.
func (p PeerInputs) Validate() error {
	var bad []string
	for _, n := range p.Names {
		t := strings.ToUpper(strings.TrimSpace(n.Ticker))
		if t == "" {
			bad = append(bad, "a name without a ticker")
			continue
		}
		if len(n.Peers) > MaxPeers {
			bad = append(bad, fmt.Sprintf("%s: %d peers, at most %d", t, len(n.Peers), MaxPeers))
		}
		for i, r := range n.Peers {
			switch {
			case strings.TrimSpace(r.Ticker) == "":
				bad = append(bad, fmt.Sprintf("%s: peer %d has no ticker", t, i+1))
			case strings.TrimSpace(r.Source) == "":
				bad = append(bad, fmt.Sprintf("%s: peer %s has no source (where it is named as a competitor)", t, strings.ToUpper(r.Ticker)))
			}
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("peer_inputs.yaml: %s", strings.Join(bad, "; "))
	}
	return nil
}

// The bases a peer column is read on.
const (
	PeerWatchlist = "watchlist"
	PeerStage2    = "stage-2 row"
	PeerOutside   = "not in stage 2"
)

// The gap lines of the table.
const (
	PeerNotInStage2 = "not in stage 2: " + unavailable
	PeerNoStatement = unavailable + " (stage-2 row: no statements)"
)

// PeerCell is one figure and the file and field it came from, or the gap.
type PeerCell struct {
	Value  *float64 `yaml:"value,omitempty" json:"value,omitempty"`
	Source string   `yaml:"source,omitempty" json:"source,omitempty"`
	Gap    string   `yaml:"gap,omitempty" json:"gap,omitempty"`
}

// PeerColumn is one name of the table.
type PeerColumn struct {
	Ticker string `yaml:"ticker" json:"ticker"`
	Basis  string `yaml:"basis" json:"basis"`
	// Cited is where peer_inputs.yaml says the peer is named; empty for the name itself.
	Cited string              `yaml:"cited,omitempty" json:"cited,omitempty"`
	Cells map[string]PeerCell `yaml:"cells" json:"cells"`
}

// PeerTable is pb peers' answer.
type PeerTable struct {
	Ticker  string       `yaml:"ticker" json:"ticker"`
	Run     string       `yaml:"run" json:"run"`
	File    string       `yaml:"file" json:"file"`
	Columns []PeerColumn `yaml:"columns" json:"columns"`
	Notes   []string     `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// peerMetric is one row of the table: how a watchlist dossier and a stage-2 screen row give it.
type peerMetric struct {
	key, label string
	// dossier reads the figure from a watchlist name's files; nil: none.
	dossier func(d *peerDossier) PeerCell
	// row is the field of the screen row ("" when a row has none) and its gap otherwise.
	row, rowGap string
}

// peerDossier is what a watchlist stock's files hold.
type peerDossier struct {
	facts    factsDoc
	derived  any
	financed any
}

func fileCell(v any, file, path string) PeerCell {
	src := file + " " + path
	if v == nil {
		return PeerCell{Gap: unavailable + " (no " + file + ")"}
	}
	if x := numAt(v, path); x != nil {
		return PeerCell{Value: x, Source: src}
	}
	return PeerCell{Gap: unavailable + " (" + src + " is empty)"}
}

func derivedCell(path string) func(d *peerDossier) PeerCell {
	return func(d *peerDossier) PeerCell { return fileCell(d.derived, "derived.yaml", path) }
}

func financialCell(path string) func(d *peerDossier) PeerCell {
	return func(d *peerDossier) PeerCell { return fileCell(d.financed, "financial_data.yaml", path) }
}

// latestYear is the newest fiscal year of pb facts, nil when there is none.
func (d *peerDossier) latestYear() *factYear {
	if len(d.facts.Years) == 0 {
		return nil
	}
	return &d.facts.Years[len(d.facts.Years)-1]
}

func factsGap(d *peerDossier) PeerCell {
	return PeerCell{Gap: cmpOr(d.facts.Note, unavailable+" (no fiscal years in financial_data.yaml)")}
}

// ttmRatio is a / b from financial_data.yaml (TTM statements), with its source; b must be positive.
func ttmRatio(d *peerDossier, label string, num func() *float64, numSrc string) PeerCell {
	fcf := numAt(d.financed, "ttm.statements.fcf")
	n := num()
	if d.financed == nil {
		return PeerCell{Gap: unavailable + " (no financial_data.yaml)"}
	}
	if n == nil || fcf == nil || *fcf <= 0 {
		return PeerCell{Gap: unavailable + " (" + label + " needs " + numSrc + " and a positive ttm.statements.fcf)"}
	}
	return PeerCell{Value: round2(*n / *fcf), Source: "computed: " + numSrc + " / financial_data.yaml ttm.statements.fcf"}
}

var peerMetrics = []peerMetric{
	{key: "revenue_cagr_3y_pct", label: "Revenue CAGR 3y %", rowGap: PeerNoStatement, dossier: func(d *peerDossier) PeerCell {
		g, ok := d.facts.Gates["gate1_revenue_cagr_3y"]
		if !ok || g.Value == nil {
			return PeerCell{Gap: cmpOr(g.Note, unavailable+" (pb facts gate1_revenue_cagr_3y)")}
		}
		return PeerCell{Value: g.Value, Source: "pb facts gate1_revenue_cagr_3y (" + g.Source + ")"}
	}},
	{key: "op_margin_pct", label: "Operating margin %", rowGap: PeerNoStatement, dossier: func(d *peerDossier) PeerCell {
		y := d.latestYear()
		if y == nil {
			return factsGap(d)
		}
		if y.OpMarginPct == nil {
			return PeerCell{Gap: fmt.Sprintf("%s (%s: no op_income or revenue)", unavailable, y.Source)}
		}
		return PeerCell{Value: y.OpMarginPct, Source: "computed: " + y.Source + " op_income / revenue"}
	}},
	{key: "op_margin_avg_5y_pct", label: "Operating margin, 5y average %", rowGap: PeerNoStatement, dossier: func(d *peerDossier) PeerCell {
		if len(d.facts.Years) < 5 {
			return PeerCell{Gap: fmt.Sprintf("%s (%d fiscal years in financial_data.yaml, 5 needed)", unavailable, len(d.facts.Years))}
		}
		sum := 0.0
		for _, y := range d.facts.Years[len(d.facts.Years)-5:] {
			if y.OpMarginPct == nil {
				return PeerCell{Gap: fmt.Sprintf("%s (%s: no operating margin)", unavailable, y.Source)}
			}
			sum += *y.OpMarginPct
		}
		return PeerCell{Value: round2(sum / 5), Source: "computed: mean of the last 5 financial_data.yaml years[].statements op_income / revenue"}
	}},
	{key: "fcf_margin_pct", label: "FCF margin %", rowGap: PeerNoStatement, dossier: func(d *peerDossier) PeerCell {
		y := d.latestYear()
		if y == nil {
			return factsGap(d)
		}
		if y.FCFMarginPc == nil {
			return PeerCell{Gap: fmt.Sprintf("%s (%s: no fcf or revenue)", unavailable, y.Source)}
		}
		return PeerCell{Value: y.FCFMarginPc, Source: "computed: " + y.Source + " fcf / revenue"}
	}},
	{key: "roic_pct", label: "ROIC %", rowGap: PeerNoStatement, dossier: financialCell("ratios.roic")},
	{key: "net_debt_to_fcf", label: "Net debt / FCF", rowGap: PeerNoStatement, dossier: func(d *peerDossier) PeerCell {
		return ttmRatio(d, "net debt / FCF", func() *float64 { return numAt(d.financed, "ttm.statements.net_debt") }, "financial_data.yaml ttm.statements.net_debt")
	}},
	{key: "pe", label: "P/E", row: "pe", dossier: derivedCell("pe")},
	{key: "ev_to_fcf", label: "EV / FCF", rowGap: PeerNoStatement, dossier: func(d *peerDossier) PeerCell {
		return ttmRatio(d, "EV / FCF", func() *float64 {
			mc, nd := numAt(d.financed, "price.market_cap"), numAt(d.financed, "ttm.statements.net_debt")
			if mc == nil || nd == nil {
				return nil
			}
			ev := *mc + *nd
			return &ev
		}, "(financial_data.yaml price.market_cap + ttm.statements.net_debt)")
	}},
	{key: "yield_pct", label: "Dividend yield %", row: "yield_pct", dossier: derivedCell("yield_pct")},
	{key: "payout_pct", label: "Payout %", row: "payout_pct", dossier: derivedCell("payout_pct")},
	{key: "dividend_cagr_3y_pct", label: "Dividend CAGR 3y %", row: "growth_3y_pct", dossier: derivedCell("dividend_growth_pct.3y")},
	{key: "dividend_cagr_5y_pct", label: "Dividend CAGR 5y %", row: "returns.dividend_growth_pct.5y", dossier: derivedCell("dividend_growth_pct.5y")},
	{key: "dividend_cagr_10y_pct", label: "Dividend CAGR 10y %", row: "growth_10y_pct", dossier: derivedCell("dividend_growth_pct.10y")},
	{key: "eps_growth_3y_pct", label: "EPS growth 3y %", row: "eps_growth_3y_pct"},
	{key: "market_cap_usd_m", label: "Market cap USD m", row: "market_cap_usd_m", dossier: derivedCell("market_cap_usd_m")},
	{key: "price_cagr_5y_pct", label: "Price CAGR 5y %", row: "returns.price_cagr_pct.5y", dossier: derivedCell("price_cagr_pct.5y")},
	{key: "total_return_5y_pct", label: "Total return 5y %", row: "returns.total_return_pct.5y", dossier: derivedCell("total_return_pct.5y")},
}

func peersCmd(e *env) *cobra.Command {
	var run, file string
	c := &cobra.Command{
		Use:   "peers <TICKER> [--run D] [--file peer_inputs.yaml] [--md]",
		Short: "A name and its cited peers side by side, from the watchlist dossiers and the stage-2 screen rows (no network)",
		Long: `Reads the name's peers from data/runs/<run>/peer_inputs.yaml:
  names:
  - ticker: AAA
    peers:                      # at most 4
    - {ticker: BBB, isin: XX0000000000, source: "10-K 2025, Item 1 Competition"}
    - {ticker: CCC, source: "human view commentary, Economic Moat, 2026-10-02"}
A peer with no source, or a name with more than 4 peers, is refused (the whole file is checked).
Each column is read, with no request, from what the run already holds:
  watchlist      a watchlist stock with data/stocks/<T>/: revenue CAGR 3y (pb facts), operating margin
                 latest and 5-year average, FCF margin, ROIC, net debt / FCF, P/E, EV / FCF, yield,
                 payout, dividend CAGR 3/5/10y, market cap, price CAGR and total return 5y
  stage-2 row    a row of the run's screen.yaml marked stage: 2 (or any row of a one-stage screen): the
                 broker screener's P/E, yield, payout, 3- and 10-year dividend growth, 3-year EPS growth
                 (data/screen/stocks.yaml) and market cap, plus the row's Eulerpool returns; margins,
                 ROIC and FCF are "DATA UNAVAILABLE (stage-2 row: no statements)"
  not in stage 2 any other cited competitor: every cell "not in stage 2: DATA UNAVAILABLE". It is never
                 fetched; pb screen deep --include adds a named competitor to stage 2 before its
                 Eulerpool step.
Every cell names its file and field; a missing figure is a gap, never 0. The table tests a human view of
the moat; it never sets a rating.
Examples:
  pb peers AAA --run <date> --md
  pb peers AAA --file data/runs/<date>/peer_inputs.yaml`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r := cmp.Or(run, e.latestRun())
			path := file
			if path == "" {
				path = e.path("runs", r, "peer_inputs.yaml")
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("%w (write the cited peer list to data/runs/%s/peer_inputs.yaml)", err, r)
			}
			var in PeerInputs
			if err := yaml.Unmarshal(b, &in); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			if err := in.Validate(); err != nil {
				return err
			}
			t, err := e.peerTable(in, strings.ToUpper(args[0]), r)
			if err != nil {
				return err
			}
			t.File = filepath.ToSlash(path)
			if e.md {
				_, err := fmt.Fprint(e.out, peersMarkdown(t))
				return err
			}
			return e.printJSON(t)
		},
	}
	c.Flags().StringVar(&run, "run", "", "run date whose peer_inputs.yaml and screen.yaml to read (default: the newest run)")
	c.Flags().StringVar(&file, "file", "", "the peer list (default data/runs/<run>/peer_inputs.yaml)")
	return c
}

// peerTable builds the table for ticker from the validated inputs.
func (e *env) peerTable(in PeerInputs, ticker, run string) (PeerTable, error) {
	t := PeerTable{Ticker: ticker, Run: run}
	var name *PeerName
	for i := range in.Names {
		if strings.EqualFold(in.Names[i].Ticker, ticker) {
			name = &in.Names[i]
		}
	}
	if name == nil {
		return t, fmt.Errorf("%s has no entry in peer_inputs.yaml", ticker)
	}
	var doc ScreenDoc
	okScreen, err := e.readYAML(&doc, "runs", run, "screen.yaml")
	if err != nil {
		return t, err
	}
	if !okScreen {
		t.Notes = append(t.Notes, "no screen.yaml for run "+run+": only watchlist names can be read")
	}
	var pool struct {
		Rows []ScreenStock `yaml:"rows"`
	}
	_, _ = e.readYAML(&pool, "screen", "stocks.yaml")
	w, err := e.readWatchlist()
	if err != nil {
		return t, err
	}
	t.Columns = append(t.Columns, e.peerColumn(PeerRef{Ticker: ticker}, "", doc, pool.Rows, w))
	for _, p := range name.Peers {
		t.Columns = append(t.Columns, e.peerColumn(p, p.Source, doc, pool.Rows, w))
	}
	return t, nil
}

// peerColumn reads one name: the watchlist dossier first, else its stage-2 row, else the gap.
func (e *env) peerColumn(p PeerRef, cited string, doc ScreenDoc, pool []ScreenStock, w Watchlist) PeerColumn {
	tk := strings.ToUpper(strings.TrimSpace(p.Ticker))
	col := PeerColumn{Ticker: tk, Cited: cited, Cells: map[string]PeerCell{}}
	onList := false
	for _, it := range w.Items {
		if it.Kind == kindStock && strings.EqualFold(it.Ticker, tk) && (p.ISIN == "" || it.ISIN == "" || strings.EqualFold(it.ISIN, p.ISIN)) {
			onList = true
		}
	}
	dir := dirName(tk)
	if _, err := os.Stat(e.path("stocks", dir, "financial_data.yaml")); onList && err == nil {
		d := &peerDossier{facts: e.facts(dir, kindStock, 5)}
		d.derived, _ = e.readUnder(filepath.Join("stocks", dir, "derived.yaml"))
		d.financed, _ = e.readUnder(filepath.Join("stocks", dir, "financial_data.yaml"))
		col.Basis = PeerWatchlist
		for _, m := range peerMetrics {
			if m.dossier == nil {
				col.Cells[m.key] = PeerCell{Gap: unavailable + " (not in the dossier)"}
				continue
			}
			col.Cells[m.key] = m.dossier(d)
		}
		return col
	}
	row := -1
	for i, c := range doc.Stocks {
		if (p.ISIN != "" && strings.EqualFold(c.ISIN, p.ISIN)) || (p.ISIN == "" && strings.EqualFold(c.Ticker, tk)) {
			if row < 0 || deepRow(c.Stage) {
				row = i
			}
		}
	}
	if (row < 0 || !deepRow(doc.Stocks[row].Stage)) && onList {
		col.Basis = PeerWatchlist
		for _, m := range peerMetrics {
			col.Cells[m.key] = PeerCell{Gap: unavailable + " (no data/stocks/" + dir + "/financial_data.yaml: pb ep fetch writes it)"}
		}
		return col
	}
	if row < 0 || !deepRow(doc.Stocks[row].Stage) {
		col.Basis = PeerOutside
		for _, m := range peerMetrics {
			col.Cells[m.key] = PeerCell{Gap: PeerNotInStage2}
		}
		return col
	}
	c := doc.Stocks[row]
	col.Basis = PeerStage2
	var rv any
	if b, err := docfmt.MarshalYAML(c); err == nil {
		_ = yaml.Unmarshal(b, &rv)
	}
	where := fmt.Sprintf("screen.yaml stocks[ticker=%s]", c.Ticker)
	for _, m := range peerMetrics {
		switch {
		case m.key == "eps_growth_3y_pct":
			col.Cells[m.key] = poolCell(pool, c)
		case m.row == "":
			col.Cells[m.key] = PeerCell{Gap: cmpOr(m.rowGap, unavailable)}
		default:
			if x := numAt(rv, m.row); x != nil {
				col.Cells[m.key] = PeerCell{Value: x, Source: where + "." + m.row}
			} else {
				col.Cells[m.key] = PeerCell{Gap: unavailable + " (" + where + "." + m.row + " is empty)"}
			}
		}
	}
	return col
}

// poolCell is the screener's 3-year EPS growth for a row, from the pool pb ly screen saved.
func poolCell(pool []ScreenStock, c ScreenCandidate) PeerCell {
	for _, s := range pool {
		if (c.ISIN != "" && strings.EqualFold(s.ISIN, c.ISIN) && strings.EqualFold(s.MIC, c.MIC)) || (c.ISIN == "" && strings.EqualFold(s.Ticker, c.Ticker)) {
			if s.EPSGrowth3yPct != nil {
				return PeerCell{Value: s.EPSGrowth3yPct, Source: fmt.Sprintf("screen/stocks.yaml rows[ticker=%s].eps_growth_3y_pct", s.Ticker)}
			}
			break
		}
	}
	return PeerCell{Gap: unavailable + " (screen/stocks.yaml has no eps_growth_3y_pct for " + c.Ticker + ")"}
}

// peersMarkdown is the table, one row per figure and one column per name, each cell with its source.
func peersMarkdown(t PeerTable) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Peers of %s (run %s)\n\n", t.Ticker, t.Run)
	fmt.Fprintf(&b, "Peer list: %s. Each cell: the figure (its file and field), or the gap. No request was made; this table never sets a moat rating.\n\n", t.File)
	b.WriteString("| Figure |")
	for _, c := range t.Columns {
		fmt.Fprintf(&b, " %s (%s) |", c.Ticker, c.Basis)
	}
	b.WriteString("\n|---|")
	for range t.Columns {
		b.WriteString("---|")
	}
	b.WriteString("\n")
	for _, m := range peerMetrics {
		fmt.Fprintf(&b, "| %s |", m.label)
		for _, c := range t.Columns {
			cell := c.Cells[m.key]
			if cell.Value != nil {
				fmt.Fprintf(&b, " %s (%s) |", fnum(cell.Value), cell.Source)
			} else {
				fmt.Fprintf(&b, " %s |", cell.Gap)
			}
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	for _, c := range t.Columns[1:] {
		fmt.Fprintf(&b, "- %s: named in %s\n", c.Ticker, c.Cited)
	}
	for _, n := range t.Notes {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	return b.String()
}
