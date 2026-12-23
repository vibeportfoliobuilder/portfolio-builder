package pbcli

// screen_enrich.go - pb screen enrich: what the public screener lacks, on the run's screen.yaml
// Funds get yield, TER, distribution policy and AUM from the broker's own screener (when a
// connector saved its rows) and TER, AUM and holdings of 0.5%+ from Eulerpool; stocks get an
// industry (Eulerpool's profile, else the broker's finer sector).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

func screenEnrichCmd(e *env) *cobra.Command {
	var run, brokerDir, industry string
	var noEP, estimate, deepOnly bool
	var reuseDays int
	c := &cobra.Command{
		Use:   "enrich [--run D] [--broker DIR] [--no-eulerpool]",
		Short: "Add fund yield/TER/policy/AUM/holdings and stock industries to the run's screen.yaml",
		Long: `Fills what the public screener leaves out, so the Screen page can judge funds and sectors:
  funds:  yield, TER, distribution policy, AUM and benchmark from the broker's own screener: the
          pages a broker connector saved in DIR (--broker; needs a connector that reads them);
          TER, AUM and every holding of 0.5% or more from Eulerpool (2 cached requests per ISIN).
  stocks: the industry from Eulerpool's profile (1 cached request each), else the broker's sector.
An accumulating fund's yield is 0. The yield also goes into the fund's returns block, which the page's
Yield column reads. Run after pb ep returns --screen (which rewrites the returns blocks).
--reuse-days N copies a fund's Eulerpool facts and a stock's industry from an earlier run's screen.yaml
within N days, noted with that run's date, instead of asking again. --estimate counts the requests;
--max-requests and --reserve cap them as on pb ep. A 429 or a reached cap never clears a field: those
ISINs are listed under eulerpool_rate_limited.
--deep-only asks Eulerpool only for the stage-2 rows of a two-stage screen (pb screen deep); stage-1 rows
keep the broker's figures only, and --estimate counts only the stage-2 rows.
--industry broker takes a stock's industry from the broker's screener sector, at 0 requests (fund facts
and holdings still come from Eulerpool); --industry eulerpool (the default) asks Eulerpool's profile.
--no-eulerpool drops both. Each stock's industry_source says where its industry came from: broker,
eulerpool, or "eulerpool, carried from <run>".
Every fund row without broker_facts gets them from data/etfs/<T>/broker.yaml when a connector saved that
fund (same ISIN): the broker's yield, last dividend and currency, 5-year return with its return_basis
(total, price or unknown: never a total return unless the basis says so), launch date, line and as_of.
Every row also gets a yoc block, the net yield on cost after 5 and 10 years of one payment made today
(no reinvestment): yoc_5y_pct and yoc_10y_pct = net_yield_pct × (1 + g)^(n−1), with g, growth_pct and
growth_basis from rules.ProjectedDividendGrowth (the strategy's projection_growth_haircut × the lowest of
the dividend CAGRs present: returns.dividend_growth_pct 10y and 5y, else growth_10y_pct, and growth_3y_pct;
capped at projection_growth_cap_pct), the rule derived.yaml yoc_path and pb portfolio check use. A row
without a net yield or a growth figure says why under n_a (funds: no dividend growth source yet).
Examples:
  pb screen enrich --run <date>
  pb screen enrich --run <date> --deep-only --industry broker`,
		RunE: func(cmd *cobra.Command, args []string) error {
			r := cmp.Or(run, e.today())
			var doc ScreenDoc
			ok, err := e.readYAML(&doc, "runs", r, "screen.yaml")
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("no screen.yaml for run %s", r)
			}
			if industry != "eulerpool" && industry != "broker" {
				return fmt.Errorf("--industry: broker or eulerpool, not %q", industry)
			}
			rep := map[string]any{}
			hadIndustry := map[int]bool{}
			for i, c := range doc.Stocks {
				hadIndustry[i] = c.Industry != ""
			}
			if brokerDir != "" {
				enrichFromBroker := screenEnrichers[strings.ToLower(pack.Active().Broker.Key)]
				if enrichFromBroker == nil {
					return errors.New("--broker: no broker connector that reads a saved screener is installed")
				}
				n, err := enrichFromBroker(&doc, brokerDir)
				if err != nil {
					return err
				}
				rep["broker_rows"] = n
			}
			for i := range doc.Stocks {
				if c := &doc.Stocks[i]; !hadIndustry[i] && c.Industry != "" && c.IndustrySource == "" {
					c.IndustrySource = "broker"
				}
			}
			if n := e.fillBrokerFacts(&doc); n > 0 {
				rep["broker_facts"] = n
			}
			if industry == "broker" {
				for i := range doc.Stocks {
					if c := &doc.Stocks[i]; c.Industry == "" && c.Sector != "" {
						c.Industry, c.IndustrySource = c.Sector, "broker"
					}
				}
			}
			skip := reuseEnrich(&doc, e.priorScreens(r, reuseDays))
			if len(skip) > 0 {
				rep["reused"] = len(skip)
			}
			if deepOnly {
				if n := stageOneSkips(&doc, skip); n > 0 {
					rep["stage1_skipped"] = n
				}
			}
			if estimate {
				cl, err := e.epClient()
				if err != nil {
					return err
				}
				cl.Estimate = true
				enrichFromEulerpoolLimited(cmd.Context(), cl, &doc, skip)
				return e.printJSON(estimateReport(cl))
			}
			if !noEP {
				cl, err := e.epClient()
				if err != nil {
					return err
				}
				errs, limited := enrichFromEulerpoolLimited(cmd.Context(), cl, &doc, skip)
				rep["eulerpool_errors"] = errs
				if len(limited) > 0 {
					rep["eulerpool_rate_limited"] = limited
					rep["rate_limited"] = true
				}
				epTally(cl, rep)
			}
			fillScreenYoC(&doc)
			p, err := e.writeYAML(doc, "runs", r, "screen.yaml")
			if err != nil {
				return err
			}
			rep["file"] = p
			return e.printJSON(rep)
		},
	}
	c.Flags().StringVar(&run, "run", "", "run date (default today)")
	c.Flags().StringVar(&brokerDir, "broker", "", "folder with the broker screener pages a connector saved")
	c.Flags().BoolVar(&noEP, "no-eulerpool", false, "skip the Eulerpool requests")
	c.Flags().BoolVar(&estimate, "estimate", false, "count the Eulerpool requests this would make (cache misses); nothing is asked or written")
	c.Flags().IntVar(&reuseDays, "reuse-days", 0, "copy fund facts and industries from an earlier run's screen.yaml within N days")
	c.Flags().BoolVar(&deepOnly, "deep-only", false, "ask Eulerpool only for stage-2 rows (pb screen deep)")
	c.Flags().StringVar(&industry, "industry", "eulerpool", "where a stock's industry comes from: eulerpool (1 request each) or broker (the screener's sector, 0 requests)")
	addEPLimitFlags(c.Flags(), &e.ep)
	return c
}

