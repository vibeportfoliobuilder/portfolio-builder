package edgar

// statements.go - summary statement lines and the dividend per share out of the companyfacts
// document (pb edgar --facts): one documented tag list per field, us-gaap first, then ifrs-full
// (a 20-F or 40-F filer), and per period the first tag that answers wins, named in the output.

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
)

// TaxonomyIFRS is the IFRS taxonomy a foreign private issuer's 20-F or 40-F is tagged in.
const TaxonomyIFRS = "ifrs-full"

// The kinds of tagged figure: a flow over a period, a balance on a day, a per-share flow, a count.
const (
	kindFlow     = "flow"
	kindBalance  = "balance"
	kindPerShare = "per_share"
	kindShares   = "shares"
)

// FieldTags is one statement field and the tags that may hold it, in the order they are tried.
type FieldTags struct {
	Field string
	Kind  string
	// USGAAP and IFRS are tried in this order, us-gaap first: a filer tags in one of them.
	USGAAP []string
	IFRS   []string
}

// StatementFields are the fields of broker.yaml statements that the SEC's facts can fill, with
// their tag lists. ebit has no us-gaap or ifrs-full tag (op_income is the operating line); fcf
// and net_debt are computed (ocf − capex, total_debt − cash) when both parts are tagged.
var StatementFields = []FieldTags{
	{Field: "revenue", Kind: kindFlow,
		USGAAP: []string{"Revenues", "RevenueFromContractWithCustomerExcludingAssessedTax", "RevenueFromContractWithCustomerIncludingAssessedTax", "SalesRevenueNet"},
		IFRS:   []string{"Revenue", "RevenueFromContractsWithCustomers"}},
	{Field: "op_income", Kind: kindFlow,
		USGAAP: []string{"OperatingIncomeLoss"},
		IFRS:   []string{"ProfitLossFromOperatingActivities"}},
	{Field: "net_income", Kind: kindFlow,
		USGAAP: []string{"NetIncomeLoss", "ProfitLoss", "NetIncomeLossAvailableToCommonStockholdersBasic"},
		IFRS:   []string{"ProfitLossAttributableToOwnersOfParent", "ProfitLoss"}},
	{Field: "ocf", Kind: kindFlow,
		USGAAP: []string{"NetCashProvidedByUsedInOperatingActivities", "NetCashProvidedByUsedInOperatingActivitiesContinuingOperations"},
		IFRS:   []string{"CashFlowsFromUsedInOperatingActivities"}},
	{Field: "capex", Kind: kindFlow,
		USGAAP: []string{"PaymentsToAcquirePropertyPlantAndEquipment", "PaymentsToAcquireProductiveAssets"},
		IFRS:   []string{"PurchaseOfPropertyPlantAndEquipmentClassifiedAsInvestingActivities", "PurchaseOfPropertyPlantAndEquipment"}},
	{Field: "total_debt", Kind: kindBalance,
		USGAAP: []string{"DebtLongtermAndShorttermCombinedAmount", "LongTermDebt", "LongTermDebtAndCapitalLeaseObligations", "LongTermDebtNoncurrent"},
		IFRS:   []string{"Borrowings", "LongtermBorrowings"}},
	{Field: "cash", Kind: kindBalance,
		USGAAP: []string{"CashAndCashEquivalentsAtCarryingValue", "CashCashEquivalentsRestrictedCashAndRestrictedCashEquivalents"},
		IFRS:   []string{"CashAndCashEquivalents"}},
	{Field: "dividends_paid", Kind: kindFlow,
		USGAAP: []string{"PaymentsOfDividendsCommonStock", "PaymentsOfDividends"},
		IFRS:   []string{"DividendsPaidClassifiedAsFinancingActivities", "DividendsPaid"}},
	{Field: "shares", Kind: kindShares,
		USGAAP: []string{"WeightedAverageNumberOfDilutedSharesOutstanding", "WeightedAverageNumberOfSharesOutstandingBasic"},
		IFRS:   []string{"AdjustedWeightedAverageShares", "WeightedAverageShares"}},
	// The dividend per share declared (else paid): every fiscal year the filer tagged, so a
	// dividend streak can be read as far back as its XBRL history goes.
	{Field: "dps", Kind: kindPerShare,
		USGAAP: []string{"CommonStockDividendsPerShareDeclared", "CommonStockDividendsPerShareCashPaid"},
		IFRS:   []string{"DividendsRecognisedAsDistributionsToOwnersPerShare", "DividendsPaidOrdinarySharesPerShare"}},
}

// Computed fields, named in place of a tag.
const (
	ComputedFCF     = "computed: ocf - capex"
	ComputedNetDebt = "computed: total_debt - cash"
)

// The bounds on a reported duration that make it a QUARTER (13 weeks, or a calendar quarter).
const (
	minQuarterDays = 80
	maxQuarterDays = 100
)

