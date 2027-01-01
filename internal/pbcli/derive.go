package pbcli

// derive.go - pb derive: the profile's rules over the fetched files, into derived.yaml.

import (
	"cmp"
	"fmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/dossier"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/divscore"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/stock/returns"
)

// Derived is data/stocks/<T>/derived.yaml: what the rules say about one name, with the
// figures every name shows.
type Derived struct {
	AsOf             string `yaml:"as_of" json:"as_of"`
	Ticker           string `yaml:"ticker" json:"ticker"`
	ISIN             string `yaml:"isin,omitempty" json:"isin,omitempty"`
	Name             string `yaml:"name" json:"name"`
	Sector           string `yaml:"sector,omitempty" json:"sector,omitempty"`
	Industry         string `yaml:"industry,omitempty" json:"industry,omitempty"`
	Country          string `yaml:"country" json:"country"`
	DividendCurrency string `yaml:"dividend_currency,omitempty" json:"dividend_currency,omitempty"`
	// The currency the company declares, and why dividend_currency (what the broker credits) differs.
	DividendCurrencyDeclared string   `yaml:"dividend_currency_declared,omitempty" json:"dividend_currency_declared,omitempty"`
	DividendCurrencyBasis    string   `yaml:"dividend_currency_basis,omitempty" json:"dividend_currency_basis,omitempty"`
	Price                    *float64 `yaml:"price,omitempty" json:"price,omitempty"`
	PriceCurrency            string   `yaml:"price_currency,omitempty" json:"price_currency,omitempty"`
	// PriceAsOf is financial_data.yaml's price date; StalePrice is set when broker.yaml is newer by
	// more than a week (derive_fresh.go).
	PriceAsOf     string      `yaml:"price_as_of,omitempty" json:"price_as_of,omitempty"`
	StalePrice    *StalePrice `yaml:"stale_price,omitempty" json:"stale_price,omitempty"`
	MarketCapUSDm *float64    `yaml:"market_cap_usd_m,omitempty" json:"market_cap_usd_m,omitempty"`
	YieldPct      *float64    `yaml:"yield_pct,omitempty" json:"yield_pct,omitempty"`
	// YieldFXNote and YieldFXSource cite the conversion and the dated rates when the dividend and the
	// price are in different currencies.
	YieldFXNote   string `yaml:"yield_fx_note,omitempty" json:"yield_fx_note,omitempty"`
	YieldFXSource string `yaml:"yield_fx_source,omitempty" json:"yield_fx_source,omitempty"`
	// YieldCurrencyNote says that the amounts behind the yield may not be in the currency the company
	// declares in; TTMDividendUsed and UpcomingDividends are in derive_priceday.go.
	YieldCurrencyNote string              `yaml:"yield_currency_note,omitempty" json:"yield_currency_note,omitempty"`
	TTMDividendUsed   *TTMDividend        `yaml:"ttm_dividend_used,omitempty" json:"ttm_dividend_used,omitempty"`
	UpcomingDividends []UpcomingDividend  `yaml:"upcoming_dividends,omitempty" json:"upcoming_dividends,omitempty"`
	DividendGrowth    map[string]*float64 `yaml:"dividend_growth_pct" json:"dividend_growth_pct"`
	PayoutPct         *float64            `yaml:"payout_pct,omitempty" json:"payout_pct,omitempty"`
	// PayoutNote explains an absent or corrected payout: "n/a (loss)", a one-off loss quarter.
	PayoutNote   string              `yaml:"payout_note,omitempty" json:"payout_note,omitempty"`
	FCFPayoutPct *float64            `yaml:"fcf_payout_pct,omitempty" json:"fcf_payout_pct,omitempty"`
	OCFPayoutPct *float64            `yaml:"ocf_payout_pct,omitempty" json:"ocf_payout_pct,omitempty"`
	FFOPayoutPct *float64            `yaml:"ffo_payout_pct,omitempty" json:"ffo_payout_pct,omitempty"`
	DebtToFCF    *float64            `yaml:"debt_to_fcf,omitempty" json:"debt_to_fcf,omitempty"`
	PE           *float64            `yaml:"pe,omitempty" json:"pe,omitempty"`
	PEGY         *float64            `yaml:"pegy,omitempty" json:"pegy,omitempty"`
	PriceCAGR    map[string]*float64 `yaml:"price_cagr_pct" json:"price_cagr_pct"`
	// TotalReturn reinvests dividends gross of withholding (pb ep returns); NA says why a figure is absent.
	TotalReturn    map[string]*float64 `yaml:"total_return_pct,omitempty" json:"total_return_pct,omitempty"`
	NA             map[string]string   `yaml:"n_a,omitempty" json:"n_a,omitempty"`
	ReturnsAsOf    string              `yaml:"returns_as_of,omitempty" json:"returns_as_of,omitempty"`
	DividendSafety *divscore.Score     `yaml:"dividend_safety,omitempty" json:"dividend_safety,omitempty"`
	// SpecialDividends flags relatively large special payments (pb ep returns' 5 years, else the dossier's 3).
	SpecialDividends *returns.Special `yaml:"special_dividends,omitempty" json:"special_dividends,omitempty"`
	Streaks          map[string]int   `yaml:"streak_years" json:"streak_years"`
	// StreakAtLeast names the streaks the ledger cannot close ("at least N"), with the reason.
	StreakAtLeast   map[string]string `yaml:"streak_at_least,omitempty" json:"streak_at_least,omitempty"`
	HumanView       *HumanViewSummary `yaml:"human_view,omitempty" json:"human_view,omitempty"`
	BrokerConsensus *TargetSummary    `yaml:"broker_consensus,omitempty" json:"broker_consensus,omitempty"`
	Rules           rules.Verdict     `yaml:"rules" json:"rules"`
	// TotalReturnFlags are R1b and R3: a "flag" needs a stated reason to hold, not an exclusion.
	TotalReturnFlags []rules.Check `yaml:"total_return_flags,omitempty" json:"total_return_flags,omitempty"`
	DataGaps         []string      `yaml:"data_gaps,omitempty" json:"data_gaps,omitempty"`
	// YoCPath is the name's own net yield on cost, years 1-10, on the dividend growth pb projects
	// (the strategy's haircut and cap): no reinvestment and no new money, so the scenario analyst
	// cites it as the base path instead of compounding by hand.
	YoCPath *NameYoCPath `yaml:"yoc_path,omitempty" json:"yoc_path,omitempty"`
	// MaxDrawdownPct is returns.yaml's worst month-end peak-to-trough fall (negative, percent).
	MaxDrawdownPct *float64 `yaml:"max_drawdown_pct,omitempty" json:"max_drawdown_pct,omitempty"`
	// MaxDrawdownFrom and MaxDrawdownTo are the peak and trough months; MaxDrawdownSource the series
	// it was read from (returns.yaml, else financial_data.yaml price.monthly_closes, else broker.yaml).
	MaxDrawdownFrom   string `yaml:"max_drawdown_from,omitempty" json:"max_drawdown_from,omitempty"`
	MaxDrawdownTo     string `yaml:"max_drawdown_to,omitempty" json:"max_drawdown_to,omitempty"`
	MaxDrawdownSource string `yaml:"max_drawdown_source,omitempty" json:"max_drawdown_source,omitempty"`
	// TTMUsed is the trailing-twelve-month block after pb repair, present only when a repair changed
	// it (data_gaps says which); it replaces financial_data.yaml's ttm.statements for this name.
	TTMUsed *eulerpool.Statements `yaml:"ttm_used,omitempty" json:"ttm_used,omitempty"`
	// Coverage grades the data behind the name (fixed definitions, pb derive --help); a C caps the
	// chair's conviction at Low.
	Coverage *Coverage `yaml:"coverage,omitempty" json:"coverage,omitempty"`
	// VetoesHit are the strategy's veto flags this name trips: absent when veto is unset, [] when set
	// and none trips. VetoesUnchecked are the flags the data could not settle.
	VetoesHit       *[]VetoHit      `yaml:"vetoes_hit,omitempty" json:"vetoes_hit,omitempty"`
	VetoesUnchecked []VetoUnchecked `yaml:"vetoes_unchecked,omitempty" json:"vetoes_unchecked,omitempty"`
	// Sources names where each merged field came from (a connector, the SEC or Eulerpool), when a
	// source besides financial_data.yaml exists for the name.
	Sources map[string]dossier.Origin `yaml:"sources,omitempty" json:"sources,omitempty"`
}

