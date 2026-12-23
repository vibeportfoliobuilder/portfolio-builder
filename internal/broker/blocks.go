package broker

// blocks.go - the optional dossier blocks a connector may write into broker.yaml, so that a run
// can take a price history, a dividend ledger, summary statements, ratios, estimates and a
// fund's full holdings from the investor's own connector before asking a paid vendor.
//
// Every block names where it came from (Meta): the connector that wrote it, the data provider
// when the connector states one, the date it was read, and the first and last dates it covers.
// A field a block does not carry is absent, never zero: numbers that can be missing are pointers.

// Meta is where a block came from and the window it covers.
type Meta struct {
	// Source is the connector that wrote the block.
	Source string `yaml:"source" json:"source"`
	// Provider is the data vendor behind the connector, when the connector states one.
	Provider string `yaml:"provider,omitempty" json:"provider,omitempty"`
	AsOf     string `yaml:"as_of" json:"as_of"`
	// From and To are the first and last dates the block covers (YYYY-MM-DD).
	From string `yaml:"from,omitempty" json:"from,omitempty"`
	To   string `yaml:"to,omitempty" json:"to,omitempty"`
}

// Price-history adjustment, as the connector states it.
const (
	AdjustedSplit   = "split"   // split-adjusted closes, distributions not reinvested
	AdjustedTotal   = "total"   // total-return closes, distributions reinvested
	AdjustedUnknown = "unknown" // the connector does not say
)

// PriceHistory is broker.yaml price_history: the closes of the line the investor buys.
type PriceHistory struct {
	Meta `yaml:",inline" json:",inline"`
	// Interval is "month" (one close per month end).
	Interval string `yaml:"interval" json:"interval"`
	// Adjusted is split, total or unknown (the constants above).
	Adjusted string       `yaml:"adjusted" json:"adjusted"`
	Line     *Line        `yaml:"line,omitempty" json:"line,omitempty"`
	Closes   []DatedClose `yaml:"closes" json:"closes"`
}

// Line is the listing a series or a figure belongs to.
type Line struct {
	Exchange string `yaml:"exchange,omitempty" json:"exchange,omitempty"`
	MIC      string `yaml:"mic,omitempty" json:"mic,omitempty"`
	Currency string `yaml:"currency,omitempty" json:"currency,omitempty"`
}

// DatedClose is one close, in the line's currency.
type DatedClose struct {
	Date  string  `yaml:"date" json:"date"`
	Close float64 `yaml:"close" json:"close"`
}

// DividendPayments is broker.yaml dividend_payments: the dividend or distribution ledger.
type DividendPayments struct {
	Meta     `yaml:",inline" json:",inline"`
	Payments []DividendPayment `yaml:"payments" json:"payments"`
}

// DividendPayment is one dividend or distribution. PerShare is in Currency, the currency it is
// paid in. Estimated marks a row the broker projects rather than one declared or paid.
type DividendPayment struct {
	ExDate    string  `yaml:"ex_date,omitempty" json:"ex_date,omitempty"`
	PayDate   string  `yaml:"pay_date,omitempty" json:"pay_date,omitempty"`
	PerShare  float64 `yaml:"per_share" json:"per_share"`
	Currency  string  `yaml:"currency" json:"currency"`
	Frequency string  `yaml:"frequency,omitempty" json:"frequency,omitempty"`
	Estimated bool    `yaml:"estimated,omitempty" json:"estimated,omitempty"`
}

// Statements is broker.yaml statements: summary statements, annual and interim.
type Statements struct {
	Meta `yaml:",inline" json:",inline"`
	// Units is the scale of the amounts: millions, thousands or ones (per-share figures are per
	// share). Unset is unknown: the merge then uses the block only for ratios, never amounts.
	Units   string         `yaml:"units,omitempty" json:"units,omitempty"`
	Annual  []StatementRow `yaml:"annual,omitempty" json:"annual,omitempty"`
	Interim []StatementRow `yaml:"interim,omitempty" json:"interim,omitempty"`
}