// FactsDoc is data/stocks/<T>/edgar_facts.yaml: the filer's tagged statement lines, annual and
// quarterly, in millions of the row's currency (per-share figures per share, shares in millions).
type FactsDoc struct {
	AsOf   string `yaml:"as_of" json:"as_of"`
	Source string `yaml:"source" json:"source"`
	CIK    int    `yaml:"cik" json:"cik"`
	Name   string `yaml:"name" json:"name"`
	Units  string `yaml:"units" json:"units"`
	// Tags names, per field, the tag each run of periods came from.
	Tags      map[string][]TagSpan `yaml:"tags,omitempty" json:"tags,omitempty"`
	Annual    []FactRow            `yaml:"annual,omitempty" json:"annual,omitempty"`
	Quarterly []FactRow            `yaml:"quarterly,omitempty" json:"quarterly,omitempty"`
	Gaps      []string             `yaml:"gaps,omitempty" json:"gaps,omitempty"`
}

// TagSpan is one tag that answered a field, and the first and last period end it answered for.
type TagSpan struct {
	Tag      string `yaml:"tag" json:"tag"`
	Taxonomy string `yaml:"taxonomy,omitempty" json:"taxonomy,omitempty"`
	Unit     string `yaml:"unit,omitempty" json:"unit,omitempty"`
	From     string `yaml:"from" json:"from"`
	To       string `yaml:"to" json:"to"`
	Periods  int    `yaml:"periods" json:"periods"`
}

// FactRow is one period's lines, with the keys of broker.yaml statements rows. Only what the
// filer tagged is set.
type FactRow struct {
	PeriodEnd     string   `yaml:"period_end" json:"period_end"`
	FiscalYear    int      `yaml:"fiscal_year,omitempty" json:"fiscal_year,omitempty"`
	FiscalQuarter int      `yaml:"fiscal_quarter,omitempty" json:"fiscal_quarter,omitempty"`
	Currency      string   `yaml:"currency,omitempty" json:"currency,omitempty"`
	Revenue       *float64 `yaml:"revenue,omitempty" json:"revenue,omitempty"`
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
	// DPSCurrency is the currency of dps when it differs from the statements' (a filer reporting
	// in one currency and declaring its dividend in another).
	DPSCurrency string `yaml:"dps_currency,omitempty" json:"dps_currency,omitempty"`
}

// FactsUnits is what FactsDoc.Units says.
const FactsUnits = "millions of the row's currency; dps per share; shares in millions"

// NoteNoXBRL is the gap a filer without XBRL facts gets.
const NoteNoXBRL = "sec edgar: the filer has published no XBRL facts (a filer on paper or under another regulator): no statements from the SEC"

// field addresses a row's figure by its YAML name.
func (r *FactRow) field(name string) **float64 {
	switch name {
	case "revenue":
		return &r.Revenue
	case "op_income":
		return &r.OpIncome
	case "net_income":
		return &r.NetIncome
	case "ocf":
		return &r.OCF
	case "capex":
		return &r.Capex
	case "fcf":
		return &r.FCF
	case "total_debt":
		return &r.TotalDebt
	case "net_debt":
		return &r.NetDebt
	case "cash":
		return &r.Cash
	case "dividends_paid":
		return &r.DividendsPaid
	case "shares":
		return &r.Shares
	case "dps":
		return &r.DPS
	}
	return nil
}

// Field is a row's figure by its YAML name; nil when the row has none.
func (r FactRow) Field(name string) *float64 {
	if p := r.field(name); p != nil {
		return *p
	}
	return nil
}

// taggedFact is one fact with the tag, taxonomy and unit it was read from.
type taggedFact struct {
	Fact
	taxonomy, unit string
}