// HumanViewSummary is human_view.yaml's headline, with the price against fair value.
type HumanViewSummary struct {
	Moat             string   `yaml:"moat,omitempty" json:"moat,omitempty"`
	MoatTrend        string   `yaml:"moat_trend,omitempty" json:"moat_trend,omitempty"`
	FairValue        float64  `yaml:"fair_value,omitempty" json:"fair_value,omitempty"`
	Currency         string   `yaml:"currency,omitempty" json:"currency,omitempty"`
	PriceToFairValue *float64 `yaml:"price_to_fair_value,omitempty" json:"price_to_fair_value,omitempty"`
	// FXNote cites the rates when the price and the fair value are in different currencies.
	FXNote      string `yaml:"fx_note,omitempty" json:"fx_note,omitempty"`
	Uncertainty string `yaml:"uncertainty,omitempty" json:"uncertainty,omitempty"`
	// FairValueCurrency repeats Currency, normalised; FairValueInPriceCurrency is the fair value the
	// P/FV divides by, and FXSource the macro.yaml rates and dates it was converted at.
	FairValueCurrency        string   `yaml:"fair_value_currency,omitempty" json:"fair_value_currency,omitempty"`
	FairValueInPriceCurrency *float64 `yaml:"fair_value_in_price_currency,omitempty" json:"fair_value_in_price_currency,omitempty"`
	FXSource                 string   `yaml:"fx_source,omitempty" json:"fx_source,omitempty"`
	// FairValueAsOf dates the fair value (fair_value_as_of, else report_date, else a newer note's
	// date), FairValueAgeDays its age today, FairValueSource the field it came from.
	FairValueAsOf    string `yaml:"fair_value_as_of,omitempty" json:"fair_value_as_of,omitempty"`
	FairValueAgeDays *int   `yaml:"fair_value_age_days,omitempty" json:"fair_value_age_days,omitempty"`
	FairValueSource  string `yaml:"fair_value_source,omitempty" json:"fair_value_source,omitempty"`
	// FairValueHistory keeps the older fair value a newer dated note replaced.
	FairValueHistory []FairValuePoint `yaml:"fair_value_history,omitempty" json:"fair_value_history,omitempty"`
}

