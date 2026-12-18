package pbcli

// ep.go - pb ep fetch | etf | macro | news: Eulerpool dossiers for the watchlist.

import (
	"errors"
	"fmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

func epCmd(e *env) *cobra.Command {
	c := &cobra.Command{
		Use:   "ep",
		Short: "Eulerpool: financials, dividends, ETFs, macro and US news (needs EULERPOOL_API_KEY)",
		Long: `Eulerpool supplies statements, dividends, ratios, estimates, ownership, insiders, prices,
ETF profiles and holdings, and macro data. Raw responses are cached outside the repository at
os.UserCacheDir()/pb/eulerpool (200 MB cap, 30-day prune). Pass ISINs where you can: the
vendor's tickers carry suffixes (VOD.L, VOW3.DE). A name may be given as TICKER=ISIN.

The request quota. Eulerpool's Free plan has a monthly quota (1,000 requests in 2026-12; the vendor's
headers state the current limit) and answers 429 once it is used up; failed calls and cache hits do
not count. A cold run is about 20 requests per stock (fetch), 5-6 per fund (etf), 7-9 for macro, 1 per
name for news, 3 per stock and 2 per fund for returns, and about 300 for the screen (returns --screen,
screen enrich). Every command reports "requests" and the vendor's "quota" (limit, remaining, reset,
window, as_of: the X-RateLimit headers, which the API enforces; the account portal may count
differently). pb ep quota prints the last one for free.
  --max-requests N  network requests this run may make, retries included (env PB_EP_MAX_REQUESTS)
  --reserve N       stop once the last known remaining quota is at or below N (default 50)
  --estimate        (fetch, etf, returns) count the requests a run would make; nothing is asked or written
A 429, or a cap reached, never overwrites a file: the name's previous file stays as it was, its line
says "kept the file from <as_of>" under "kept", and the report says "rate_limited": true. Once the
month's quota is used up nothing more is asked in that run. Successful answers stay cached (7 days
for fundamentals), so the next run after the reset asks only for what is missing.
Requests are paced 220 ms apart (the Free plan allows 5 a second); EULERPOOL_PACE_MS overrides it.`,
	}
	addEPLimitFlags(c.PersistentFlags(), &e.ep)
	c.AddCommand(epFetchCmd(e), epETFCmd(e), epMacroCmd(e), epNewsCmd(e), epReturnsCmd(e), epQuotaCmd(e))
	return c
}

// fetchResult is one name's line in a fetch report.
type fetchResult struct {
	Ticker string `yaml:"ticker" json:"ticker"`
	ID     string `yaml:"id" json:"id"`
	File   string `yaml:"file,omitempty" json:"file,omitempty"`
	Gaps   int    `yaml:"data_gaps,omitempty" json:"data_gaps,omitempty"`
	Error  string `yaml:"error,omitempty" json:"error,omitempty"`
	// Kept is the file a plan limit (a 429, the run's budget) left as it was.
	Kept string `yaml:"kept,omitempty" json:"kept,omitempty"`
	// limited marks a result a plan limit cut short.
	limited bool
}

// limitedAny reports whether a plan limit cut any result short.
func limitedAny(res []fetchResult) bool {
	for _, r := range res {
		if r.limited {
			return true
		}
	}
	return false
}

// fetchReport is the JSON of a fetch: the results, "rate_limited" when a limit cut one short, and the tally.
func fetchReport(cl *eulerpool.Client, res []fetchResult) map[string]any {
	out := map[string]any{"results": res}
	if limitedAny(res) {
		out["rate_limited"] = true
	}
	return epTally(cl, out)
}

// parallel runs f over targets, four at a time, keeping the input order.
func parallel(ts []target, f func(target) fetchResult) []fetchResult {
	out := make([]fetchResult, len(ts))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, t := range ts {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			out[i] = f(t)
		}()
	}
	wg.Wait()
	return out
}