// ScreenEnricher merges a broker's own screener rows (saved by its connector in dir) into the
// run's candidates and returns how many rows it read. A broker connector registers one.
type ScreenEnricher func(doc *ScreenDoc, dir string) (int, error)

var screenEnrichers = map[string]ScreenEnricher{}

// RegisterScreenEnricher installs the broker screener merge pb screen enrich --broker runs while
// the broker pack named key is active.
func RegisterScreenEnricher(key string, f ScreenEnricher) {
	screenEnrichers[strings.ToLower(strings.TrimSpace(key))] = f
}

// NotCoveredFlag marks a screen stock Eulerpool does not carry: no statements, dividend ledger or returns
// from the vendor, so the analysts would mark its figures DATA UNAVAILABLE (the screener's rows still apply).
const NotCoveredFlag = "not covered by Eulerpool: no vendor financials, dividend ledger or returns"

// enrichFromEulerpool adds TER, AUM and holdings to funds, and the industry to stocks.
func enrichFromEulerpool(ctx context.Context, cl *eulerpool.Client, doc *ScreenDoc) []string {
	errs, _ := enrichFromEulerpoolLimited(ctx, cl, doc, nil)
	return errs
}

// enrichFromEulerpoolLimited is enrichFromEulerpool that also lists the ISINs a plan limit (a 429,
// the run's budget) left as they were: a limited answer never clears a field.
func enrichFromEulerpoolLimited(ctx context.Context, cl *eulerpool.Client, doc *ScreenDoc, skip map[string]bool) (errs, limited []string) {
	var mu sync.Mutex
	fail := func(t string, err error) {
		mu.Lock()
		defer mu.Unlock()
		why := err.Error()
		switch {
		case errors.Is(err, eulerpool.ErrNotFound):
			why = "not covered by Eulerpool"
		case errors.Is(err, eulerpool.ErrEstimated):
			return
		case eulerpool.Limited(err):
			why = eulerpool.LimitHeadline(err) + "; left as it was"
		}
		errs = append(errs, t+": "+why)
	}
	limit := func(isin string, err error) {
		if eulerpool.Limited(err) {
			mu.Lock()
			limited = append(limited, isin)
			mu.Unlock()
		}
	}
	facts := map[string]*eulerpool.ETFFacts{}
	var isins []string
	for _, f := range doc.Funds {
		if f.ISIN != "" && facts[f.ISIN] == nil && !skip[f.ISIN] {
			facts[f.ISIN] = &eulerpool.ETFFacts{}
			isins = append(isins, f.ISIN)
		}
	}
	sort.Strings(isins)
	pool(len(isins), func(i int) {
		x, err := cl.Facts(ctx, isins[i])
		if err != nil {
			fail(isins[i], err)
			limit(isins[i], err)
			return
		}
		mu.Lock()
		*facts[isins[i]] = x
		mu.Unlock()
	})
	for i := range doc.Funds {
		c := &doc.Funds[i]
		x := facts[c.ISIN]
		if x == nil || (x.TER == nil && x.AUMMillions == nil && len(x.Holdings) == 0) {
			continue
		}
		f := factsOf(c)
		f.TERPct = cmp.Or(f.TERPct, x.TER)
		f.AUMMillions = cmp.Or(f.AUMMillions, x.AUMMillions)
		f.Holdings = x.Holdings
		addSource(f, epFundSource)
	}
	pool(len(doc.Stocks), func(i int) {
		c := &doc.Stocks[i]
		if c.ISIN == "" || c.Industry != "" || skip[c.ISIN] {
			return
		}
		p, err := cl.Profile(ctx, c.ISIN)
		if err != nil {
			fail(c.Ticker, err)
			limit(c.ISIN, err)
			if errors.Is(err, eulerpool.ErrNotFound) {
				// Shown on the Screen page: picking it means no vendor financials downstream.
				mu.Lock()
				c.Flags = append(c.Flags, NotCoveredFlag)
				mu.Unlock()
			}
			return
		}
		c.Industry = cmp.Or(p.Industry, p.Sector)
		if c.Industry != "" {
			c.IndustrySource = "eulerpool"
		}
	})
	sort.Strings(errs)
	sort.Strings(limited)
	return errs, limited
}