// TargetSummary is the broker's analyst consensus (broker.yaml: company): a secondary human view,
// never a fair value. Every field is absent when the broker does not state it.
type TargetSummary struct {
	TargetMean float64 `yaml:"target_mean,omitempty" json:"target_mean,omitempty"`
	Analysts   int     `yaml:"analysts,omitempty" json:"analysts,omitempty"`
	RatingMean float64 `yaml:"rating_mean,omitempty" json:"rating_mean,omitempty"`
	RatingDate string  `yaml:"rating_date,omitempty" json:"rating_date,omitempty"`
	// Buy, Hold and Sell are the broker's analyst counts on RatingsAsOf (company.rating_counts);
	// pointers, since 0 is a real count.
	Buy         *int   `yaml:"buy,omitempty" json:"buy,omitempty"`
	Hold        *int   `yaml:"hold,omitempty" json:"hold,omitempty"`
	Sell        *int   `yaml:"sell,omitempty" json:"sell,omitempty"`
	RatingsAsOf string `yaml:"ratings_as_of,omitempty" json:"ratings_as_of,omitempty"`
	// BuyShareChangePP is the buy share of all ratings now less a year ago (rating_counts_year_ago,
	// dated YearAgoAsOf), in percentage points: the consensus's drift, not a valuation.
	BuyShareChangePP *float64 `yaml:"buy_share_change_pp,omitempty" json:"buy_share_change_pp,omitempty"`
	YearAgoAsOf      string   `yaml:"year_ago_as_of,omitempty" json:"year_ago_as_of,omitempty"`
	// EPSNextEstimate is the broker's EPS estimate for the first fiscal year not yet reported
	// (EPSNextFiscalYear): the street's figure, to cross-check a base case, never the case itself.
	EPSNextEstimate   *float64 `yaml:"eps_next_estimate,omitempty" json:"eps_next_estimate,omitempty"`
	EPSNextFiscalYear int      `yaml:"eps_next_fiscal_year,omitempty" json:"eps_next_fiscal_year,omitempty"`
	// EPSBeatsLast4Y counts the last (up to four) reported fiscal years whose actual EPS met or beat
	// the estimate; EPSYearsCompared says how many years it looked at.
	EPSBeatsLast4Y   *int `yaml:"eps_beats_last_4y,omitempty" json:"eps_beats_last_4y,omitempty"`
	EPSYearsCompared int  `yaml:"eps_years_compared,omitempty" json:"eps_years_compared,omitempty"`
}

// brokerConsensus summarises the broker's company page; only what it states is carried.
func brokerConsensus(co *broker.Company) *TargetSummary {
	s := &TargetSummary{TargetMean: co.TargetMean, Analysts: co.TargetAnalysts, RatingMean: co.RatingMean, RatingDate: co.RatingDate}
	if rc := co.RatingCounts; rc != nil {
		s.Buy, s.Hold, s.Sell, s.RatingsAsOf = &rc.Buy, &rc.Hold, &rc.Sell, rc.Date
		if ya := co.RatingCountsYearAgo; ya != nil {
			now, then := buyShare(*rc), buyShare(*ya)
			if now != nil && then != nil {
				s.BuyShareChangePP, s.YearAgoAsOf = rounded(*now-*then, 1), ya.Date
			}
		}
	}
	var fy []broker.EPSPeriod
	for _, p := range co.EPS {
		if strings.EqualFold(p.Period, "FY") {
			fy = append(fy, p)
		}
	}
	var reported []broker.EPSPeriod
	for _, p := range fy {
		switch {
		case p.Actual != nil && p.Estimate != nil:
			reported = append(reported, p)
		case p.Actual == nil && p.Estimate != nil && s.EPSNextEstimate == nil:
			s.EPSNextEstimate, s.EPSNextFiscalYear = p.Estimate, p.FiscalYear
		}
	}
	if len(reported) > 4 {
		reported = reported[len(reported)-4:]
	}
	if len(reported) > 0 {
		beats := 0
		for _, p := range reported {
			if *p.Actual >= *p.Estimate {
				beats++
			}
		}
		s.EPSBeatsLast4Y, s.EPSYearsCompared = &beats, len(reported)
	}
	return s
}

// buyShare is buys as a percentage of all ratings; nil with no ratings.
func buyShare(rc broker.RatingCounts) *float64 {
	n := rc.Buy + rc.Hold + rc.Sell
	if n <= 0 {
		return nil
	}
	v := float64(rc.Buy) / float64(n) * 100
	return &v
}

