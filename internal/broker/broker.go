// Package broker is the normalized shape of what a broker connector writes per instrument:
// data/stocks/<T>/broker.yaml and data/etfs/<T>/broker.yaml. A connector (the Lightyear example
// screener is public; account connectors are built at setup) decodes its own API into these
// types; pb only reads them. Every field is optional: a connector fills what its broker serves.
//
// upcoming_events rows carry the broker's own event type. Dividend rows (a declaration or a
// payment) carry ex and payment dates and the amount. EARNINGS rows are a scheduled or
// just-reported quarter: its time, reporting_hour as stated (BMO before the open, AMC after the
// close), the fiscal period, the EPS estimate and, once reported, the actual and the surprise,
// with the broker's last four surprises in recent_surprises.
package broker

// File is the per-instrument file a connector writes.
const File = "broker.yaml"

// Stock is data/stocks/<T>/broker.yaml.
type Stock struct {
	AsOf         string           `yaml:"as_of" json:"as_of"`
	Source       string           `yaml:"source" json:"source"`
	Instrument   Instrument       `yaml:"instrument" json:"instrument"`
	Company      *Company         `yaml:"company,omitempty" json:"company,omitempty"`
	EarningsCall *EarningsCall    `yaml:"earnings_call,omitempty" json:"earnings_call,omitempty"`
	Events       []CorporateEvent `yaml:"upcoming_events,omitempty" json:"upcoming_events,omitempty"`
	News         []NewsItem       `yaml:"news,omitempty" json:"news,omitempty"`
	// The optional dossier blocks (blocks.go).
	PriceHistory     *PriceHistory     `yaml:"price_history,omitempty" json:"price_history,omitempty"`
	DividendPayments *DividendPayments `yaml:"dividend_payments,omitempty" json:"dividend_payments,omitempty"`
	Statements       *Statements       `yaml:"statements,omitempty" json:"statements,omitempty"`
	Ratios           *Ratios           `yaml:"ratios,omitempty" json:"ratios,omitempty"`
	Estimates        *Estimates        `yaml:"estimates,omitempty" json:"estimates,omitempty"`
}

// ETF is data/etfs/<T>/broker.yaml.
type ETF struct {
	AsOf       string           `yaml:"as_of" json:"as_of"`
	Source     string           `yaml:"source" json:"source"`
	Instrument Instrument       `yaml:"instrument" json:"instrument"`
	Fund       *Fund            `yaml:"fund,omitempty" json:"fund,omitempty"`
	Events     []CorporateEvent `yaml:"upcoming_events,omitempty" json:"upcoming_events,omitempty"`
	News       []NewsItem       `yaml:"news,omitempty" json:"news,omitempty"`
	// The optional dossier blocks (blocks.go).
	PriceHistory     *PriceHistory     `yaml:"price_history,omitempty" json:"price_history,omitempty"`
	DividendPayments *DividendPayments `yaml:"dividend_payments,omitempty" json:"dividend_payments,omitempty"`
}

// Instrument is the broker's listing: its id, symbol, venue and trading currency.
type Instrument struct {
	ID         string `yaml:"id" json:"id"`
	Symbol     string `yaml:"symbol" json:"symbol"`
	Name       string `yaml:"name" json:"name"`
	ISIN       string `yaml:"isin,omitempty" json:"isin,omitempty"`
	Exchange   string `yaml:"exchange" json:"exchange"`
	MIC        string `yaml:"mic" json:"mic"`
	Currency   string `yaml:"currency" json:"currency"`
	IssueType  string `yaml:"issue_type" json:"issue_type"`
	AssetClass string `yaml:"asset_class,omitempty" json:"asset_class,omitempty"`
	Sector     string `yaml:"sector,omitempty" json:"sector,omitempty"`
	Key        string `yaml:"key" json:"key"`
}

