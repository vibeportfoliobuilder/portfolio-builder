package pbcli

// screenreuse.go - the screen's carry-forward (--reuse-days): a candidate enriched in an earlier
// run's screen.yaml within N days gets those values, with the run's date, instead of new requests.

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// epFundSource is the source line enrich gives a fund's Eulerpool facts.
const epFundSource = "eulerpool etf profile and holdings"

var runDir = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// priorScreen is an earlier run's screen.yaml.
type priorScreen struct {
	run string
	doc ScreenDoc
}

// priorScreens are the screen.yaml of the runs before run and at most days old, newest first.
func (e *env) priorScreens(run string, days int) []priorScreen {
	if days <= 0 {
		return nil
	}
	ents, _ := os.ReadDir(e.path("runs"))
	var runs []string
	for _, d := range ents {
		if d.IsDir() && runDir.MatchString(d.Name()) && d.Name() < run {
			if at, ok := parseDate(d.Name()); ok && e.now().UTC().Sub(at) <= time.Duration(days)*24*time.Hour {
				runs = append(runs, d.Name())
			}
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(runs)))
	var out []priorScreen
	for _, r := range runs {
		var doc ScreenDoc
		if ok, err := e.readYAML(&doc, "runs", r, "screen.yaml"); ok && err == nil {
			out = append(out, priorScreen{r, doc})
		}
	}
	return out
}

func carriedNote(run string) string {
	return fmt.Sprintf("carried forward from the run of %s (--reuse-days), not fetched again", run)
}

// carriedReturns is a copy of a returns block with the note that says where it came from.
func carriedReturns(f *returns.Figures, run string) *returns.Figures {
	cp := *f
	cp.Notes = append(slices.Clone(f.Notes), carriedNote(run))
	return &cp
}

// reuseStockReturns fills the stock candidates' returns blocks from earlier runs; it returns the
// ISINs filled.
func reuseStockReturns(doc *ScreenDoc, priors []priorScreen) map[string]bool {
	done := map[string]bool{}
	for i := range doc.Stocks {
		c := &doc.Stocks[i]
		if c.ISIN == "" {
			continue
		}
		for _, p := range priors {
			if j := slices.IndexFunc(p.doc.Stocks, func(o ScreenCandidate) bool { return o.ISIN == c.ISIN && o.Returns != nil }); j >= 0 {
				c.Returns = carriedReturns(p.doc.Stocks[j].Returns, p.run)
				addStableGroups(c)
				done[c.ISIN] = true
				break
			}
		}
	}
	return done
}

// priorFundReturns is the newest earlier returns block for a fund ISIN, with its run.
func priorFundReturns(isin string, priors []priorScreen) (*returns.Figures, string) {
	for _, p := range priors {
		for _, f := range p.doc.Funds {
			if f.ISIN == isin && f.Returns != nil {
				return f.Returns, p.run
			}
		}
	}
	return nil, ""
}

// reuseEnrich copies the Eulerpool facts of funds and the industries of stocks from earlier runs; it
// returns the ISINs it filled, which enrich then does not ask for.
func reuseEnrich(doc *ScreenDoc, priors []priorScreen) map[string]bool {
	done := map[string]bool{}
	for i := range doc.Funds {
		c := &doc.Funds[i]
		if c.ISIN == "" || done[c.ISIN] {
			continue
		}
	funds:
		for _, p := range priors {
			for _, o := range p.doc.Funds {
				if o.ISIN != c.ISIN || o.Facts == nil || !slices.Contains(o.Facts.Sources, epFundSource) {
					continue
				}
				for k := range doc.Funds {
					if doc.Funds[k].ISIN != c.ISIN {
						continue
					}
					f := factsOf(&doc.Funds[k])
					f.TERPct = cmpOrPtr(f.TERPct, o.Facts.TERPct)
					f.AUMMillions = cmpOrPtr(f.AUMMillions, o.Facts.AUMMillions)
					f.Holdings = o.Facts.Holdings
					addSource(f, epFundSource+" ("+strings.TrimPrefix(carriedNote(p.run), "carried forward ")+")")
				}
				done[c.ISIN] = true
				break funds
			}
		}
	}
	for i := range doc.Stocks {
		c := &doc.Stocks[i]
		if c.ISIN == "" || c.Industry != "" {
			continue
		}
		for _, p := range priors {
			if j := slices.IndexFunc(p.doc.Stocks, func(o ScreenCandidate) bool { return o.ISIN == c.ISIN && o.Industry != "" }); j >= 0 {
				c.Industry = p.doc.Stocks[j].Industry
				c.IndustrySource = carriedSource(cmpOr(p.doc.Stocks[j].IndustrySource, "eulerpool"), p.run)
				done[c.ISIN] = true
				break
			}
		}
	}
	return done
}

// carriedSource is a figure source carried from an earlier date: "eulerpool, carried from <date>";
// a broker figure stays "broker" (it costs nothing to read again).
func carriedSource(src, date string) string {
	if src == "broker" || strings.Contains(src, "carried from") {
		return src
	}
	return src + ", carried from " + date
}

func cmpOrPtr(a, b *float64) *float64 {
	if a != nil {
		return a
	}
	return b
}

// reuseSavedReturns copies a stock row's block from data/stocks/<T>/returns.yaml (pb ep returns
// --watchlist) when that file is younger than days and the same company (the watchlist's or
// financial_data.yaml's ISIN), and newer than a block carried from an earlier run; it adds the ISINs
// it filled to done.
func (e *env) reuseSavedReturns(doc *ScreenDoc, days int, done map[string]bool) {
	if days <= 0 {
		return
	}
	w, _ := e.readWatchlist()
	isinOf := map[string]string{}
	for _, it := range w.Items {
		if it.ISIN != "" {
			isinOf[dirName(it.Ticker)] = it.ISIN
		}
	}
	for i := range doc.Stocks {
		c := &doc.Stocks[i]
		t := dirName(c.Ticker)
		if c.ISIN == "" || !deepRow(c.Stage) {
			continue
		}
		asOf, young := e.young(days, "stocks", t, "returns.yaml")
		if !young {
			continue
		}
		isin := isinOf[t]
		if isin == "" {
			var fd struct {
				ISIN string `yaml:"isin"`
			}
			_, _ = e.readYAML(&fd, "stocks", t, "financial_data.yaml")
			isin = fd.ISIN
		}
		if !strings.EqualFold(isin, c.ISIN) {
			continue
		}
		if done[c.ISIN] && c.Returns != nil && c.Returns.AsOf >= asOf {
			continue
		}
		var f returns.Figures
		if ok, err := e.readYAML(&f, "stocks", t, "returns.yaml"); !ok || err != nil {
			continue
		}
		f.Notes = append(slices.DeleteFunc(f.Notes, func(n string) bool { return n == returns.TotalReturnNote }),
			fmt.Sprintf("copied from data/stocks/%s/returns.yaml of %s (--reuse-days), not fetched again", t, asOf))
		c.Returns = &f
		addStableGroups(c)
		done[c.ISIN] = true
	}
}
