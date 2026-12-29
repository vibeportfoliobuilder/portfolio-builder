package pbcli

// prepare.go - pb run prepare: one compact file per agent and batch holding the routine reads of the
// agent's Inputs section, run once in code with the same read-only helpers the agent would call one
// turn at a time (pb get, pb facts, pb news list, pb run section, pb edgar --md, pb packs --brief).
// Every block names its file and field or command; a missing input is a DATA UNAVAILABLE line.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/agent/livetool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/store"
)

// The size limits that keep a prepared file compact: a text value, a list, a run-file section and,
// by default, one name's blocks together. What is cut names the command that prints the rest.
const (
	prepTextCap    = 1200
	prepListCap    = 24
	prepSectionCap = 3000
	prepNameCap    = 12000
)

// The kinds of block a recipe holds.
const (
	pbFields   = "fields"   // fields of one of the name's files (pb get <T> <file> <field…>)
	pbFacts    = "facts"    // pb facts <T> --md
	pbNews     = "news"     // pb news list <T> --dedupe --md
	pbMgmtNews = "mgmtnews" // the same, only the headlines naming management or the board
	pbEdgar    = "edgar"    // pb edgar <T> --md, from edgar.yaml
	pbFlags    = "redflags" // only its Red flags
	pbSection  = "section"  // the name's section of a run file (pb run section <file> <T>)
	pbNotes    = "notes"    // the name's rows of screen_notes.md
	pbCall     = "call"     // whether earnings_call.txt exists, and its size (never its text)
)

// prepBlock is one read for one name. File is a file in the name's folder (fields) or a run file
// glob (section, notes); Sub keeps only the sub-heading of a section starting with it; Prev reads
// the newest earlier run instead of this one.
type prepBlock struct {
	Kind   string
	File   string
	Fields []string
	Sub    string
	Prev   bool
}

// prepShared is one read for the whole batch: strategy keys (nil Keys: all of it), fields of a
// data/ file, or a run file's summary (Heading: the heading prefix instead of ## Summary).
type prepShared struct {
	Kind    string // "strategy", "fields", "summary"
	File    string
	Fields  []string
	Keys    []string
	Heading string
}

// prepRecipe is what one agent's Inputs section asks for, per stock and per fund.
type prepRecipe struct {
	Agent      string
	StocksOnly bool // funds have nothing to test: listed once as out of scope
	Shared     []prepShared
	Stock, ETF []prepBlock
}

var upstreamSummaries = []prepShared{
	{Kind: "summary", File: "moat_review.md"}, {Kind: "summary", File: "ceo_review.md"},
	{Kind: "summary", File: "scenarios.md"}, {Kind: "summary", File: "news_macro*.md", Heading: "Status"},
}

var etfFundBlocks = []prepBlock{
	{Kind: pbFields, File: "broker.yaml", Fields: []string{"fund.yield_pct", "fund.dividend", "fund.dividend_currency", "fund.ter_pct", "fund.distribution_policy",
		"fund.domicile", "fund.benchmark", "fund.aum_millions", "fund.return_5y_pct", "fund.return_basis", "fund.top_holdings", "fund.countries", "fund.industries", "fund.kid_url",
		"dividend_payments.payments.-8:"}},
	{Kind: pbFields, File: "financial_data.yaml", Fields: []string{"as_of", "name", "currency", "ter", "domicile", "price.current", "price.price_as_of", "price.cagr_5y", "price.cagr_10y", "data_gaps"}},
	{Kind: pbFields, File: "human_view.yaml", Fields: []string{"as_of", "source", "covered", "fund", "quantitative"}},
}