// Company is the broker's company page: dividend figures, ratios and the analyst consensus.
type Company struct {
	InstrumentID     string   `yaml:"instrument_id" json:"instrument_id"`
	Symbol           string   `yaml:"symbol" json:"symbol"`
	Name             string   `yaml:"name" json:"name"`
	ISIN             string   `yaml:"isin,omitempty" json:"isin,omitempty"`
	IssueType        string   `yaml:"issue_type" json:"issue_type"`
	Sector           string   `yaml:"sector,omitempty" json:"sector,omitempty"`
	Country          string   `yaml:"country,omitempty" json:"country,omitempty"`
	MarketCap        float64  `yaml:"market_cap,omitempty" json:"market_cap,omitempty"`
	Employees        float64  `yaml:"employees,omitempty" json:"employees,omitempty"`
	DividendYieldPct *float64 `yaml:"dividend_yield_pct,omitempty" json:"dividend_yield_pct,omitempty"` // nil: not stated
	TTMDividend      *float64 `yaml:"ttm_dividend,omitempty" json:"ttm_dividend,omitempty"`
	NextDividendDate string   `yaml:"next_dividend_date,omitempty" json:"next_dividend_date,omitempty"`
	ExDividendDate   string   `yaml:"ex_dividend_date,omitempty" json:"ex_dividend_date,omitempty"`
	PayoutRatioPct   float64  `yaml:"payout_ratio_pct,omitempty" json:"payout_ratio_pct,omitempty"`
	DivGrowth3YPct   float64  `yaml:"div_growth_3y_pct,omitempty" json:"div_growth_3y_pct,omitempty"`
	DivGrowth10YPct  float64  `yaml:"div_growth_10y_pct,omitempty" json:"div_growth_10y_pct,omitempty"`
	EPSGrowth3YPct   float64  `yaml:"eps_growth_3y_pct,omitempty" json:"eps_growth_3y_pct,omitempty"`
	PE               float64  `yaml:"pe,omitempty" json:"pe,omitempty"`
	DebtToEquityPct  float64  `yaml:"debt_to_equity_pct,omitempty" json:"debt_to_equity_pct,omitempty"`
	Beta             float64  `yaml:"beta,omitempty" json:"beta,omitempty"`
	TargetMean       float64  `yaml:"target_mean,omitempty" json:"target_mean,omitempty"`
	TargetLow        float64  `yaml:"target_low,omitempty" json:"target_low,omitempty"`
	TargetHigh       float64  `yaml:"target_high,omitempty" json:"target_high,omitempty"`
	TargetAnalysts   int      `yaml:"target_analysts,omitempty" json:"target_analysts,omitempty"`
	RatingMean       float64  `yaml:"rating_mean,omitempty" json:"rating_mean,omitempty"`
	RatingDate       string   `yaml:"rating_date,omitempty" json:"rating_date,omitempty"`
	// RatingCounts is the analysts' buy/hold/sell split of the latest month the broker states;
	// RatingCountsYearAgo the same month a year earlier, when stated. Nil: not stated.
	RatingCounts        *RatingCounts `yaml:"rating_counts,omitempty" json:"rating_counts,omitempty"`
	RatingCountsYearAgo *RatingCounts `yaml:"rating_counts_year_ago,omitempty" json:"rating_counts_year_ago,omitempty"`
	// EPS is reported against projected EPS per fiscal year and quarter, oldest first; a period not
	// yet reported carries only its estimate.
	EPS []EPSPeriod `yaml:"eps,omitempty" json:"eps,omitempty"`
}

// RatingCounts is how many analysts rate the stock buy, hold and sell on a date. The counts are
// always written, since 0 is a real count; the block itself is absent when the broker states none.
type RatingCounts struct {
	Date string `yaml:"date" json:"date"`
	Buy  int    `yaml:"buy" json:"buy"`
	Hold int    `yaml:"hold" json:"hold"`
	Sell int    `yaml:"sell" json:"sell"`
}