func deriveCmd(e *env) *cobra.Command {
	var watch bool
	c := &cobra.Command{
		Use:   "derive <TICKER ...> | --watchlist",
		Short: "Apply the profile's rules: group, safe-dividend checks, withholding, net yield, cap band",
		Long: `Reads data/stocks/<T>/financial_data.yaml (required; pb ep fetch) plus, where present,
broker.yaml, human_view.yaml, edgar.yaml and data/macro.yaml (FX for the USD market cap), and writes
data/stocks/<T>/derived.yaml. No network.

Rules: YOUR strategy (data/profile/strategy.yaml; ./pb packs prints it). Each limit is a strategy key;
an unset key skips its rule ("skipped", saying which key), never a default:
  groups   GOAT yield >= group_yield_pct and growth >= goat_growth_pct; Yielder yield >= group_yield_pct;
           Grower growth >= grower_growth_pct; Stable Grower stable_grower_years of increases; Stable
           Payer stable_payer_years with no cut; Growth no dividend or yield < low_yield_pct. Growth is
           the 5y dividend CAGR (3y when no 5y). large_cap_only_groups lists the groups a mid or small
           cap cannot join.
  flags    total return (a flag needs a reason to hold, never an exclusion): a yield >= high_yield_flag_pct
           needs a 10y price CAGR >= high_yield_min_price_cagr_pct; net yield + 5y dividend CAGR >=
           min_yield_plus_growth_pct; missing data "needs_look".
  safety   no negative dividend growth over 1, 3 or 5 years (always checked); payout < max_payout_pct
           (REIT < max_reit_payout_pct of FFO, else OCF); Debt/FCF < max_debt_to_fcf except large and
           mega caps; cover >= min_cover (FCF; OCF for REITs); banks, insurers and BDCs skip cover and
           Debt/FCF. Missing data is "needs_look", never a pass or a fail.
  tax      the withholding the country and broker packs state (pb packs); tiers S/A/B/C are labels.
  caps     mega >=$200B, large $10–200B, mid $2–10B, small <$2B (standard bands).
  coverage derived.yaml coverage {grade, reasons}, fixed data-quality definitions (not strategy keys):
           A = human_view.yaml covered with fair_value_as_of within 12 months, at least 5 annual years in
           financial_data.yaml, and no data_gaps touching the statements or dividends; B = one of those
           fails; C = two or more fail, or no human_view.yaml. reasons names each failed criterion.
  vetoes   strategy key veto: [flags] from a closed set (an unknown flag is an error):
           edgar_red_flag_12m (a red-flag 8-K item in edgar.yaml, filed in the last 12 months),
           late_filing (edgar.yaml late, or an NT filing in the last 12 months), dividend_cut_12m (a
           payment of the last 12 months below the one a year earlier, or none since; possible_artifact
           when the year-ago payment was a special or the ledger's currency differs), safe_dividend_fail
           (rules.safe_dividend fail), moat_none (the human view's moat is None), negative_fcf_3y (FCF
           below zero in each of the last three fiscal years). Hits go to vetoes_hit ([] when none),
           flags the data cannot settle to vetoes_unchecked. Unset key: no vetoes_hit.
Also written (each names its source; a missing input is a data_gaps line or an n_a reason):
  fair value  human_view.fair_value, fair_value_currency, fair_value_as_of and fair_value_age_days; a
           dated commentary note newer than fair_value that states one (its fair_value field, else one
           figure read from its text) replaces it, the older kept under fair_value_history; P/FV divides
           the price by fair_value_in_price_currency, converted at data/macro.yaml's rates (fx_source).
  yield    the trailing dividend over the price, in one currency: a ledger in another currency than the
           price (a euro dividend, a dollar price) is converted at data/macro.yaml's rates (yield_fx_note,
           yield_fx_source); without a rate there is no yield (n_a.yield_pct) and no PEGY. The ledger's
           currency is financial_data.yaml's, unless broker.yaml dividend_payments or edgar_facts.yaml
           states the same amounts in another one (a data_gaps line). The trailing year ends at the
           price's day: a dividend that goes ex later is under upcoming_dividends (declared, estimated or
           "not stated") and counts in no yield, streak or growth rate; ttm_dividend_used is written when
           that, or the currency the company declares in, makes the sum another one than the file's;
           yield_currency_note says what the yield rests on where the two currencies may differ.
  freshness price_as_of; stale_price (both dates, the broker's price) when broker.yaml is more than 7 days
           newer than financial_data.yaml's price.
  drawdown max_drawdown_pct with max_drawdown_from/to (peak and trough months): returns.yaml, else
           financial_data.yaml price.monthly_closes, else broker.yaml price_history.
  quality  data_gaps lines "data quality: …": share counts jumping by a split factor, a one-off dividend
           year at either end of a growth rate, revenue or assets ×3 (debt ×2) in a year, payout_pct
           against the per-share payout, dividend_currency following broker.yaml's declared currency,
           and ratios (roic, roe, roa) or a quarter's revenue, op_income or net_income that another stock
           states to the last digit. The cross-name check compares each derived name with the other
           names of the call and every stock in data/watchlist.yaml (pb derive --watchlist flags both
           sides; one name alone is compared, but only its own file is rewritten).
Examples:
  pb derive KO PEP
  pb derive --watchlist --md`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ts, err := e.targets(args, watch, kindStock)
			if err != nil {
				return err
			}
			fx := e.fxTable()
			var out []Derived
			var errs []string
			for _, t := range ts {
				d, err := e.derive(t, fx)
				if err != nil {
					errs = append(errs, t.Ticker+": "+err.Error())
					continue
				}
				out = append(out, d)
			}
			e.crossNameChecks(out)
			for _, d := range out {
				if _, err := e.writeYAML(d, "stocks", d.Ticker, "derived.yaml"); err != nil {
					return err
				}
			}
			if e.md {
				return e.deriveMD(out, errs)
			}
			return e.printJSON(map[string]any{"derived": out, "errors": errs})
		},
	}
	c.Flags().BoolVar(&watch, "watchlist", false, "every stock in data/watchlist.yaml")
	return c
}