// stageOneSkips adds to skip the ISINs that only stage-1 rows hold (--deep-only), and returns how
// many rows that leaves out.
func stageOneSkips(doc *ScreenDoc, skip map[string]bool) int {
	deep := map[string]bool{}
	for _, c := range doc.Stocks {
		if deepRow(c.Stage) {
			deep[c.ISIN] = true
		}
	}
	for _, c := range doc.Funds {
		if deepRow(c.Stage) {
			deep[c.ISIN] = true
		}
	}
	add := func(isin string, stage int) {
		if !deepRow(stage) && isin != "" && !deep[isin] {
			skip[isin] = true
		}
	}
	for _, c := range doc.Stocks {
		add(c.ISIN, c.Stage)
	}
	for _, c := range doc.Funds {
		add(c.ISIN, c.Stage)
	}
	return stage1Rows(doc)
}

// stage1Rows counts the rows marked stage 1.
func stage1Rows(doc *ScreenDoc) int {
	n := 0
	for _, c := range doc.Stocks {
		if !deepRow(c.Stage) {
			n++
		}
	}
	for _, c := range doc.Funds {
		if !deepRow(c.Stage) {
			n++
		}
	}
	return n
}

func factsOf(c *FundCandidate) *FundFacts {
	if c.Facts == nil {
		c.Facts = &FundFacts{}
	}
	return c.Facts
}

func addSource(f *FundFacts, s string) {
	for _, x := range f.Sources {
		if x == s {
			return
		}
	}
	f.Sources = append(f.Sources, s)
}

func ptrF(v float64) *float64 { return &v }