// EPSPeriod is one fiscal period's EPS: Period is FY or Q1…Q4. Actual is nil until reported.
type EPSPeriod struct {
	FiscalYear  int      `yaml:"fiscal_year" json:"fiscal_year"`
	Period      string   `yaml:"period" json:"period"`
	Actual      *float64 `yaml:"actual,omitempty" json:"actual,omitempty"`
	Estimate    *float64 `yaml:"estimate,omitempty" json:"estimate,omitempty"`
	SurprisePct *float64 `yaml:"surprise_pct,omitempty" json:"surprise_pct,omitempty"`
}

// Fund is the broker's fund page: policy, costs, yield, holdings and documents.
type Fund struct {
	InstrumentID       string   `yaml:"instrument_id" json:"instrument_id"`
	Symbol             string   `yaml:"symbol" json:"symbol"`
	Name               string   `yaml:"name" json:"name"`
	LegalName          string   `yaml:"legal_name,omitempty" json:"legal_name,omitempty"`
	ISIN               string   `yaml:"isin" json:"isin"`
	Manager            string   `yaml:"manager,omitempty" json:"manager,omitempty"`
	Domicile           string   `yaml:"domicile,omitempty" json:"domicile,omitempty"`
	Benchmark          string   `yaml:"benchmark,omitempty" json:"benchmark,omitempty"`
	BaseCurrency       string   `yaml:"base_currency,omitempty" json:"base_currency,omitempty"`
	ShareCurrency      string   `yaml:"share_currency,omitempty" json:"share_currency,omitempty"`
	DistributionPolicy string   `yaml:"distribution_policy" json:"distribution_policy"`
	TERPct             float64  `yaml:"ter_pct" json:"ter_pct"`
	YieldPct           *float64 `yaml:"yield_pct,omitempty" json:"yield_pct,omitempty"`
	Dividend           *float64 `yaml:"dividend,omitempty" json:"dividend,omitempty"`
	DividendCurrency   string   `yaml:"dividend_currency,omitempty" json:"dividend_currency,omitempty"`
	AUM                float64  `yaml:"aum_millions,omitempty" json:"aum_millions,omitempty"`
	AUMCurrency        string   `yaml:"aum_currency,omitempty" json:"aum_currency,omitempty"`
	Return5YPct        float64  `yaml:"return_5y_pct,omitempty" json:"return_5y_pct,omitempty"`
	// ReturnBasis says whether Return5YPct includes distributions: total, price or unknown
	// (blocks.go). Unset is unknown: never call it a total return then.
	ReturnBasis string   `yaml:"return_basis,omitempty" json:"return_basis,omitempty"`
	RiskScore   int      `yaml:"risk_score,omitempty" json:"risk_score,omitempty"`
	Launched    string   `yaml:"launched,omitempty" json:"launched,omitempty"`
	TopHoldings []Weight `yaml:"top_holdings,omitempty" json:"top_holdings,omitempty"`
	Countries   []Weight `yaml:"countries,omitempty" json:"countries,omitempty"`
	// Industries are the broker's industry weights (e.g. "Consumer Essentials"), in percent.
	Industries []Weight `yaml:"industries,omitempty" json:"industries,omitempty"`
	// KIDURL is the PRIIPs KID, English first; Documents lists every fund document.
	KIDURL    string     `yaml:"kid_url,omitempty" json:"kid_url,omitempty"`
	Documents []Document `yaml:"documents,omitempty" json:"documents,omitempty"`
	// HoldingsAll is every holding the connector lists (blocks.go), beyond TopHoldings.
	HoldingsAll *Holdings `yaml:"holdings_all,omitempty" json:"holdings_all,omitempty"`
}

// Document is one fund document.
type Document struct {
	Type     string `yaml:"type" json:"type"`
	Language string `yaml:"language,omitempty" json:"language,omitempty"`
	Date     string `yaml:"date,omitempty" json:"date,omitempty"`
	URL      string `yaml:"url" json:"url"`
}

// Weight is one named share of a fund, in percent.
type Weight struct {
	Name string  `yaml:"name" json:"name"`
	Pct  float64 `yaml:"pct" json:"pct"`
}