func (e *env) derive(t target, fx fxTable) (Derived, error) {
	var d eulerpool.Dossier
	ok, err := e.readYAML(&d, "stocks", t.Ticker, "financial_data.yaml")
	if err != nil {
		return Derived{}, err
	}
	if !ok {
		return Derived{}, fmt.Errorf("no financial_data.yaml: run pb ep fetch %s", t.Ticker)
	}
	var ly broker.Stock
	lyOK, _ := e.readYAML(&ly, "stocks", t.Ticker, broker.File)
	var repairs []string
	lyPayout := 0.0
	if lyOK && ly.Company != nil {
		lyPayout = ly.Company.PayoutRatioPct
	}
	// What the ledger holds past the price's day is upcoming, before anything sums it.
	dayNote := d.ToPriceDay()
	// The ledger in its own currency first: every check below sets it against the price or the statements.
	if n := e.settleLedger(t.Ticker, &d, fx); n != "" {
		repairs = append(repairs, n)
	}
	if n := unsplitLedger(&d, lyPayout); n != "" {
		repairs = append(repairs, n)
	}
	// Specials out of the growth and the streaks (on the ledger as repaired above, so an unadjusted
	// split cannot pass for a special).
	if d.Dividends != nil {
		if sp := returns.Specials(ledgerInput(d.Dividends), e.now().UTC()); sp != nil {
			if n := eulerpool.DropSpecials(&d, sp.ExDates); n != "" {
				repairs = append(repairs, n)
			}
		}
	}
	before := d.TTM
	if before != nil {
		c := *before
		before = &c
	}
	repairs = append(repairs, eulerpool.Repair(&d)...)
	d.DataGaps = append(slices.Clone(d.DataGaps), repairs...)
	out := Derived{AsOf: e.today(), Ticker: t.Ticker, ISIN: d.ISIN, Name: d.Identity.Name, Sector: d.Identity.Sector,
		Industry: d.Identity.Industry, Country: strings.ToUpper(d.Identity.Country), Price: d.Price.Current,
		PriceCurrency: d.PriceCurrency, PE: d.Ratios.PE, PEGY: d.Ratios.PEGY, PayoutPct: d.Ratios.PayoutRatio,
		FCFPayoutPct: d.Ratios.FCFPayoutRatio, OCFPayoutPct: d.Ratios.OCFPayoutRatio, DebtToFCF: d.Ratios.DebtToFCF,
		PriceCAGR:      map[string]*float64{"1y": d.Price.CAGR1y, "5y": d.Price.CAGR5y, "10y": d.Price.CAGR10y},
		DividendGrowth: map[string]*float64{}, Streaks: map[string]int{}, DataGaps: d.DataGaps}
	// The repaired TTM, for the analysts who would otherwise read financial_data.yaml's raw block.
	if d.TTM != nil && before != nil && !sameStatements(d.TTM.Statements, before.Statements) {
		st := d.TTM.Statements
		out.TTMUsed = &st
	}
	// An ADR's dossier names the US listing's country; the watchlist (from the screener) names the issuer's.
	if it := t.Item; it != nil && strings.HasPrefix(strings.ToUpper(d.ISIN), "US") && len(it.Country) == 2 && !strings.EqualFold(it.Country, out.Country) && !strings.EqualFold(it.Country, "US") {
		out.DataGaps = append(out.DataGaps, fmt.Sprintf("pb derive: US-numbered line of a %s company (ADR): country and withholding follow the issuer, not the listing's %s", strings.ToUpper(it.Country), out.Country))
		out.Country = strings.ToUpper(it.Country)
	}
	in := rules.Input{Ticker: t.Ticker, ISIN: d.ISIN, Country: out.Country, Sector: d.Identity.Sector, Industry: d.Identity.Industry,
		PayoutPct: d.Ratios.PayoutRatio, FCFPayoutPct: d.Ratios.FCFPayoutRatio, OCFPayoutPct: d.Ratios.OCFPayoutRatio,
		DebtToFCF: d.Ratios.DebtToFCF, YieldPct: d.Ratios.DividendYield}
	if loss, note := earningsLoss(d); loss {
		in.EarningsLoss, in.EarningsNote = true, note
		out.PayoutPct, in.PayoutPct = nil, nil
		out.PayoutNote = rules.PayoutLoss + ": trailing-twelve-month earnings at or below zero; safety is judged on the cash-flow payout"
		if note != "" {
			out.PayoutNote += "; " + note
		}
	}
	e.ledgerYield(&out, d, fx)
	out.YieldCurrencyNote = e.declaredNote(t.Ticker, d)
	priceDayBlocks(&out, d, dayNote)
	if h := d.Dividends; h != nil {
		out.DividendCurrency = normCcy(h.Currency)
		if h.Yield != nil {
			in.YieldPct = h.Yield
		}
		in.Growth1y, in.Growth3y, in.Growth5y, in.Growth10y = h.CAGR1y, h.CAGR3y, h.CAGR5y, h.CAGR10y
		in.PaymentYears, in.NoCutYears, in.IncreaseYears = h.PaymentYears, h.NoCutYears, h.IncreaseStreakYears
		in.HasDividendHistory = true
		out.Streaks = map[string]int{"payment": h.PaymentYears, "no_cut": h.NoCutYears, "increase": h.IncreaseStreakYears}
		if fl := eulerpool.StreakFloors(h); fl != nil {
			out.StreakAtLeast = fl
			in.NoCutAtLeast, in.IncreaseAtLeast = fl["no_cut"] != "", fl["increase"] != ""
			for _, k := range []string{"payment", "no_cut", "increase"} {
				if fl[k] != "" {
					out.DataGaps = append(out.DataGaps, fmt.Sprintf("pb derive: the %s streak of %d years %s: read it as at least %d", strings.ReplaceAll(k, "_", "-"), out.Streaks[k], fl[k], out.Streaks[k]))
				}
			}
		}
	}
	if d.Dividends == nil {
		if y, g, note := cashDividend(d); y != nil {
			in.YieldPct, in.HasDividendHistory = y, true
			in.Growth1y, in.Growth3y, in.Growth5y = g["1y"], g["3y"], g["5y"]
			out.DividendCurrency = normCcy(cmp.Or(d.PriceCurrency, d.Currency))
			out.DataGaps = append(out.DataGaps, note)
		}
	}
	out.DividendGrowth = map[string]*float64{"1y": in.Growth1y, "3y": in.Growth3y, "5y": in.Growth5y, "10y": in.Growth10y}
	out.YieldPct = in.YieldPct
	if d.Price.MarketCap != nil {
		if v, ok := fx.toUSD(*d.Price.MarketCap, normCcy(d.Currency)); ok {
			out.MarketCapUSDm = rounded(v, 0)
			in.MarketCapUSDm = out.MarketCapUSDm
		} else {
			out.DataGaps = append(out.DataGaps, "pb derive: no FX rate for "+d.Currency+" in data/macro.yaml, so no USD market cap or cap band (run pb ep macro)")
		}
	}
	var ed EdgarDoc
	var edp *EdgarDoc
	if ok, err := e.readYAML(&ed, "stocks", t.Ticker, "edgar.yaml"); err != nil {
		out.DataGaps = append(out.DataGaps, "pb derive: "+brokenNote("edgar.yaml", err)[0])
	} else if ok {
		out.FFOPayoutPct = ffoPayout(d, ed)
		in.FFOPayoutPct = out.FFOPayoutPct
		edp = &ed
	}
	var hv HumanView
	var hvp *HumanView
	if ok, err := e.readYAML(&hv, "stocks", t.Ticker, "human_view.yaml"); err != nil {
		out.DataGaps = append(out.DataGaps, "pb derive: "+brokenNote("human_view.yaml", err)[0])
	} else if ok {
		hvp = &hv
	}
	if hvp != nil && hv.IsCovered() {
		out.HumanView = e.humanViewSummary(&out, d, hv, fx)
	}
	if lyOK && ly.Company != nil {
		co := ly.Company
		out.BrokerConsensus = brokerConsensus(co)
		if out.DividendCurrency == "" {
			out.DividendCurrency = normCcy(ly.Instrument.Currency)
		}
	}
	if lyOK {
		declaredDividendCurrency(&out, ly)
		if n := specialMarks(d.Dividends, ly.DividendPayments); n != "" {
			out.DataGaps = append(out.DataGaps, n)
		}
	}
	e.creditedCurrency(&out, t, ly)
	e.mergeDerive(t, &d, &out, &in)
	out.Rules = rules.Evaluate(in)
	e.deriveReturns(&out, t.Ticker, d.ClosesApart())
	e.deriveDrawdown(&out, d, ly, lyOK)
	deriveFreshness(&out, d, ly, lyOK)
	// No yield and no dividend history is no dividend (as for the n_a reasons), so R1b/R3 do not apply.
	trYield := out.YieldPct
	if trYield == nil && !in.HasDividendHistory {
		trYield = new(float64)
	}
	out.TotalReturnFlags = rules.TotalReturnFlags(trYield, out.Rules.NetYieldPct, out.PriceCAGR["10y"], out.DividendGrowth["5y"])
	out.YoCPath = nameYoCPath(out.Rules.NetYieldPct, out.DividendGrowth)
	if out.SpecialDividends == nil && d.Dividends != nil {
		out.SpecialDividends = returns.Specials(ledgerInput(d.Dividends), e.now().UTC())
	}
	sc := divscore.Compute(scoreInput(d, out, edp, e.benchCloses(), e.now().UTC()))
	out.DividendSafety = &sc
	e.chairChecks(&out, d, hvp, edp)
	out.DataGaps = append(out.DataGaps, dataQuality(d, out)...)
	return out, nil
}