// Statements reads the annual and quarterly rows out of one filer's facts. An empty result with
// a gap is a filer that tagged none of the fields.
func (f CompanyFacts) Statements(asOf string) FactsDoc {
	doc := FactsDoc{AsOf: asOf, Source: "sec edgar xbrl companyfacts", CIK: f.CIK, Name: f.EntityName, Units: FactsUnits, Tags: map[string][]TagSpan{}}
	annual, quarterly := map[string]*FactRow{}, map[string]*FactRow{}
	// A quarter's number: from the earliest filing that reported it, where it was the current period.
	firstFiled := map[string]Fact{}
	noteFirst := func(fa Fact) {
		if prev, ok := firstFiled[fa.End]; !ok || fa.Filed < prev.Filed {
			firstFiled[fa.End] = fa
		}
	}
	row := func(rows map[string]*FactRow, end string) *FactRow {
		r := rows[end]
		if r == nil {
			r = &FactRow{PeriodEnd: end}
			rows[end] = r
		}
		return r
	}
	var balances []FieldTags
	for _, ft := range StatementFields {
		if ft.Kind == kindBalance {
			balances = append(balances, ft) // attached to the rows the flows made
			continue
		}
		yearly := f.resolve(ft, func(fa Fact) bool { return fa.annual() })
		quarterly3m := f.resolve(ft, func(fa Fact) bool {
			if !fa.quarter() {
				return false
			}
			noteFirst(fa) // every filing of it, not only the latest, which resolve keeps
			return true
		})
		for _, set := range []struct {
			rows  map[string]*FactRow
			facts map[string]taggedFact
		}{{annual, yearly}, {quarterly, quarterly3m}} {
			for end, tf := range set.facts {
				r := row(set.rows, end)
				v := scaled(ft.Kind, tf.Val)
				*r.field(ft.Field) = &v
				switch ft.Kind {
				case kindPerShare:
					r.DPSCurrency = strings.TrimSuffix(tf.unit, "/shares")
				case kindFlow:
					r.Currency = cmp.Or(r.Currency, currencyOf(tf.unit))
				}
			}
		}
		doc.addSpans(ft.Field, yearly, quarterly3m)
	}
	for _, ft := range balances {
		at := f.resolve(ft, func(fa Fact) bool { return fa.Start == "" })
		used := map[string]taggedFact{}
		for _, rows := range []map[string]*FactRow{annual, quarterly} {
			for end, r := range rows {
				if tf, ok := at[end]; ok {
					v := scaled(ft.Kind, tf.Val)
					*r.field(ft.Field) = &v
					r.Currency = cmp.Or(r.Currency, currencyOf(tf.unit))
					used[end] = tf
				}
			}
		}
		doc.addSpans(ft.Field, used, nil)
	}
	for _, rows := range []map[string]*FactRow{annual, quarterly} {
		for _, r := range rows {
			r.compute()
			// A dps in the statements' own currency needs no second code.
			if r.Currency == "" {
				r.Currency = r.DPSCurrency
			}
			if r.DPSCurrency == r.Currency {
				r.DPSCurrency = ""
			}
		}
	}
	if annualFCF(annual) {
		doc.Tags["fcf"] = append(doc.Tags["fcf"], TagSpan{Tag: ComputedFCF})
	}
	if annualNetDebt(annual) {
		doc.Tags["net_debt"] = append(doc.Tags["net_debt"], TagSpan{Tag: ComputedNetDebt})
	}
	doc.Annual = sortedRows(annual, firstFiled, false)
	doc.Quarterly = sortedRows(quarterly, firstFiled, true)
	doc.SetFiscalYears()
	if len(doc.Annual) == 0 && len(doc.Quarterly) == 0 {
		doc.Gaps = append(doc.Gaps, "sec edgar: none of the statement fields is tagged in us-gaap or ifrs-full (the tag lists are edgar.StatementFields)")
	}
	if len(doc.Tags) == 0 {
		doc.Tags = nil
	}
	return doc
}

func annualFCF(rows map[string]*FactRow) bool {
	for _, r := range rows {
		if r.FCF != nil {
			return true
		}
	}
	return false
}

func annualNetDebt(rows map[string]*FactRow) bool {
	for _, r := range rows {
		if r.NetDebt != nil {
			return true
		}
	}
	return false
}

// compute fills fcf and net_debt from their parts when both are tagged.
func (r *FactRow) compute() {
	if r.FCF == nil && r.OCF != nil && r.Capex != nil {
		v := round6(*r.OCF - math.Abs(*r.Capex))
		r.FCF = &v
	}
	if r.NetDebt == nil && r.TotalDebt != nil && r.Cash != nil {
		v := round6(*r.TotalDebt - *r.Cash)
		r.NetDebt = &v
	}
}

// resolve picks, per period end, the first tag in the field's lists with a fact that keep accepts
// (the latest-filed version of it: a restatement wins), in the unit the tag uses most.
func (f CompanyFacts) resolve(ft FieldTags, keep func(Fact) bool) map[string]taggedFact {
	out := map[string]taggedFact{}
	try := func(taxonomy string, tags []string) {
		for _, tag := range tags {
			con, ok := f.Facts[taxonomy][tag]
			if !ok {
				continue
			}
			unit := pickUnit(ft.Kind, con.Units)
			if unit == "" {
				continue
			}
			for _, fa := range con.Units[unit] {
				if fa.End == "" || !keep(fa) {
					continue
				}
				if prev, seen := out[fa.End]; seen && (prev.Tag != tag || prev.Filed >= fa.Filed) {
					continue // an earlier tag answered this period, or a later filing already did
				}
				fa.Tag = tag
				out[fa.End] = taggedFact{Fact: fa, taxonomy: taxonomy, unit: unit}
			}
		}
	}
	try(Taxonomy, ft.USGAAP)
	try(TaxonomyIFRS, ft.IFRS)
	return out
}