// prepRecipes holds one recipe per analyst (the agents' Inputs sections, .claude/agents/*.md).
// The stress tester works on the mixes and gets none.
var prepRecipes = map[string]prepRecipe{
	"moat-reviewer": {Agent: "moat-reviewer", StocksOnly: true,
		Stock: []prepBlock{
			{Kind: pbFields, File: "human_view.yaml", Fields: []string{"as_of", "source", "covered", "rating", "moat", "moat_trend", "moat_trend_note", "uncertainty",
				"fair_value", "fair_value_currency", "fair_value_as_of", "capital_allocation", "bull_case", "bear_case", "commentary.*.title", "commentary.*.date",
				"commentary[title=Economic Moat].text"}},
			{Kind: pbFacts},
			{Kind: pbFields, File: "financial_data.yaml", Fields: []string{"as_of", "identity.industry", "identity.description", "ratios", "ttm.period_end",
				"years.-5:.fiscal_year", "years.-5:.statements.gross_profit", "years.-5:.statements.net_income", "quarters.-4:.period_end", "quarters.-4:.statements.op_income", "data_gaps"}},
			{Kind: pbFields, File: "derived.yaml", Fields: []string{"industry", "country", "rules.group", "rules.cap_band", "human_view", "broker_consensus", "ttm_used", "data_gaps"}},
			{Kind: pbFields, File: "broker.yaml", Fields: []string{"company.sector", "company.rating_mean", "company.rating_date", "company.target_mean", "company.target_low", "company.target_high", "company.target_analysts"}},
			{Kind: pbFields, File: "edgar.yaml", Fields: []string{"filings[form=10-K].filed", "filings[form=10-K].url"}},
			{Kind: pbNotes, File: "screen_notes.md"},
		}},
	"ceo-filter": {Agent: "ceo-filter", StocksOnly: true,
		Shared: []prepShared{{Kind: "summary", File: "moat_review.md"}},
		Stock: []prepBlock{
			{Kind: pbEdgar},
			{Kind: pbFields, File: "human_view.yaml", Fields: []string{"as_of", "capital_allocation", "commentary[title=Capital Allocation].text", "commentary[title=Financial Health].text", "bull_case", "bear_case"}},
			{Kind: pbFacts},
			{Kind: pbFields, File: "financial_data.yaml", Fields: []string{"insider_transactions", "shares.outstanding", "shares.share_count_trend", "shares.top_holders",
				"years.-5:.fiscal_year", "years.-5:.statements.stock_issued_net", "years.-5:.statements.dividends_paid", "ratios.roic", "ratios.roe", "data_gaps"}},
			{Kind: pbFields, File: "broker.yaml", Fields: []string{"upcoming_events[type=EARNINGS]", "company.eps", "earnings_call"}},
			{Kind: pbFields, File: "derived.yaml", Fields: []string{"broker_consensus", "data_gaps"}},
			{Kind: pbCall},
			{Kind: pbMgmtNews},
			{Kind: pbNotes, File: "screen_notes.md"},
		}},
	"scenario-analyst": {Agent: "scenario-analyst",
		Shared: []prepShared{
			{Kind: "strategy", Keys: []string{"max_payout_pct", "max_reit_payout_pct", "price_growth_pct", "projection_growth_haircut", "projection_growth_cap_pct"}},
			{Kind: "fields", File: "macro.yaml", Fields: []string{"as_of", "us_rates", "policy_rates", "cpi", "fx", "country_risk", "data_gaps"}},
		},
		Stock: []prepBlock{
			{Kind: pbFields, File: "financial_data.yaml", Fields: []string{"as_of", "currency", "price_currency", "price.current", "price.price_as_of", "price.52_week_high", "price.52_week_low",
				"price.market_cap", "price.cagr_1y", "price.cagr_5y", "price.cagr_10y", "price.monthly_closes", "ratios", "analyst", "ttm.period_end",
				"years.-5:.fiscal_year", "years.-5:.statements.net_debt", "years.-5:.statements.dividends_paid", "shares.share_count_trend",
				"dividend_history.currency", "dividend_history.ttm_per_share", "dividend_history.yield", "dividend_history.payments_per_year",
				"dividend_history.cagr_1y", "dividend_history.cagr_3y", "dividend_history.cagr_5y", "dividend_history.cagr_10y",
				"dividend_history.payment_years", "dividend_history.no_cut_years", "dividend_history.increase_streak_years", "dividend_history.last_ex_date",
				"dividend_history.by_fy.-10:", "data_gaps"}},
			{Kind: pbFacts},
			{Kind: pbFields, File: "derived.yaml", Fields: []string{"price", "price_currency", "yield_pct", "dividend_growth_pct", "payout_pct", "fcf_payout_pct", "debt_to_fcf",
				"pe", "pegy", "rules.group", "rules.cap_band", "rules.withholding", "rules.net_yield_pct", "rules.safe_dividend", "human_view", "broker_consensus",
				"dividend_currency", "yoc_path", "max_drawdown_pct", "special_dividends", "ttm_used", "data_gaps"}},
			{Kind: pbFields, File: "human_view.yaml", Fields: []string{"as_of", "moat", "moat_trend", "fair_value", "fair_value_currency", "fair_value_as_of", "uncertainty",
				"bull_case", "bear_case", "commentary.*.title"}},
			{Kind: pbFields, File: "broker.yaml", Fields: []string{"company.dividend_yield_pct", "company.ttm_dividend", "company.payout_ratio_pct", "company.div_growth_3y_pct",
				"company.div_growth_10y_pct", "company.target_mean", "company.target_low", "company.target_high", "company.rating_mean", "dividend_payments.payments.-8:"}},
			{Kind: pbSection, File: "moat_review.md"},
			{Kind: pbSection, File: "ceo_review.md"},
			{Kind: pbNotes, File: "screen_notes.md"},
		},
		ETF: etfFundBlocks,
	},
	"news-macro-analyst": {Agent: "news-macro-analyst",
		Shared: []prepShared{
			{Kind: "fields", File: "macro.yaml", Fields: []string{"as_of", "policy_rates", "us_rates", "fx", "cpi", "calendar", "country_risk", "data_gaps"}},
		},
		Stock: []prepBlock{
			{Kind: pbNews},
			{Kind: pbFields, File: "broker.yaml", Fields: []string{"upcoming_events"}},
			{Kind: pbFlags},
			{Kind: pbFields, File: "derived.yaml", Fields: []string{"sector", "industry", "country", "rules.withholding", "rules.safe_dividend"}},
			{Kind: pbFields, File: "human_view.yaml", Fields: []string{"as_of", "bear_case"}},
			{Kind: pbSection, File: "moat_review.md", Sub: "What would change"},
			{Kind: pbSection, File: "ceo_review.md", Sub: "What would change"},
			{Kind: pbSection, File: "verdicts.md", Sub: "What would change", Prev: true},
			{Kind: pbNotes, File: "screen_notes.md"},
		},
		ETF: []prepBlock{
			{Kind: pbNews},
			{Kind: pbFields, File: "broker.yaml", Fields: []string{"upcoming_events", "fund.distribution_policy", "fund.dividend_currency", "fund.domicile", "fund.top_holdings", "fund.countries"}},
			{Kind: pbSection, File: "verdicts.md", Sub: "What would change", Prev: true},
		},
	},
	"committee-chair": {Agent: "committee-chair",
		Shared: append([]prepShared{{Kind: "strategy"}}, upstreamSummaries...),
		Stock: []prepBlock{
			{Kind: pbFields, File: "derived.yaml", Fields: []string{"rules.group", "rules.groups", "rules.group_notes", "rules.cap_band", "rules.withholding", "rules.net_yield_pct",
				"rules.safe_dividend", "yield_pct", "dividend_growth_pct", "payout_pct", "debt_to_fcf", "pegy", "price_cagr_pct", "human_view", "broker_consensus", "ttm_used", "data_gaps"}},
			{Kind: pbFacts},
			{Kind: pbFields, File: "human_view.yaml", Fields: []string{"as_of", "moat", "moat_trend", "fair_value", "fair_value_currency", "uncertainty", "capital_allocation"}},
			{Kind: pbSection, File: "moat_review.md"},
			{Kind: pbSection, File: "ceo_review.md"},
			{Kind: pbSection, File: "scenarios.md"},
			{Kind: pbSection, File: "news_macro*.md"},
			{Kind: pbNotes, File: "screen_notes.md"},
		},
		ETF: append(slices.Clone(etfFundBlocks), prepBlock{Kind: pbSection, File: "scenarios.md"}, prepBlock{Kind: pbSection, File: "news_macro*.md"}, prepBlock{Kind: pbNotes, File: "screen_notes.md"}),
	},
	"portfolio-strategist": {Agent: "portfolio-strategist",
		Shared: append([]prepShared{{Kind: "strategy"}, {Kind: "summary", File: "verdicts.md", Heading: "Verdict table"},
			{Kind: "fields", File: "macro.yaml", Fields: []string{"as_of", "fx", "data_gaps"}}}, upstreamSummaries...),
		Stock: []prepBlock{
			{Kind: pbFields, File: "derived.yaml", Fields: []string{"rules.group", "rules.cap_band", "rules.withholding", "rules.net_yield_pct", "dividend_currency", "rules.safe_dividend",
				"sector", "industry", "max_drawdown_pct", "yoc_path", "data_gaps"}},
			{Kind: pbFields, File: "financial_data.yaml", Fields: []string{"currency", "price_currency", "price.current", "price.price_as_of", "price.52_week_high"}},
			{Kind: pbFields, File: "broker.yaml", Fields: []string{"company.beta"}},
			{Kind: pbFields, File: "human_view.yaml", Fields: []string{"as_of", "moat", "moat_trend", "fair_value", "fair_value_currency"}},
			{Kind: pbSection, File: "verdicts.md"},
			{Kind: pbSection, File: "scenarios.md"},
			{Kind: pbSection, File: "news_macro*.md"},
		},
		ETF: append(slices.Clone(etfFundBlocks), prepBlock{Kind: pbSection, File: "verdicts.md"}, prepBlock{Kind: pbSection, File: "scenarios.md"}),
	},
}