// deriveReturns adds pb ep returns' total return, and its price CAGRs where the dossier has none or has
// them in another currency than its price (apart); without returns.yaml the total return is "not fetched".
func (e *env) deriveReturns(out *Derived, ticker string, apart bool) {
	var f returns.Figures
	ok, _ := e.readYAML(&f, "stocks", ticker, "returns.yaml")
	if out.NA == nil {
		out.NA = map[string]string{}
	}
	if ok {
		out.MaxDrawdownPct = f.MaxDrawdownPct
	}
	var taken []string
	for _, y := range returns.Horizons {
		k := returns.Key(y)
		if ok && (out.PriceCAGR[k] == nil || apart) && f.PriceCAGR[k] != nil {
			out.PriceCAGR[k] = f.PriceCAGR[k]
			taken = append(taken, k)
		}
		if out.PriceCAGR[k] == nil {
			out.NA["price_cagr_pct."+k] = cmp.Or(f.NA["price_cagr_pct."+k], returns.NoHistory)
		}
		if out.DividendGrowth[k] == nil {
			why := f.NA["dividend_growth_pct."+k]
			if out.NA["yield_pct"] == "" && (out.YieldPct == nil || *out.YieldPct == 0) {
				why = returns.NoDividend
			}
			out.NA["dividend_growth_pct."+k] = cmp.Or(why, returns.NoHistory)
		}
		if !ok {
			out.NA["total_return_pct."+k] = returns.NotFetched
			continue
		}
		if out.TotalReturn == nil {
			out.TotalReturn = map[string]*float64{}
		}
		if v := f.TotalReturn[k]; v != nil {
			out.TotalReturn[k] = v
		} else {
			out.NA["total_return_pct."+k] = cmp.Or(f.NA["total_return_pct."+k], returns.NoHistory)
		}
	}
	if apart && len(taken) > 0 {
		out.DataGaps = append(out.DataGaps, fmt.Sprintf("pb derive: price_cagr_pct %s is returns.yaml's (%s): the closes in financial_data.yaml are in another unit or currency than its price",
			strings.Join(taken, ", "), cmp.Or(f.Listing, "its closes alone")))
	}
	if ok {
		out.ReturnsAsOf = f.AsOf
		out.SpecialDividends = f.Specials
	}
	if len(out.NA) == 0 {
		out.NA = nil
	}
}

// cashDividend is the dividend of a name with no ledger (Eulerpool has none for some
// ADRs): cash-flow dividends paid over the shares outstanding, the TTM for the yield and fiscal years
// for the growth. Per-share figures are per listed share (the ADR), in the statements' currency.
func cashDividend(d eulerpool.Dossier) (*float64, map[string]*float64, string) {
	if d.TTM == nil || d.TTM.Statements.DividendsPaid == nil || d.Shares.Outstanding == nil || *d.Shares.Outstanding <= 0 ||
		d.Price.Current == nil || *d.Price.Current <= 0 || !strings.EqualFold(normCcy(d.Currency), normCcy(d.PriceCurrency)) {
		return nil, nil, ""
	}
	paid := math.Abs(*d.TTM.Statements.DividendsPaid)
	if paid == 0 {
		return nil, nil, ""
	}
	dps := paid / *d.Shares.Outstanding
	y := rounded(dps / *d.Price.Current * 100, 2)
	shares := map[int]float64{}
	for _, s := range d.Shares.ShareCountTrend {
		if len(s.Period) >= 4 && s.Shares > 0 {
			fy, _ := strconv.Atoi(s.Period[:4])
			shares[fy] = s.Shares
		}
	}
	perYear := map[int]float64{}
	last := 0
	for _, yr := range d.Years {
		fy := yr.FiscalYear
		if fy == 0 && len(yr.PeriodEnd) >= 4 {
			fy, _ = strconv.Atoi(yr.PeriodEnd[:4])
		}
		if yr.Statements.DividendsPaid == nil || shares[fy] <= 0 || *yr.Statements.DividendsPaid == 0 {
			continue
		}
		perYear[fy] = math.Abs(*yr.Statements.DividendsPaid) / shares[fy]
		last = max(last, fy)
	}
	g := map[string]*float64{}
	for _, n := range []int{1, 3, 5} {
		if a, b := perYear[last-n], perYear[last]; a > 0 && b > 0 {
			g[fmt.Sprintf("%dy", n)] = rounded((math.Pow(b/a, 1/float64(n))-1)*100, 2)
		}
	}
	return y, g, fmt.Sprintf("pb derive: no dividend ledger (an ADR at Eulerpool); yield %s%% is TTM cash dividends paid %s m / %s m shares = %s per share, growth from fiscal-year dividends paid per share",
		strconv.FormatFloat(*y, 'f', -1, 64), strconv.FormatFloat(round2v(paid), 'f', -1, 64), strconv.FormatFloat(*d.Shares.Outstanding, 'f', -1, 64), strconv.FormatFloat(round2v(dps), 'f', -1, 64))
}