func epFetchCmd(e *env) *cobra.Command {
	var watch, estimate bool
	c := &cobra.Command{
		Use:   "fetch <TICKER|ISIN|TICKER=ISIN ...> | --watchlist",
		Short: "Fetch the Eulerpool dossier of stocks into data/stocks/<T>/financial_data.yaml",
		Long: `About 20 requests per name when cold. Writes data/stocks/<T>/financial_data.yaml (20–35 KB):
identity, data_gaps, price (CAGRs, monthly closes), ratios (payout, Debt/FCF, PEGY), analyst targets and
estimates, TTM/annual/quarterly statements, dividend_history (streaks, CAGRs, by fiscal year), shares,
insider transactions. A 404 (not covered, e.g. a preferred share) is reported and the run goes on.
Examples:
  pb ep fetch KO VOD=GB00BH4HKS39
  pb ep fetch --watchlist`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ts, err := e.targets(args, watch, kindStock)
			if err != nil {
				return err
			}
			cl, err := e.epClient()
			if err != nil {
				return err
			}
			cl.Estimate = estimate
			res := parallel(ts, func(t target) fetchResult {
				r := fetchResult{Ticker: t.Ticker, ID: t.ID}
				d, err := cl.Fetch(cmd.Context(), t.ID)
				if estimate {
					return r
				}
				if err != nil {
					r.Error = err.Error()
					switch {
					case errors.Is(err, eulerpool.ErrNotFound):
						r.Error = "not covered by Eulerpool: " + err.Error()
					case eulerpool.Limited(err):
						r.limited = true
						r.Error, r.Kept = e.keptNote(err, "stocks", t.Ticker, "financial_data.yaml")
					}
					return r
				}
				r.Gaps = len(d.DataGaps)
				r.File, err = e.writeYAML(d, "stocks", t.Ticker, "financial_data.yaml")
				if err != nil {
					r.Error = err.Error()
				}
				return r
			})
			if estimate {
				return e.printJSON(estimateReport(cl))
			}
			if err := e.writeVendorGaps(res); err != nil {
				return err
			}
			return e.printJSON(fetchReport(cl, res))
		},
	}
	c.Flags().BoolVar(&watch, "watchlist", false, "every stock in data/watchlist.yaml")
	c.Flags().BoolVar(&estimate, "estimate", false, "count the requests this would make (cache misses); nothing is asked or written")
	return c
}

func epETFCmd(e *env) *cobra.Command {
	var watch, estimate bool
	c := &cobra.Command{
		Use:   "etf <ISIN|TICKER=ISIN ...> | --watchlist",
		Short: "Fetch Eulerpool ETF data into data/etfs/<T>/financial_data.yaml",
		Long: `5 requests per fund: profile (TER, AUM, NAV), quotes, top holdings, countries, sectors.
Eulerpool has NO ETF distributions: the yield comes from the broker's fund data (broker.yaml).
An ISIN alone resolves to one listing of the vendor's choosing (a USD fund can come back as its EUR line), so the
line the broker trades (broker.yaml's symbol and venue, e.g. VALU.L) is asked for first (one more
request); data_gaps names the line used, holes in the quote series and a price far from the NAV.
Examples:
  pb ep etf CSPX=IE00B5BMR087
  pb ep etf --watchlist`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ts, err := e.targets(args, watch, kindETF)
			if err != nil {
				return err
			}
			cl, err := e.epClient()
			if err != nil {
				return err
			}
			cl.Estimate = estimate
			res := parallel(ts, func(t target) fetchResult {
				r := fetchResult{Ticker: t.Ticker, ID: t.ID}
				d, err := cl.ETFLine(cmd.Context(), t.ID, e.fundLine(t))
				if estimate {
					return r
				}
				if err != nil {
					r.Error = err.Error()
					if eulerpool.Limited(err) {
						r.limited = true
						r.Error, r.Kept = e.keptNote(err, "etfs", t.Ticker, "financial_data.yaml")
					}
					return r
				}
				r.Gaps = len(d.DataGaps)
				r.File, err = e.writeYAML(d, "etfs", t.Ticker, "financial_data.yaml")
				if err != nil {
					r.Error = err.Error()
				}
				return r
			})
			if estimate {
				return e.printJSON(estimateReport(cl))
			}
			return e.printJSON(fetchReport(cl, res))
		},
	}
	c.Flags().BoolVar(&watch, "watchlist", false, "every ETF in data/watchlist.yaml")
	c.Flags().BoolVar(&estimate, "estimate", false, "count the requests this would make (cache misses); nothing is asked or written")
	return c
}