// prepAgentName accepts an agent's name as the three harnesses spell it (moat_reviewer, moat-reviewer).
func prepAgentName(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "_", "-")
}

func runPrepareCmd(e *env) *cobra.Command {
	var run, agent, tickers string
	var part, maxChars int
	c := &cobra.Command{
		Use:   "prepare --run <date> --agent <name> [--tickers T,…] [--part N] [--max-chars N]",
		Short: "Write one agent's inputs for a batch into data/runs/<date>/prepared/<agent>[_partN].md",
		Long: `Runs the routine reads of an agent's Inputs section once, in code, before the agent starts, and writes
them into one compact Markdown file: data/runs/<date>/prepared/<agent>.md, or <agent>_part<N>.md with --part.
The agent reads it first; its read-only helpers stay for anything missing and for checking a figure.
Agents (a recipe per agent, in code): moat-reviewer, ceo-filter, scenario-analyst, news-macro-analyst,
committee-chair, portfolio-strategist (moat_reviewer etc. also accepted). The mix builder and the stress
tester work on the mixes and get no pack.
  moat-reviewer         human_view.yaml moat, trend, Economic Moat commentary and dates; pb facts; ratios
                        and margin series; derived.yaml group, cap band, broker_consensus; broker targets;
                        the latest 10-K; the name's screen_notes.md rows (funds: out of scope)
  ceo-filter            pb edgar --md (red flags first, the DEF 14A and 8-K URLs) from edgar.yaml; capital
                        allocation; pb facts; insiders, share count, holders; broker.yaml earnings rows with
                        recent_surprises and company.eps; whether earnings_call.txt exists; the management
                        headlines of pb news list --dedupe; this run's moat_review.md summary
  scenario-analyst      price, dividend history and TTM dividend, ratios, analyst targets; pb facts;
                        derived.yaml figures with yoc_path; the human view's fair value and its date; broker
                        figures; the strategy keys it applies; macro.yaml; this run's moat_review.md and
                        ceo_review.md sections for the name (funds: broker fund data, Eulerpool facts)
  news-macro-analyst    pb news list --dedupe; broker.yaml upcoming_events; edgar red flags; derived.yaml
                        sector, country, withholding, safe dividend; bear_case; the "What would change"
                        blocks of moat_review.md and ceo_review.md and of the newest earlier verdicts.md;
                        macro.yaml
  committee-chair       the strategy; each upstream file's summary; per name derived.yaml rules, pb facts,
                        the human view and its sections of moat_review.md, ceo_review.md, scenarios.md and
                        news_macro_<date>.md (funds: broker fund data and the fund's human view)
  portfolio-strategist  the strategy; the verdict table and the upstream summaries; macro.yaml fx; per name
                        derived.yaml group, cap band, withholding, yoc_path, drawdown; price; company.beta;
                        its sections of verdicts.md, scenarios.md and news_macro_<date>.md
Rule 1 holds inside the file: every block names the file and field, or the command, it was read from
(cite that, never the prepared file), and a missing file, field or section is a DATA UNAVAILABLE line.
Names come in watchlist order (--tickers picks some; default every name). Text over 1,200 characters,
lists over 24 items and run-file sections over 3,000 characters are cut, and a name's blocks stop at
--max-chars (default 12,000): each cut names the command that prints the rest. A run file written in
batches is read as pb run join would join it. Read-only on data/ apart from the one output file; no
network.
Examples:
  pb run prepare --run <date> --agent scenario-analyst --tickers KO,O,VHYL --part 2
  pb run prepare --run <date> --agent committee-chair`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if run == "" {
				run = e.latestRun()
			}
			if run == "" {
				return fmt.Errorf("--run: no run folder under %s", e.path("runs"))
			}
			name := prepAgentName(agent)
			if name == "stress-tester" || name == "mix-builder" {
				return fmt.Errorf("--agent %s: it works on the mixes and gets no prepared file", name)
			}
			r, ok := prepRecipes[name]
			if !ok {
				var ks []string
				for k := range prepRecipes {
					ks = append(ks, k)
				}
				sort.Strings(ks)
				return fmt.Errorf("--agent %q: one of %s", agent, strings.Join(ks, ", "))
			}
			if part < 0 {
				return fmt.Errorf("--part must be 1 or more")
			}
			w, err := e.readWatchlist()
			if err != nil {
				return err
			}
			items, err := pickItems(w.Items, tickers)
			if err != nil {
				return err
			}
			if len(items) == 0 {
				return fmt.Errorf("no names: data/watchlist.yaml is empty or --tickers matched none")
			}
			p := &preparer{e: e, run: run, recipe: r, items: items, all: w.Items, part: part, nameCap: maxChars, tickerArg: tickers}
			md := p.render()
			base := name
			if part > 0 {
				base += "_part" + strconv.Itoa(part)
			}
			out := e.path("runs", run, "prepared", base+".md")
			if err := store.WriteFileAtomic(out, []byte(md)); err != nil {
				return err
			}
			var names []string
			for _, it := range items {
				names = append(names, it.Ticker)
			}
			return e.printJSON(map[string]any{"file": out, "agent": name, "run": run, "part": part, "names": names,
				"bytes": len(md), "data_unavailable": strings.Count(md, unavailable), "cut": p.cuts})
		},
	}
	c.Flags().StringVar(&run, "run", "", "run date (default: the newest data/runs/<date>)")
	c.Flags().StringVar(&agent, "agent", "", "the agent the file is for (moat-reviewer, ceo-filter, scenario-analyst, news-macro-analyst, committee-chair, portfolio-strategist)")
	c.Flags().StringVar(&tickers, "tickers", "", "the batch's names, comma-separated (default: every watchlist name)")
	c.Flags().IntVar(&part, "part", 0, "the batch number N: writes <agent>_part<N>.md")
	c.Flags().IntVar(&maxChars, "max-chars", prepNameCap, "the most characters one name's blocks may take; later blocks become pointers")
	_ = c.MarkFlagRequired("agent")
	return c
}