// earningsLoss reports trailing-twelve-month earnings at or below zero (TTM net income, else a
// negative earnings payout), and whether the last four quarters show a single loss quarter among
// profitable ones: a one-off charge, not a business that has stopped earning.
func earningsLoss(d eulerpool.Dossier) (bool, string) {
	loss := false
	if d.TTM != nil && d.TTM.Statements.NetIncome != nil {
		loss = *d.TTM.Statements.NetIncome <= 0
	} else if d.Ratios.PayoutRatio != nil {
		loss = *d.Ratios.PayoutRatio < 0
	}
	if !loss {
		return false, ""
	}
	qs := distinctQuarters(d.Quarters)
	if len(qs) < 4 {
		return true, ""
	}
	qs = qs[len(qs)-4:]
	var neg []eulerpool.Period
	for _, q := range qs {
		if *q.Statements.NetIncome < 0 {
			neg = append(neg, q)
		}
	}
	if len(neg) == 1 {
		return true, fmt.Sprintf("one-off loss quarter %s (net income %s) among three profitable ones", neg[0].PeriodEnd,
			strconv.FormatFloat(*neg[0].Statements.NetIncome, 'f', -1, 64))
	}
	return true, ""
}

// distinctQuarters drops the vendor's repeated quarters (the same net income under a period end a
// few days apart) and quarters with no net income, oldest first.
func distinctQuarters(qs []eulerpool.Period) []eulerpool.Period {
	var out []eulerpool.Period
	for _, q := range qs {
		if q.Statements.NetIncome == nil {
			continue
		}
		if n := len(out); n > 0 && daysApart(out[n-1].PeriodEnd, q.PeriodEnd) <= 15 && *out[n-1].Statements.NetIncome == *q.Statements.NetIncome {
			out[n-1] = q
			continue
		}
		out = append(out, q)
	}
	return out
}

func daysApart(a, b string) int {
	ta, e1 := time.Parse("2006-01-02", a)
	tb, e2 := time.Parse("2006-01-02", b)
	if e1 != nil || e2 != nil {
		return 1 << 20
	}
	return int(math.Abs(tb.Sub(ta).Hours() / 24))
}

// ffoPayout is dividends paid over EDGAR FFO for the newest fiscal year both state.
func ffoPayout(d eulerpool.Dossier, ed EdgarDoc) *float64 {
	paid := map[int]float64{}
	for _, y := range d.Years {
		if y.Statements.DividendsPaid != nil && *y.Statements.DividendsPaid != 0 {
			fy := y.FiscalYear
			if fy == 0 && len(y.PeriodEnd) >= 4 {
				fy, _ = strconv.Atoi(y.PeriodEnd[:4])
			}
			paid[fy] = math.Abs(*y.Statements.DividendsPaid)
		}
	}
	for _, f := range ed.FFO { // newest first
		if len(f.PeriodEnd) < 4 || f.FFOm <= 0 {
			continue
		}
		fy, _ := strconv.Atoi(f.PeriodEnd[:4])
		if p, ok := paid[fy]; ok {
			return rounded(p/f.FFOm*100, 2)
		}
	}
	return nil
}

// normCcy folds a minor-unit code into its currency.
// minorUnit is what one unit of a quote currency is in its major currency: 0.01 for the quotes in
// cents (GBX/GBp pence, ZAc South African cents, ILA agorot), else 1.
func minorUnit(c string) float64 {
	switch strings.TrimSpace(c) {
	case "GBX", "GBx", "GBp", "ZAc", "ZAC", "ILA", "ILa", "GBPENCE":
		return 0.01
	}
	return 1
}

func normCcy(c string) string {
	switch c = strings.ToUpper(strings.TrimSpace(c)); c {
	case "GBX", "GBP.", "GBPENCE":
		return "GBP"
	case "ZAC":
		return "ZAR"
	case "ILA":
		return "ILS"
	}
	return c
}

func rounded(v float64, dp int) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	p := math.Pow(10, float64(dp))
	r := math.Round(v*p) / p
	return &r
}

func round2v(v float64) float64 { return math.Round(v*100) / 100 }