// pickUnit is the unit a tag's figures are in: a currency for money, currency/shares for a per-share
// figure, shares for a count. With several (a filer that changed its reporting currency), the one
// with the most facts.
func pickUnit(kind string, units map[string]FactList) string {
	best, n := "", -1
	for _, u := range slices.Sorted(maps.Keys(units)) {
		ok := false
		switch kind {
		case kindPerShare:
			ok = strings.HasSuffix(u, "/shares") && len(strings.TrimSuffix(u, "/shares")) == 3
		case kindShares:
			ok = u == "shares"
		default:
			ok = len(u) == 3 && strings.ToUpper(u) == u
		}
		if ok && len(units[u]) > n {
			best, n = u, len(units[u])
		}
	}
	return best
}

// currencyOf is a money unit's currency code; "" for anything else.
func currencyOf(unit string) string {
	if len(unit) == 3 && strings.ToUpper(unit) == unit {
		return unit
	}
	return ""
}

// scaled is a figure in this file's units: money and share counts in millions, per-share as is.
func scaled(kind string, v float64) float64 {
	if kind == kindPerShare {
		return round6(v)
	}
	return round6(v / 1e6)
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// quarter reports whether a fact covers about three months.
func (f Fact) quarter() bool {
	start, ok := docfmt.ParseISODay(f.Start)
	if !ok {
		return false
	}
	end, ok := docfmt.ParseISODay(f.End)
	if !ok {
		return false
	}
	days := end.Sub(start).Hours() / 24
	return days >= minQuarterDays && days <= maxQuarterDays
}

// addSpans records, per tag, the periods it answered for a field.
func (d *FactsDoc) addSpans(field string, sets ...map[string]taggedFact) {
	spans := map[string]*TagSpan{}
	for _, set := range sets {
		for end, tf := range set {
			s := spans[tf.Tag]
			if s == nil {
				s = &TagSpan{Tag: tf.Tag, Taxonomy: tf.taxonomy, Unit: tf.unit, From: end, To: end}
				spans[tf.Tag] = s
			}
			s.From, s.To = min(s.From, end), max(s.To, end)
			s.Periods++
		}
	}
	if len(spans) == 0 {
		return
	}
	var out []TagSpan
	for _, s := range spans {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].From < out[j].From || (out[i].From == out[j].From && out[i].Tag < out[j].Tag)
	})
	d.Tags[field] = out
}

// FiscalYearOf is the fiscal year a period end closes: its calendar year, ten days taken off so that a
// 52/53-week year ending in the first days of January counts as the year before. 0 when unreadable.
// The facts' own fy is the filing's, so a comparative period carries a later year there.
func FiscalYearOf(end string) int {
	d, ok := docfmt.ParseISODay(end)
	if !ok {
		return 0
	}
	return d.AddDate(0, 0, -10).Year()
}

// SetFiscalYears labels every row by its period end: an annual row with FiscalYearOf, a quarter with
// the year of the next fiscal year end. A file saved with a filing's years reads right this way too.
func (d *FactsDoc) SetFiscalYears() {
	last := ""
	for i := range d.Annual {
		d.Annual[i].FiscalYear = FiscalYearOf(d.Annual[i].PeriodEnd)
		last = max(last, d.Annual[i].PeriodEnd)
	}
	ye, ok := docfmt.ParseISODay(last)
	for i := range d.Quarterly {
		q, okq := docfmt.ParseISODay(d.Quarterly[i].PeriodEnd)
		if !ok || !okq {
			d.Quarterly[i].FiscalYear = FiscalYearOf(d.Quarterly[i].PeriodEnd)
			continue
		}
		q = q.AddDate(0, 0, -10)
		months := (int(ye.AddDate(0, 0, -10).Month()) - int(q.Month()) + 12) % 12
		if months == 11 { // the fourth quarter of a 52/53-week year, a few days into the next month
			months = 0
		}
		d.Quarterly[i].FiscalYear = q.Year() + (int(q.Month())+months-1)/12
	}
}

// sortedRows is the rows oldest first, a quarter with its number from the filing that first
// reported the period.
func sortedRows(rows map[string]*FactRow, first map[string]Fact, quarters bool) []FactRow {
	out := make([]FactRow, 0, len(rows))
	for end, r := range rows {
		if quarters {
			r.FiscalQuarter = quarterOf(first[end].FP)
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PeriodEnd < out[j].PeriodEnd })
	return out
}

// quarterOf reads Q1..Q4 from a filing's fiscal period; a three-month figure in the annual
// report (FY) is the fourth quarter. 0 when unknown.
func quarterOf(fp string) int {
	switch strings.ToUpper(fp) {
	case "Q1":
		return 1
	case "Q2":
		return 2
	case "Q3":
		return 3
	case "Q4", "FY":
		return 4
	}
	return 0
}