// preparer renders one prepared file.
type preparer struct {
	e         *env
	run       string
	recipe    prepRecipe
	items     []WatchItem
	all       []WatchItem
	part      int
	nameCap   int
	tickerArg string
	cuts      int
	files     map[string]prepRunFile
}

// prepRunFile is a run file as an agent would read it (whole, else its batch files joined).
type prepRunFile struct{ name, md string }

func (p *preparer) render() string {
	var b strings.Builder
	cmdline := "pb run prepare --run " + p.run + " --agent " + p.recipe.Agent
	if p.tickerArg != "" {
		cmdline += " --tickers " + strings.ToUpper(strings.ReplaceAll(p.tickerArg, " ", ""))
	}
	title := "# Prepared inputs: " + p.recipe.Agent + ", run " + p.run
	if p.part > 0 {
		title += ", part " + strconv.Itoa(p.part)
		cmdline += " --part " + strconv.Itoa(p.part)
	}
	if p.nameCap != prepNameCap {
		cmdline += " --max-chars " + strconv.Itoa(p.nameCap)
	}
	fmt.Fprintf(&b, "%s\n\nWritten by `%s`. Read this file first: it holds the routine reads of your Inputs section for these names, in watchlist order. "+
		"Every block names the file and field, or the command, it was read from: cite that source, never this file. %s marks an input that is missing. "+
		"Long text, long lists and long sections are cut, and each cut names the command that prints the rest. The read-only helpers stay for anything not here and for checking a figure.\n\n",
		title, cmdline, unavailable)
	var names, out []string
	for _, it := range p.items {
		if p.recipe.StocksOnly && it.Kind == kindETF {
			out = append(out, it.Ticker)
			continue
		}
		names = append(names, it.Ticker+" ("+it.Kind+")")
	}
	fmt.Fprintf(&b, "Names: %s\n", strings.Join(names, ", "))
	if len(out) > 0 {
		fmt.Fprintf(&b, "Out of scope (funds, nothing for this agent to test): %s\n", strings.Join(out, ", "))
	}
	if len(p.recipe.Shared) > 0 {
		b.WriteString("\n## Shared inputs\n\n")
		for _, s := range p.recipe.Shared {
			b.WriteString(p.shared(s))
		}
	}
	for _, it := range p.items {
		if p.recipe.StocksOnly && it.Kind == kindETF {
			continue
		}
		b.WriteString("\n" + p.name(it))
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// name renders one name's blocks within the size cap; the blocks past it become pointers.
func (p *preparer) name(it WatchItem) string {
	var b strings.Builder
	head := "## " + it.Ticker
	if it.Name != "" {
		head += " — " + it.Name
	}
	fmt.Fprintf(&b, "%s (%s)\n\n", head, it.Kind)
	blocks := p.recipe.Stock
	if it.Kind == kindETF {
		blocks = p.recipe.ETF
	}
	if len(blocks) == 0 {
		b.WriteString("No inputs prepared for a fund by this recipe.\n")
		return b.String()
	}
	used := 0
	for i, bl := range blocks {
		s := p.block(it, bl)
		if i > 0 && used+len(s) > p.nameCap {
			p.cuts++
			fmt.Fprintf(&b, "- Not included (size cap of %d characters for one name): %s\n", p.nameCap, p.pointer(it, bl))
			continue
		}
		used += len(s)
		b.WriteString(s)
	}
	return b.String()
}

// folder is the name's data folder: data/etfs/<T> for a fund, else data/stocks/<T>.
func folder(it WatchItem) string {
	if it.Kind == kindETF {
		return filepath.ToSlash(filepath.Join("etfs", dirName(it.Ticker)))
	}
	return filepath.ToSlash(filepath.Join("stocks", dirName(it.Ticker)))
}

// pointer is the command that reads a block by hand.
func (p *preparer) pointer(it WatchItem, bl prepBlock) string {
	t := it.Ticker
	switch bl.Kind {
	case pbFields:
		return "`./pb get " + t + " " + bl.File + " " + quoteFields(bl.Fields) + "`"
	case pbFacts:
		return "`./pb facts " + t + " --md`"
	case pbNews, pbMgmtNews:
		return "`./pb news list " + t + " --dedupe --md`"
	case pbEdgar, pbFlags:
		return "`./pb edgar " + t + " --md`"
	case pbSection:
		return "`./pb run section " + p.runFileName(bl.File, bl.Prev) + " " + t + "`"
	case pbNotes:
		return "the " + t + " rows of runs/" + p.run + "/" + bl.File + " (Grep)"
	case pbCall:
		return folder(it) + "/earnings_call.txt"
	}
	return bl.Kind
}

func quoteFields(fs []string) string {
	q := make([]string, len(fs))
	for i, f := range fs {
		if strings.ContainsAny(f, "[]*: ") {
			q[i] = "'" + f + "'"
		} else {
			q[i] = f
		}
	}
	return strings.Join(q, " ")
}

func (p *preparer) block(it WatchItem, bl prepBlock) string {
	switch bl.Kind {
	case pbFields:
		rel := folder(it) + "/" + bl.File
		cmd := "./pb get " + it.Ticker + " " + bl.File
		return p.fields(rel, bl.Fields, cmd)
	case pbFacts:
		d := p.e.facts(it.Ticker, it.Kind, 5)
		return "### pb facts " + it.Ticker + " --md\n\n" + demotePrepared(factsMarkdown(d)) + "\n"
	case pbNews, pbMgmtNews:
		return p.news(it, bl.Kind == pbMgmtNews)
	case pbEdgar, pbFlags:
		return p.edgar(it, bl.Kind == pbFlags)
	case pbSection:
		return p.section(it, bl)
	case pbNotes:
		return p.notes(it, bl.File)
	case pbCall:
		rel := folder(it) + "/earnings_call.txt"
		if fi, err := os.Stat(p.e.path(rel)); err == nil {
			return fmt.Sprintf("### %s\n\nPresent, %d bytes (pb calltext wrote it from the deck): read it whole and cite earnings_call.pdf p.N.\n\n", rel, fi.Size())
		}
		return fmt.Sprintf("### %s\n\n- %s: no %s (run ./pb calltext %s once; with no deck, no call was saved).\n\n", rel, unavailable, rel, it.Ticker)
	}
	return ""
}

// fields prints the fields of one YAML file under data/ as a YAML block, in the recipe's order,
// with one DATA UNAVAILABLE line per field the file lacks and one line per cut.
func (p *preparer) fields(rel string, fields []string, cmd string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### %s (%s)\n\n", rel, cmd)
	v, err := p.e.readUnder(rel)
	if err != nil {
		fmt.Fprintf(&b, "- %s: no %s\n\n", unavailable, rel)
		return b.String()
	}
	doc := &yaml.Node{Kind: yaml.MappingNode}
	var missing, cuts []string
	for _, f := range fields {
		x := dig(v, f)
		if absent(x) {
			missing = append(missing, f)
			continue
		}
		x, cut := trimValue(x)
		for _, c := range cut {
			cuts = append(cuts, fmt.Sprintf("%s: %s; the rest: `%s %s`", f, c, cmd, quoteFields([]string{f})))
		}
		var n yaml.Node
		if err := n.Encode(x); err != nil {
			missing = append(missing, f)
			continue
		}
		doc.Content = append(doc.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: f}, &n)
	}
	if len(doc.Content) > 0 {
		y, err := docfmt.MarshalYAML(doc)
		if err == nil {
			b.WriteString("```yaml\n" + string(y) + "```\n")
		}
	}
	if len(missing) > 0 {
		fmt.Fprintf(&b, "- %s (not in %s): %s\n", unavailable, rel, strings.Join(missing, ", "))
	}
	for _, c := range cuts {
		p.cuts++
		fmt.Fprintf(&b, "- Cut: %s\n", c)
	}
	b.WriteString("\n")
	return b.String()
}

// absent says a dug value is missing: nil, an empty list or map, or a list of nothing.
func absent(x any) bool {
	switch y := x.(type) {
	case nil:
		return true
	case []any:
		for _, el := range y {
			if !absent(el) {
				return false
			}
		}
		return true
	case map[string]any:
		return len(y) == 0
	case string:
		return strings.TrimSpace(y) == ""
	}
	return false
}

// trimValue cuts long text to prepTextCap, lists to their first prepListCap items and maps keyed by
// date (a price series) to their last prepListCap keys; each cut is described.
func trimValue(x any) (any, []string) {
	var cuts []string
	var walk func(v any) any
	walk = func(v any) any {
		switch y := v.(type) {
		case time.Time:
			// An unquoted date decodes as a time: print it as the file wrote it.
			if y.Hour() == 0 && y.Minute() == 0 && y.Second() == 0 && y.Nanosecond() == 0 {
				return y.Format("2006-01-02")
			}
			return y.Format(time.RFC3339)
		case string:
			if n := len([]rune(y)); n > prepTextCap {
				cuts = append(cuts, fmt.Sprintf("text at %d of %d characters", prepTextCap, n))
				return string([]rune(y)[:prepTextCap]) + " …[cut]"
			}
		case []any:
			out := make([]any, 0, min(len(y), prepListCap))
			for i, el := range y {
				if i == prepListCap {
					cuts = append(cuts, fmt.Sprintf("the first %d of %d items", prepListCap, len(y)))
					break
				}
				out = append(out, walk(el))
			}
			return out
		case map[string]any:
			keys := make([]string, 0, len(y))
			for k := range y {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if len(keys) > prepListCap && dateKeys(keys) {
				cuts = append(cuts, fmt.Sprintf("the last %d of %d dates", prepListCap, len(keys)))
				keys = keys[len(keys)-prepListCap:]
			}
			out := make(map[string]any, len(keys))
			for _, k := range keys {
				out[k] = walk(y[k])
			}
			return out
		}
		return v
	}
	return walk(x), cuts
}

var dateKeyRe = regexp.MustCompile(`^\d{4}-\d{2}`)

func dateKeys(ks []string) bool {
	for _, k := range ks {
		if !dateKeyRe.MatchString(k) {
			return false
		}
	}
	return true
}

// demote pushes a command's Markdown headings below the prepared file's own (## per name, ###
// per block), outside code fences.
func demotePrepared(md string) string {
	lines := strings.Split(strings.TrimRight(md, "\n"), "\n")
	fence := false
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			continue
		}
		if !fence && strings.HasPrefix(l, "#") {
			lines[i] = "###" + l
			if strings.HasPrefix(l, "# ") {
				lines[i] = "####" + l[1:]
			}
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// mgmtRe finds the headlines that name management or the board.
var mgmtRe = regexp.MustCompile(`(?i)\b(ceo|cfo|coo|chief|chair(man|woman)?|president|executive|board|director|management|appoint\w*|resign\w*|retire\w*|steps? down|succe\w*|hires?|names? new)\b`)

func (p *preparer) news(it WatchItem, mgmt bool) string {
	rel := folder(it) + "/" + livetool.NewsLedgerFile
	cmd := "pb news list " + it.Ticker + " --dedupe --md"
	head := "### " + cmd
	if mgmt {
		head += ", the headlines naming management or the board"
	}
	l, err := livetool.ReadNewsLedger(p.e.ledgerDir(it.Ticker))
	if err != nil {
		return fmt.Sprintf("%s\n\n- %s: %s does not read: %v\n\n", head, unavailable, rel, err)
	}
	limit := 30
	if mgmt {
		limit = 0
	}
	items, dropped := listNews(l.Items, newsOpts{Dedupe: true, Limit: limit})
	if mgmt {
		items = slices.DeleteFunc(items, func(n NewsLine) bool { return !mgmtRe.MatchString(n.Headline) })
		if len(items) > 15 {
			items = items[:15]
		}
	}
	md := newsListMarkdown([]NewsListing{{Ticker: it.Ticker, File: rel, Total: len(l.Items), Shown: len(items), Dropped: dropped, Items: items}})
	if mgmt && len(items) == 0 && len(l.Items) > 0 {
		md += "No saved headline names management or the board.\n"
	}
	return head + "\n\n" + demotePrepared(md) + "\n"
}

func (p *preparer) edgar(it WatchItem, flagsOnly bool) string {
	rel := folder(it) + "/edgar.yaml"
	head := fmt.Sprintf("### pb edgar %s --md (as it prints %s; no network)", it.Ticker, rel)
	if flagsOnly {
		head = fmt.Sprintf("### Red flags of pb edgar %s --md (from %s; no network)", it.Ticker, rel)
	}
	var d EdgarDoc
	ok, err := p.e.readYAML(&d, rel)
	if err != nil || !ok {
		return fmt.Sprintf("%s\n\n- %s: no %s (not a US filer, or pb edgar %s not run)\n\n", head, unavailable, rel, it.Ticker)
	}
	md := edgarMarkdown(it.Ticker, d)
	if flagsOnly {
		i := strings.Index(md, "## Red flags")
		if i < 0 {
			return head + "\n\nNo red flags in " + rel + " (no late block, no flagged filing).\n\n"
		}
		md = md[i:]
		if j := strings.Index(md, "## Filings"); j > 0 {
			md = md[:j]
		}
	}
	return head + "\n\n" + demotePrepared(md) + "\n"
}

// runFile reads a run file as an agent would (whole, else its batch files joined); prev reads the
// newest earlier run that has it.
func (p *preparer) runFile(glob string, prev bool) prepRunFile {
	key := glob + strconv.FormatBool(prev)
	if f, ok := p.files[key]; ok {
		return f
	}
	if p.files == nil {
		p.files = map[string]prepRunFile{}
	}
	tickers := map[string]bool{}
	for _, it := range p.all {
		tickers[strings.ToUpper(it.Ticker)] = true
	}
	var f prepRunFile
	runs := []string{p.run}
	if prev {
		runs = p.earlierRuns()
	}
	for _, r := range runs {
		name, md, err := agentFile(p.e.path("runs", r), glob, tickers)
		if err == nil && name != "" {
			f = prepRunFile{name: "runs/" + r + "/" + name, md: md}
			break
		}
	}
	p.files[key] = f
	return f
}

// earlierRuns are the run folders before this one, newest first.
func (p *preparer) earlierRuns() []string {
	ds, _ := os.ReadDir(p.e.path("runs"))
	var out []string
	for _, d := range ds {
		if d.IsDir() && d.Name() < p.run && dateKeyRe.MatchString(d.Name()) {
			out = append(out, d.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

// runFileName is how a pointer names a run file: its path under data/ when found.
func (p *preparer) runFileName(glob string, prev bool) string {
	if f := p.runFile(glob, prev); f.name != "" {
		name, _, _ := strings.Cut(f.name, " (joined")
		return name
	}
	return "runs/" + p.run + "/" + glob
}

func (p *preparer) section(it WatchItem, bl prepBlock) string {
	f := p.runFile(bl.File, bl.Prev)
	where := "this run's " + bl.File
	if bl.Prev {
		where = "the newest earlier run's " + bl.File
	}
	if f.name == "" {
		return fmt.Sprintf("### %s, %s\n\n- %s: %s is not written (no file, no batch files)\n\n", where, it.Ticker, unavailable, where)
	}
	ptr := p.runFileName(bl.File, bl.Prev)
	head := fmt.Sprintf("### %s, section %s (pb run section %s %s)", f.name, it.Ticker, ptr, it.Ticker)
	sec, err := pickSections(f.md, f.name, []string{it.Ticker}, false, nil)
	if err != nil {
		return fmt.Sprintf("%s\n\n- %s: %s has no \"## %s\" section\n\n", head, unavailable, f.name, it.Ticker)
	}
	if bl.Sub != "" {
		sub, err := pickSections(sec, f.name, nil, false, []string{bl.Sub})
		if err != nil {
			return fmt.Sprintf("%s\n\n- %s: the %s section of %s has no \"%s…\" block\n\n", head, unavailable, it.Ticker, f.name, bl.Sub)
		}
		head = fmt.Sprintf("### %s, section %s, its \"%s…\" block (pb run section %s %s)", f.name, it.Ticker, bl.Sub, ptr, it.Ticker)
		sec = sub
	}
	sec = strings.TrimSpace(sec)
	// The section's own "## T" heading goes, so the prepared file keeps one heading per name.
	if first, rest, ok := strings.Cut(sec, "\n"); ok && strings.HasPrefix(first, "## ") {
		sec = strings.TrimSpace(rest)
	}
	if n := len([]rune(sec)); n > prepSectionCap {
		p.cuts++
		sec = string([]rune(sec)[:prepSectionCap]) + fmt.Sprintf(" …[cut at %d of %d characters; the rest: `./pb run section %s %s`]", prepSectionCap, n, ptr, it.Ticker)
	}
	return head + "\n\n" + quoteBlock(sec) + "\n"
}

// quoteBlock sets a quoted run-file text apart, so its headings never read as the prepared file's.
func quoteBlock(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight("> "+l, " ")
	}
	return strings.Join(lines, "\n") + "\n"
}

// notes is the name's part of screen_notes.md: its section, else the table rows naming it.
func (p *preparer) notes(it WatchItem, glob string) string {
	f := p.runFile(glob, false)
	head := "### runs/" + p.run + "/" + glob + ", rows for " + it.Ticker
	if f.name == "" {
		return fmt.Sprintf("%s\n\n- %s: no %s in this run\n\n", head, unavailable, glob)
	}
	if sec, err := pickSections(f.md, f.name, []string{it.Ticker}, false, nil); err == nil {
		return head + "\n\n" + quoteBlock(strings.TrimSpace(sec)) + "\n"
	}
	var rows []string
	for _, l := range strings.Split(f.md, "\n") {
		t := strings.TrimSpace(l)
		if !strings.HasPrefix(t, "|") {
			continue
		}
		for _, c := range tableCells(t) {
			if strings.EqualFold(strings.Trim(c, "*` "), it.Ticker) {
				rows = append(rows, t)
				break
			}
		}
	}
	if len(rows) == 0 {
		return fmt.Sprintf("%s\n\n- %s: %s names %s in no section or table row\n\n", head, unavailable, f.name, it.Ticker)
	}
	return head + "\n\n" + strings.Join(rows, "\n") + "\n\n"
}

func (p *preparer) shared(s prepShared) string {
	switch s.Kind {
	case "strategy":
		return p.strategy(s.Keys)
	case "fields":
		return p.fields(s.File, s.Fields, "./pb get "+s.File)
	case "summary":
		f := p.runFile(s.File, false)
		what, sel := "## Summary", "--summary"
		if s.Heading != "" {
			what, sel = "the \""+s.Heading+"…\" heading", "--heading "+s.Heading
		}
		if f.name == "" {
			return fmt.Sprintf("### This run's %s, %s\n\n- %s: this run's %s is not written (no file, no batch files)\n\n", s.File, what, unavailable, s.File)
		}
		ptr := p.runFileName(s.File, false)
		head := fmt.Sprintf("### %s, %s (pb run section %s %s)", f.name, what, ptr, sel)
		var sec string
		var err error
		if s.Heading != "" {
			sec, err = pickSections(f.md, f.name, nil, false, []string{s.Heading})
		} else {
			sec, err = pickSections(f.md, f.name, nil, true, nil)
		}
		if err != nil {
			return fmt.Sprintf("%s\n\n- %s: %s has no %s\n\n", head, unavailable, f.name, what)
		}
		sec = strings.TrimSpace(sec)
		if n := len([]rune(sec)); n > 2*prepSectionCap {
			p.cuts++
			sec = string([]rune(sec)[:2*prepSectionCap]) + fmt.Sprintf(" …[cut at %d of %d characters; the rest: `./pb run section %s %s`]", 2*prepSectionCap, n, ptr, sel)
		}
		return head + "\n\n" + quoteBlock(sec) + "\n"
	}
	return ""
}

// strategy prints the strategy keys the agent applies (all of them when keys is nil), each unset
// one as "not set in your strategy".
func (p *preparer) strategy(keys []string) string {
	st := pack.Active().Strategy
	var b strings.Builder
	b.WriteString("### Strategy (pb packs --brief: strategy, strategy_unset; " + pack.StrategyFile + ")\n\n")
	y, _ := docfmt.MarshalYAML(st)
	var m map[string]any
	_ = yaml.Unmarshal(y, &m)
	unset := st.Unset()
	if keys == nil {
		if len(m) > 0 {
			b.WriteString("```yaml\n" + string(y) + "```\n")
		}
		if len(unset) > 0 {
			fmt.Fprintf(&b, "- Not set in your strategy (rules skipped): %s\n", strings.Join(unset, ", "))
		}
		return b.String() + "\n"
	}
	doc := &yaml.Node{Kind: yaml.MappingNode}
	var not []string
	for _, k := range keys {
		v, ok := m[k]
		if !ok || slices.Contains(unset, k) {
			not = append(not, k)
			continue
		}
		var n yaml.Node
		if n.Encode(v) == nil {
			doc.Content = append(doc.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &n)
		}
	}
	if len(doc.Content) > 0 {
		if out, err := docfmt.MarshalYAML(doc); err == nil {
			b.WriteString("```yaml\n" + string(out) + "```\n")
		}
	}
	if len(not) > 0 {
		fmt.Fprintf(&b, "- Not set in your strategy: %s\n", strings.Join(not, ", "))
	}
	return b.String() + "\n"
}