// NewsItem is one headline the broker lists for an instrument. The broker's related-instrument ids
// are not carried: nothing reads them, and they cost 0.6–1.7 KB a name.
type NewsItem struct {
	ID        string `yaml:"id" json:"id"`
	Title     string `yaml:"title" json:"title"`
	Type      string `yaml:"type" json:"type"`
	Source    string `yaml:"source,omitempty" json:"source,omitempty"`
	Origin    string `yaml:"origin,omitempty" json:"origin,omitempty"`
	URL       string `yaml:"url,omitempty" json:"url,omitempty"`
	Published string `yaml:"published" json:"published"`
	Sentiment string `yaml:"sentiment,omitempty" json:"sentiment,omitempty"`
}

// EarningsCall is the latest earnings call the broker links.
type EarningsCall struct {
	InstrumentID string `yaml:"instrument_id" json:"instrument_id"`
	Period       string `yaml:"period" json:"period"`
	Year         int    `yaml:"year,omitempty" json:"year,omitempty"`
	Quarter      int    `yaml:"quarter,omitempty" json:"quarter,omitempty"`
	ReportTime   string `yaml:"report_time,omitempty" json:"report_time,omitempty"`
	AudioURL     string `yaml:"audio_url,omitempty" json:"audio_url,omitempty"`
	PDFURL       string `yaml:"pdf_url,omitempty" json:"pdf_url,omitempty"`
	Provider     string `yaml:"provider,omitempty" json:"provider,omitempty"`
}

// CorporateEvent is one event the broker lists: a dividend declaration or payment, or an
// EARNINGS date (see the package comment).
type CorporateEvent struct {
	InstrumentID string  `yaml:"instrument_id" json:"instrument_id"`
	Type         string  `yaml:"type" json:"type"`
	Time         string  `yaml:"time" json:"time"`
	ExDate       string  `yaml:"ex_date,omitempty" json:"ex_date,omitempty"`
	PaymentDate  string  `yaml:"payment_date,omitempty" json:"payment_date,omitempty"`
	Announced    string  `yaml:"announced,omitempty" json:"announced,omitempty"`
	Amount       float64 `yaml:"amount,omitempty" json:"amount,omitempty"`
	Currency     string  `yaml:"currency,omitempty" json:"currency,omitempty"`
	Frequency    string  `yaml:"frequency,omitempty" json:"frequency,omitempty"`
	// EARNINGS rows only. ReportingHour is as the broker states it (BMO, AMC, …); EPSActual and
	// SurprisePct are set once the quarter is reported. Pointers: 0 is a real EPS.
	ReportingHour   string     `yaml:"reporting_hour,omitempty" json:"reporting_hour,omitempty"`
	FiscalYear      int        `yaml:"fiscal_year,omitempty" json:"fiscal_year,omitempty"`
	FiscalPeriod    string     `yaml:"fiscal_period,omitempty" json:"fiscal_period,omitempty"`
	EPSEstimate     *float64   `yaml:"eps_estimate,omitempty" json:"eps_estimate,omitempty"`
	EPSActual       *float64   `yaml:"eps_actual,omitempty" json:"eps_actual,omitempty"`
	SurprisePct     *float64   `yaml:"surprise_pct,omitempty" json:"surprise_pct,omitempty"`
	RecentSurprises []Surprise `yaml:"recent_surprises,omitempty" json:"recent_surprises,omitempty"`
}

// Surprise is one of the broker's recent earnings surprises: Result as it states it (beat, miss,
// in line) and the surprise in percent.
type Surprise struct {
	FiscalYear   int      `yaml:"fiscal_year" json:"fiscal_year"`
	FiscalPeriod string   `yaml:"fiscal_period" json:"fiscal_period"`
	Result       string   `yaml:"result,omitempty" json:"result,omitempty"`
	Pct          *float64 `yaml:"pct,omitempty" json:"pct,omitempty"`
}