// StatementRow is one period's summary figures, in Currency. Only the fields the connector has
// are set.
type StatementRow struct {
	PeriodEnd     string   `yaml:"period_end" json:"period_end"`
	FiscalYear    int      `yaml:"fiscal_year,omitempty" json:"fiscal_year,omitempty"`
	FiscalQuarter int      `yaml:"fiscal_quarter,omitempty" json:"fiscal_quarter,omitempty"`
	Currency      string   `yaml:"currency,omitempty" json:"currency,omitempty"`
	Revenue       *float64 `yaml:"revenue,omitempty" json:"revenue,omitempty"`
	EBIT          *float64 `yaml:"ebit,omitempty" json:"ebit,omitempty"`
	OpIncome      *float64 `yaml:"op_income,omitempty" json:"op_income,omitempty"`
	NetIncome     *float64 `yaml:"net_income,omitempty" json:"net_income,omitempty"`
	OCF           *float64 `yaml:"ocf,omitempty" json:"ocf,omitempty"`
	Capex         *float64 `yaml:"capex,omitempty" json:"capex,omitempty"`
	FCF           *float64 `yaml:"fcf,omitempty" json:"fcf,omitempty"`
	TotalDebt     *float64 `yaml:"total_debt,omitempty" json:"total_debt,omitempty"`
	NetDebt       *float64 `yaml:"net_debt,omitempty" json:"net_debt,omitempty"`
	Cash          *float64 `yaml:"cash,omitempty" json:"cash,omitempty"`
	DividendsPaid *float64 `yaml:"dividends_paid,omitempty" json:"dividends_paid,omitempty"`
	Shares        *float64 `yaml:"shares,omitempty" json:"shares,omitempty"`
	DPS           *float64 `yaml:"dps,omitempty" json:"dps,omitempty"`
}

// Ratios is broker.yaml ratios: TTM ratios, their 5-year averages, multi-year trends and the
// industry average, keyed by the connector's ratio name (snake_case, percent where a share).
type Ratios struct {
	Meta        `yaml:",inline" json:",inline"`
	TTM         map[string]float64     `yaml:"ttm,omitempty" json:"ttm,omitempty"`
	Average5Y   map[string]float64     `yaml:"average_5y,omitempty" json:"average_5y,omitempty"`
	Trend       map[string][]YearValue `yaml:"trend,omitempty" json:"trend,omitempty"`
	IndustryAvg map[string]float64     `yaml:"industry_avg,omitempty" json:"industry_avg,omitempty"`
}

// YearValue is one year of a ratio's trend.
type YearValue struct {
	Year  int     `yaml:"year" json:"year"`
	Value float64 `yaml:"value" json:"value"`
}

// Estimates is broker.yaml estimates: consensus estimates per metric and period.
type Estimates struct {
	Meta `yaml:",inline" json:",inline"`
	Rows []Estimate `yaml:"rows" json:"rows"`
}

// Estimate is one consensus figure (Metric e.g. eps, revenue, dps; Period e.g. FY2027, Q1 2027).
// Actual and SurprisePct are set once the period is reported.
type Estimate struct {
	Metric      string   `yaml:"metric" json:"metric"`
	Period      string   `yaml:"period" json:"period"`
	Estimate    *float64 `yaml:"estimate,omitempty" json:"estimate,omitempty"`
	High        *float64 `yaml:"high,omitempty" json:"high,omitempty"`
	Low         *float64 `yaml:"low,omitempty" json:"low,omitempty"`
	N           int      `yaml:"n,omitempty" json:"n,omitempty"`
	Actual      *float64 `yaml:"actual,omitempty" json:"actual,omitempty"`
	SurprisePct *float64 `yaml:"surprise_pct,omitempty" json:"surprise_pct,omitempty"`
}

// Holdings is broker.yaml fund.holdings_all: every holding the connector lists. WeightPct is in
// percent: a connector converts its own weight scale before writing.
type Holdings struct {
	Meta `yaml:",inline" json:",inline"`
	Rows []Holding `yaml:"holdings" json:"holdings"`
}

// Holding is one fund holding.
type Holding struct {
	Name      string  `yaml:"name" json:"name"`
	Symbol    string  `yaml:"symbol,omitempty" json:"symbol,omitempty"`
	ISIN      string  `yaml:"isin,omitempty" json:"isin,omitempty"`
	WeightPct float64 `yaml:"weight_pct" json:"weight_pct"`
}

// Return bases for Fund.ReturnBasis: whether the broker's return figure includes distributions.
const (
	ReturnTotal   = "total"
	ReturnPrice   = "price"
	ReturnUnknown = "unknown"
)