func epMacroCmd(e *env) *cobra.Command {
	var watch bool
	var countries string
	var back, ahead int
	c := &cobra.Command{
		Use:   "macro [--watchlist] [--countries DE,US,...]",
		Short: "Fetch macro data for the watchlist's countries into data/macro.yaml",
		Long: `7–9 requests: policy rates, US rates, FX against the home currency (1m and 1y change), CPI, the macro calendar
(60 days back, 28 ahead) and country risk. The country pack's macro_areas are always included; --watchlist adds the
countries of the watched stocks, from watchlist.yaml and financial_data.yaml (both when they differ: an ADR is
listed in the US but its home country's macro and risk still matter).
pb derive reads the FX block to convert market caps into USD, so run this before derive.
Example:
  pb ep macro --watchlist`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cs := listSet(countries)
			if watch {
				var err error
				if cs, err = e.watchCountries(cs); err != nil {
					return err
				}
			}
			cl, err := e.epClient()
			if err != nil {
				return err
			}
			defer cl.SaveQuota()
			m, err := cl.Macro(cmd.Context(), cs, eulerpool.MacroOptions{LookbackDays: back, AheadDays: ahead, Home: pack.Home(), BaseAreas: pack.Active().Country.MacroAreas, Currencies: pack.Active().Strategy.IncomeCurrencies})
			if eulerpool.Limited(err) {
				note, _ := e.keptNote(err, "macro.yaml")
				return fmt.Errorf("%w (%s)", err, strings.Replace(note, eulerpool.LimitHeadline(err)+"; ", "", 1))
			}
			if err != nil {
				return err
			}
			p, err := e.writeYAML(m, "macro.yaml")
			if err != nil {
				return err
			}
			return e.printJSON(epTally(cl, map[string]any{"file": p, "countries": m.Countries, "fx": m.FX, "data_gaps": m.DataGaps}))
		},
	}
	c.Flags().BoolVar(&watch, "watchlist", false, "add the watched stocks' countries, from watchlist.yaml and financial_data.yaml")
	c.Flags().StringVar(&countries, "countries", "", "comma-separated alpha-2 countries to add")
	c.Flags().IntVar(&back, "lookback-days", 0, "calendar days back (default 60)")
	c.Flags().IntVar(&ahead, "ahead-days", 0, "calendar days ahead (default 28)")
	return c
}

// watchCountries adds the watched names' countries to cs: the watchlist row's, then the dossier's when it
// differs (the vendor gives a depositary receipt its listing country, and a moved listing can make the
// dossier's the truer one), each once, in watchlist order.
func (e *env) watchCountries(cs []string) ([]string, error) {
	w, err := e.readWatchlist()
	if err != nil {
		return nil, err
	}
	add := func(c string) {
		if c = strings.ToUpper(strings.TrimSpace(c)); c != "" && !slices.Contains(cs, c) {
			cs = append(cs, c)
		}
	}
	for _, it := range w.Items {
		add(it.Country)
		var d eulerpool.Dossier
		if ok, _ := e.readYAML(&d, "stocks", dirName(it.Ticker), "financial_data.yaml"); ok {
			add(d.Identity.Country)
		}
	}
	return cs, nil
}

func epNewsCmd(e *env) *cobra.Command {
	var n int
	var market bool
	c := &cobra.Command{
		Use:   "news <TICKER|ISIN> | --market",
		Short: "Eulerpool company news (fresh for US names only) into data/stocks/<T>/news_eulerpool.yaml",
		Long: `Reads research/news for one name. US news is fresh; non-US feeds froze in Feb 2026, so use
pb news search (the broker's feed, when a connector supplies one) for non-US names. --market reads the general market feed into data/market_news.yaml.
Examples:
  pb ep news KO
  pb ep news --market`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.epClient()
			if err != nil {
				return err
			}
			defer cl.SaveQuota()
			if market {
				as, err := cl.MarketNews(cmd.Context(), n)
				if err != nil {
					return err
				}
				if _, err := e.writeYAML(map[string]any{"as_of": e.today(), "source": "eulerpool", "articles": as}, "market_news.yaml"); err != nil {
					return err
				}
				return e.printJSON(as)
			}
			ts, err := e.targets(args, false, "")
			if err != nil {
				return err
			}
			if len(ts) != 1 {
				return fmt.Errorf("one name at a time")
			}
			as, err := cl.News(cmd.Context(), ts[0].ID, n)
			if err != nil {
				return err
			}
			if _, err := e.writeYAML(map[string]any{"as_of": e.today(), "source": "eulerpool", "articles": as}, "stocks", ts[0].Ticker, "news_eulerpool.yaml"); err != nil {
				return err
			}
			return e.printJSON(as)
		},
	}
	c.Flags().IntVar(&n, "n", 20, "how many articles")
	c.Flags().BoolVar(&market, "market", false, "the general market feed instead of one name")
	return c
}

// writeVendorGaps keeps the full text of the gaps true of every Eulerpool dossier once, in
// data/vendor_gaps.yaml, after a fetch that wrote at least one dossier (each names it in one line).
func (e *env) writeVendorGaps(res []fetchResult) error {
	for _, r := range res {
		if r.File != "" && r.Error == "" {
			_, err := e.writeYAML(map[string]any{"eulerpool": eulerpool.VendorGaps()}, eulerpool.VendorGapsFile)
			return err
		}
	}
	return nil
}
