package pbcli

// screendeep.go - pb screen deep: the cut between the two stages of a screen. Stage 1 is the draft
// on the broker's screener figures alone; the rows pb screen deep marks stage: 2 are the only ones
// pb screen enrich --deep-only and pb ep returns --screen --deep-only ask Eulerpool about. No network.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

// The flags pb screen deep puts on a row it keeps or drops by name, or keeps as a sector peer.
const (
	DeepIncludedFlag = "stage 2 by name (pb screen deep --include)"
	DeepExcludedFlag = "stage 1 by name (pb screen deep --exclude)"
	deepPeerPrefix   = "stage 2: peer room for sector "
)

// deepRow reports a row that gets Eulerpool data: stage 2, or any row of a one-stage screen.
func deepRow(stage int) bool { return stage != 1 }

func screenDeepCmd(e *env) *cobra.Command {
	var run, include, exclude string
	var nStocks, nFunds, peers int
	c := &cobra.Command{
		Use:   "deep [--run D] [--stocks N] [--funds M] [--include T,...] [--exclude T,...]",
		Short: "Mark the screen rows that go on to stage 2 (Eulerpool data); the rest stay stage 1 (no network)",
		Long: `The cut of a two-stage screen. Reads the run's screen.yaml (pb screen draft), keeps every row, and marks
the first N stocks and M funds in the draft's rank order stage: 2; every other row is stage: 1 (the broker's
screener figures only). Then pb screen enrich --deep-only and pb ep returns --screen --deep-only ask
Eulerpool only for the stage-2 rows, and --estimate counts only those.
  --stocks N, --funds M  default to the strategy's screen_deep_stocks and screen_deep_funds; unset is every
                         drafted row (one stage, as before these keys).
  --include T,...        stage 2 whatever the cut (flagged "stage 2 by name"), on top of N.
  --exclude T,...        stage 1 whatever the rank (flagged "stage 1 by name"). Give the reason for each
                         name you include or drop in the row's reason or in screen_notes.md.
  --peers-per-sector K   default the strategy's screen_deep_peers_per_sector (unset: none): for every
                         broker sector holding a stage-2 stock, the next K ranked stocks of that sector
                         also go on (flagged "stage 2: peer room for sector ..."), so pb peers has peers
                         with Eulerpool returns at no request beyond stage 2.
With nothing to cut (no N, M, include, exclude or peer room) the file is left as it is: a one-stage screen.
Run it again to redo the cut; the earlier marks and flags are replaced.
Examples:
  pb screen deep --run <date>
  pb screen deep --run <date> --stocks 40 --funds 12 --include KO --exclude XYZ`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			st := pack.Active().Strategy
			if !cmd.Flags().Changed("stocks") {
				nStocks = st.ScreenDeepStocksN()
			}
			if !cmd.Flags().Changed("funds") {
				nFunds = st.ScreenDeepFundsN()
			}
			if !cmd.Flags().Changed("peers-per-sector") {
				peers = st.PeersPerSector()
			}
			r := cmp.Or(run, e.today())
			var doc ScreenDoc
			ok, err := e.readYAML(&doc, "runs", r, "screen.yaml")
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("no screen.yaml for run %s: run pb screen draft first", r)
			}
			inc, exc := listSet(include), listSet(exclude)
			if nStocks < 0 && nFunds < 0 && len(inc) == 0 && len(exc) == 0 && peers <= 0 {
				return e.printJSON(map[string]any{"file": e.path("runs", r, "screen.yaml"), "changed": false,
					"note": "nothing to cut: screen_deep_stocks and screen_deep_funds are not set in your strategy and no flag was given, so every row gets Eulerpool data (one stage)"})
			}
			rep := screenDeep(&doc, nStocks, nFunds, peers, inc, exc)
			p, err := e.writeYAML(doc, "runs", r, "screen.yaml")
			if err != nil {
				return err
			}
			rep["file"] = p
			return e.printJSON(rep)
		},
	}
	c.Flags().StringVar(&run, "run", "", "run date (default today)")
	c.Flags().IntVar(&nStocks, "stocks", -1, "stock rows for stage 2 (default: the strategy's screen_deep_stocks, else every row)")
	c.Flags().IntVar(&nFunds, "funds", -1, "fund rows for stage 2 (default: the strategy's screen_deep_funds, else every row)")
	c.Flags().IntVar(&peers, "peers-per-sector", 0, "next-ranked stocks kept per stage-2 sector (default: the strategy's screen_deep_peers_per_sector, else none)")
	c.Flags().StringVar(&include, "include", "", "comma-separated tickers marked stage 2 whatever the cut")
	c.Flags().StringVar(&exclude, "exclude", "", "comma-separated tickers left at stage 1 whatever the rank")
	return c
}