func (e *env) deriveMD(ds []Derived, errs []string) error {
	var rows [][]string
	for _, d := range ds {
		v := d.Rules
		tier, rate := "–", "–"
		if v.Withholding != nil {
			tier, rate = v.Withholding.Tier, strconv.FormatFloat(v.Withholding.RatePct, 'f', -1, 64)
		}
		moat, pfv := "–", "–"
		if d.HumanView != nil {
			moat = d.HumanView.Moat + " / " + d.HumanView.MoatTrend
			pfv = num(d.HumanView.PriceToFairValue, 2)
		}
		rows = append(rows, []string{d.Ticker, d.Name, d.Industry, d.Country + " " + tier + " " + rate + "%", v.CapBand, v.Group,
			num(d.YieldPct, 2), num(v.NetYieldPct, 2), num(d.DividendGrowth["1y"], 1) + " / " + num(d.DividendGrowth["3y"], 1) + " / " + num(d.DividendGrowth["5y"], 1),
			num(d.PayoutPct, 0), num(d.DebtToFCF, 1), num(d.PEGY, 2), moat, pfv, d.DividendCurrency, v.Safe, trFlagsText(d.TotalReturnFlags),
			coverageText(d.Coverage), vetoText(d)})
	}
	head := []string{"Ticker", "Name", "Industry", "Withholding", "Cap", "Group", "Yield %", "Net %", "Div g 1/3/5y %",
		"Payout %", "Debt/FCF", "PEGY", "Moat", "P/FV", "Div ccy", "Safe", "TR flags", "Coverage", "Vetoes"}
	// The Sources column only when a name has a source besides financial_data.yaml.
	if slices.ContainsFunc(ds, func(d Derived) bool { return len(d.Sources) > 0 }) {
		head = append(head, "Sources")
		for i, d := range ds {
			rows[i] = append(rows[i], sourcesCell(d.Sources))
		}
	}
	s := mdTable(head, rows)
	if len(errs) > 0 {
		s += "\nErrors:\n- " + strings.Join(errs, "\n- ") + "\n"
	}
	_, err := fmt.Fprint(e.out, s)
	return err
}

// isREIT reads the REIT flag off a stored dossier.
func (e *env) isREIT(ticker string) bool {
	var d eulerpool.Dossier
	ok, _ := e.readYAML(&d, "stocks", ticker, "financial_data.yaml")
	return ok && rules.IsREIT(d.Identity.Sector, d.Identity.Industry)
}

// fxTable is the home currency (the country pack's) per unit of each currency, from data/macro.yaml.
type fxTable map[string]float64

func (e *env) fxTable() fxTable {
	var m eulerpool.Macro
	home := pack.Home()
	t := fxTable{home: 1}
	if ok, _ := e.readYAML(&m, "macro.yaml"); !ok {
		return t
	}
	for _, r := range m.FX {
		if base, quote, ok := strings.Cut(r.Pair, "/"); ok && strings.EqualFold(quote, home) && r.Rate > 0 {
			t[strings.ToUpper(base)] = r.Rate
		}
	}
	return t
}

// toUSD converts an amount in ccy into USD through the home currency.
func (t fxTable) toUSD(v float64, ccy string) (float64, bool) {
	if ccy == "USD" {
		return v, true
	}
	from, ok1 := t[ccy]
	usd, ok2 := t["USD"]
	if !ok1 || !ok2 || usd == 0 {
		return 0, false
	}
	return v * from / usd, true
}

// priceToFairValue is the price over the human view's fair value, the fair value first converted into
// the price's currency through data/macro.yaml's rates (a CAD price and a USD fair value; a USD
// price and a GBX fair value). Without a rate it says so instead.
func (t fxTable) priceToFairValue(price float64, priceCcy string, fv float64, fvCcy string) (*float64, string, bool) {
	pc, fc := normCcy(priceCcy), normCcy(fvCcy)
	fv *= minorUnit(fvCcy)
	if fc == "" || pc == "" || fc == pc {
		return rounded(price/fv, 2), "", true
	}
	a, ok1 := t[fc]
	b, ok2 := t[pc]
	if !ok1 || !ok2 || b == 0 {
		h := pack.Home()
		return nil, fmt.Sprintf("pb derive: price in %s, fair value in %s, and no %s/%s or %s/%s rate in data/macro.yaml: no P/FV (run pb ep macro)", pc, fvCcy, fc, h, pc, h), false
	}
	conv := fv * a / b
	h := pack.Home()
	note := fmt.Sprintf("fair value %s %s = %s %s at %s/%s %s and %s/%s %s (data/macro.yaml)", strconv.FormatFloat(fv, 'f', -1, 64), fc,
		strconv.FormatFloat(round2v(conv), 'f', -1, 64), pc, fc, h, strconv.FormatFloat(a, 'f', -1, 64), pc, h, strconv.FormatFloat(b, 'f', -1, 64))
	return rounded(price/conv, 2), note, true
}

// fromHome converts an amount in the home currency into ccy (for the fee check).
func (t fxTable) fromHome(v float64, ccy string) (float64, bool) {
	r, ok := t[strings.ToUpper(ccy)]
	if !ok || r == 0 {
		return 0, false
	}
	return v / r, true
}

// trFlagsText names the total-return flags that are raised or need a look ("–" when none).
func trFlagsText(cs []rules.Check) string {
	var out []string
	for _, c := range cs {
		switch c.Status {
		case rules.Flagged:
			out = append(out, c.Name)
		case rules.NeedsLook:
			out = append(out, c.Name+"?")
		}
	}
	if len(out) == 0 {
		return "–"
	}
	return strings.Join(out, " ")
}

// NameYoCPath is one name's net yield on cost by year, on its projected dividend growth.
type NameYoCPath struct {
	NetYieldPct float64   `yaml:"net_yield_pct" json:"net_yield_pct"`
	GrowthPct   float64   `yaml:"growth_pct" json:"growth_pct"`
	GrowthBasis string    `yaml:"growth_basis" json:"growth_basis"`
	YearsPct    []float64 `yaml:"years_pct" json:"years_pct"` // years 1..10: net yield × (1+g)^(n-1)
}

// nameYoCPath projects the net yield on cost of one share bought today; nil without a net yield
// or any dividend growth figure.
func nameYoCPath(netYield *float64, growth map[string]*float64) *NameYoCPath {
	if netYield == nil || *netYield <= 0 {
		return nil
	}
	g, basis := rules.ProjectedDividendGrowth(growth["10y"], growth["5y"], growth["3y"])
	if g == nil {
		return nil
	}
	p := &NameYoCPath{NetYieldPct: *netYield, GrowthPct: *g, GrowthBasis: basis}
	for n := 0; n < 10; n++ {
		p.YearsPct = append(p.YearsPct, math.Round(*netYield*math.Pow(1+*g/100, float64(n))*100)/100)
	}
	return p
}