// screenDeep marks the rows' stages (n < 0: every row) and returns the report.
func screenDeep(doc *ScreenDoc, nStocks, nFunds, peers int, include, exclude []string) map[string]any {
	inc, exc := map[string]bool{}, map[string]bool{}
	for _, t := range include {
		inc[t] = true
	}
	for _, t := range exclude {
		exc[t] = true
		delete(inc, t)
	}
	seen := map[string]bool{}
	clean := func(flags []string) []string {
		return slices.DeleteFunc(flags, func(f string) bool {
			return f == DeepIncludedFlag || f == DeepExcludedFlag || strings.HasPrefix(f, deepPeerPrefix)
		})
	}
	// mark gives a row's stage, taken in rank order, and the flag it earns.
	mark := func(ticker string, taken *int, n int) (int, string) {
		t := strings.ToUpper(ticker)
		seen[t] = true
		switch {
		case exc[t]:
			return 1, DeepExcludedFlag
		case inc[t]:
			return 2, DeepIncludedFlag
		case n < 0 || *taken < n:
			*taken++
			return 2, ""
		}
		return 1, ""
	}
	// The rows in rank order, the file's order left as it is; included names take no place of the N.
	order := func(n int, rank func(i int) int) []int {
		idx := make([]int, n)
		for i := range idx {
			idx[i] = i
		}
		slices.SortStableFunc(idx, func(a, b int) int { return cmp.Compare(rank(a), rank(b)) })
		return idx
	}
	stockOrder := order(len(doc.Stocks), func(i int) int { return doc.Stocks[i].Rank })
	taken := 0
	for _, i := range stockOrder {
		c := &doc.Stocks[i]
		c.Flags = clean(c.Flags)
		var f string
		c.Stage, f = mark(c.Ticker, &taken, nStocks)
		if f != "" {
			c.Flags = append(c.Flags, f)
		}
	}
	// The per-sector room: the next-ranked stage-1 stocks of each sector holding a stage-2 row.
	room := map[string][]string{}
	if peers > 0 {
		deep := map[string]bool{}
		for _, c := range doc.Stocks {
			if c.Stage == 2 && c.Sector != "" {
				deep[c.Sector] = true
			}
		}
		for _, i := range stockOrder {
			c := &doc.Stocks[i]
			if c.Stage != 1 || !deep[c.Sector] || exc[strings.ToUpper(c.Ticker)] || len(room[c.Sector]) >= peers {
				continue
			}
			c.Stage = 2
			c.Flags = append(c.Flags, deepPeerPrefix+c.Sector)
			room[c.Sector] = append(room[c.Sector], c.Ticker)
		}
	}
	fTaken := 0
	for _, i := range order(len(doc.Funds), func(i int) int { return doc.Funds[i].Rank }) {
		c := &doc.Funds[i]
		c.Stage, _ = mark(c.Ticker, &fTaken, nFunds)
	}
	var notes []string
	for _, t := range append(slices.Clone(include), exclude...) {
		if !seen[t] {
			notes = append(notes, fmt.Sprintf("%s: not a row of screen.yaml (pb screen draft --include adds a name to the draft)", t))
		}
	}
	count := func(stages []int) (s1, s2 int) {
		for _, s := range stages {
			if s == 1 {
				s1++
			} else {
				s2++
			}
		}
		return
	}
	var ss, fs []int
	for _, c := range doc.Stocks {
		ss = append(ss, c.Stage)
	}
	for _, c := range doc.Funds {
		fs = append(fs, c.Stage)
	}
	s1, s2 := count(ss)
	f1, f2 := count(fs)
	rep := map[string]any{"changed": true, "stocks_stage2": s2, "stocks_stage1": s1, "funds_stage2": f2, "funds_stage1": f1}
	byName := func(set map[string]bool) []string {
		var out []string
		for t := range set {
			if seen[t] {
				out = append(out, t)
			}
		}
		slices.Sort(out)
		return out
	}
	if l := byName(inc); len(l) > 0 {
		rep["included"] = l
	}
	if l := byName(exc); len(l) > 0 {
		rep["excluded"] = l
	}
	if len(room) > 0 {
		rep["peer_room"] = room
	}
	if len(notes) > 0 {
		rep["notes"] = notes
	}
	return rep
}
