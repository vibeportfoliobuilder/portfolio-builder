package dossier

// statements.go - summary statements: a connector's statements block, the SEC's XBRL rows
// (edgar_facts.yaml) or Eulerpool's fiscal years, as rows keyed by the broker.yaml field names;
// and the trailing-year cash-flow ratios the safe-dividend rules read.

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// StatementFields are the row fields, the keys of broker.yaml statements rows.
var StatementFields = []string{"revenue", "ebit", "op_income", "net_income", "ocf", "capex", "fcf", "total_debt", "net_debt", "cash", "dividends_paid", "shares", "dps"}

// Row is one period of a statements set. Path is where pb get finds it, e.g.
// "broker.yaml statements.annual[fiscal_year=2025]".
type Row struct {
	PeriodEnd     string
	FiscalYear    int
	FiscalQuarter int
	Currency      string
	// DPSCurrency is the dividend's when it is not Currency.
	DPSCurrency string
	Path        string
	Fields      map[string]*float64
}

// Get is a field's figure, nil when the row has none.
func (r Row) Get(field string) *float64 { return r.Fields[field] }

// Statements is one source's rows, oldest first. Units is the amounts' scale: always "millions"
// (a connector's "ones" and "thousands" are converted here), or "" when the source does not say
// (ratios only).
type Statements struct {
	Origin  Origin
	Units   string
	Annual  []Row
	Interim []Row
	// Ignored names the annual rows left out because they end inside a fiscal year.
	Ignored []string
}

// AnnualStatements merges the annual rows for a rule that needs need fiscal years.
func AnnualStatements(in Inputs, need int) (Statements, bool) {
	cs := statementCandidates(in)
	c, ok := pick(in.Order.For(BlockStatements), cs, need)
	if !ok {
		return Statements{}, false
	}
	s := c.value
	s.Origin = c.origin
	return s, true
}

// AllStatements is every source's statements, in the block's order.
func AllStatements(in Inputs) []Statements {
	var out []Statements
	cs := statementCandidates(in)
	for _, k := range in.Order.For(BlockStatements) {
		for _, c := range cs {
			if c.origin.Kind == k {
				out = append(out, c.value)
			}
		}
	}
	return out
}

func statementCandidates(in Inputs) []candidate[Statements] {
	var cs []candidate[Statements]
	add := func(s Statements, ok bool) {
		if ok {
			cs = append(cs, candidate[Statements]{s.Origin, s})
		}
	}
	ends := yearEnds(in)
	add(connectorStatements(in.Connector.Statements, in.connectorFile(), ends))
	add(secStatements(in.SEC, ends))
	add(vendorStatements(in.Vendor))
	return cs
}

// yearEnds is every annual row's period end over all the sources: together they say when the
// company's fiscal year ends.
func yearEnds(in Inputs) []string {
	var out []string
	if st := in.Connector.Statements; st != nil {
		for _, r := range st.Annual {
			out = append(out, r.PeriodEnd)
		}
	}
	if in.SEC != nil {
		for _, r := range in.SEC.Annual {
			out = append(out, r.PeriodEnd)
		}
	}
	if in.Vendor != nil {
		for _, y := range in.Vendor.Years {
			out = append(out, y.PeriodEnd)
		}
	}
	return out
}

// yearEndSlack is how far two ends of one fiscal year may lie apart: a 52/53-week year moves by a
// week, and a vendor may state the month's last day instead.
const yearEndSlack = 20

// SamePeriod reports two period ends that close the same fiscal year.
func SamePeriod(a, b string) bool {
	d, ok := daysBetween(a, b)
	return ok && d <= yearEndSlack
}

func daysBetween(a, b string) (int, bool) {
	x, e1 := time.Parse("2006-01-02", a)
	y, e2 := time.Parse("2006-01-02", b)
	if e1 != nil || e2 != nil {
		return 0, false
	}
	return int(math.Abs(x.Sub(y).Hours()) / 24), true
}

// fiscalYears drops the annual rows that end inside a fiscal year (a half-year or trailing row some
// sources list among the years): of two rows less than eleven months apart, the one whose day of
// the year fewer of the ends share. On a tie the source's first row says which day is the year end.
func fiscalYears[T any](rows []T, end func(T) string, ends []string) (kept []T, dropped []string) {
	share := func(a, b string) bool { // the same day of the year, within the slack
		d, ok := daysBetween(a, b)
		return ok && min(d%365, 365-d%365) <= yearEndSlack
	}
	votes := func(e string) int {
		n := 0
		for _, x := range ends {
			if share(e, x) {
				n += 2
			}
		}
		if share(e, end(rows[0])) {
			n++
		}
		return n
	}
	for _, r := range rows {
		inside := slices.ContainsFunc(rows, func(o T) bool {
			d, ok := daysBetween(end(r), end(o))
			return ok && d > yearEndSlack && d < 330 && votes(end(o)) > votes(end(r))
		})
		if inside {
			dropped = append(dropped, end(r))
			continue
		}
		kept = append(kept, r)
	}
	return kept, dropped
}

func secEnd(r edgar.FactRow) string { return r.PeriodEnd }
func rowEnd(r Row) string           { return r.PeriodEnd }

// withYears is the SEC's rows with each fiscal year read from the period end, whatever a file
// saved earlier says; the caller's file is left as it is.
func withYears(f *edgar.FactsDoc) *edgar.FactsDoc {
	c := *f
	c.Annual, c.Quarterly = slices.Clone(f.Annual), slices.Clone(f.Quarterly)
	c.SetFiscalYears()
	return &c
}

// setYears keeps a source's fiscal years and names the rows it leaves out.
func (s *Statements) setYears(rows []Row, ends []string) {
	kept, dropped := fiscalYears(rows, rowEnd, ends)
	for _, r := range rows {
		if slices.Contains(dropped, r.PeriodEnd) {
			s.Ignored = append(s.Ignored, r.Path+": ends inside a fiscal year")
		}
	}
	s.Annual = kept
	s.Origin.Years = len(kept)
}

// scales turns a connector's amounts into millions.
var scales = map[string]float64{"millions": 1, "thousands": 1e3, "ones": 1e6}

func connectorStatements(st *broker.Statements, file string, ends []string) (Statements, bool) {
	if st == nil || len(st.Annual)+len(st.Interim) == 0 {
		return Statements{}, false
	}
	s := Statements{Origin: metaOrigin(Connector, file+" statements", st.Meta)}
	scale := scales[strings.ToLower(st.Units)]
	if scale != 0 {
		s.Units = "millions"
	}
	conv := func(rows []broker.StatementRow, block string) []Row {
		var out []Row
		for _, r := range rows {
			row := Row{PeriodEnd: r.PeriodEnd, FiscalYear: r.FiscalYear, FiscalQuarter: r.FiscalQuarter, Currency: r.Currency,
				Fields: map[string]*float64{"revenue": r.Revenue, "ebit": r.EBIT, "op_income": r.OpIncome, "net_income": r.NetIncome, "ocf": r.OCF,
					"capex": r.Capex, "fcf": r.FCF, "total_debt": r.TotalDebt, "net_debt": r.NetDebt, "cash": r.Cash, "dividends_paid": r.DividendsPaid,
					"shares": r.Shares, "dps": r.DPS}}
			if scale > 1 {
				for k, v := range row.Fields {
					if v != nil && k != "dps" {
						m := round6(*v / scale)
						row.Fields[k] = &m
					}
				}
			}
			row.FiscalYear = cmp.Or(row.FiscalYear, edgar.FiscalYearOf(r.PeriodEnd))
			row.Path = file + " statements." + block + "[period_end=" + r.PeriodEnd + "]"
			out = append(out, row)
		}
		return sortRows(out)
	}
	s.Interim = conv(st.Interim, "interim")
	s.setYears(conv(st.Annual, "annual"), ends)
	s.Origin.From, s.Origin.To = spanOf(s.Origin.From, s.Origin.To, s.Annual, s.Interim)
	return s, true
}

func secStatements(f *edgar.FactsDoc, ends []string) (Statements, bool) {
	if f == nil || len(f.Annual)+len(f.Quarterly) == 0 {
		return Statements{}, false
	}
	f = withYears(f)
	s := Statements{Origin: Origin{Source: "edgar_facts.yaml", Kind: SEC, By: f.Source, AsOf: f.AsOf}, Units: "millions"}
	conv := func(rows []edgar.FactRow, block string) []Row {
		var out []Row
		for _, r := range rows {
			row := Row{PeriodEnd: r.PeriodEnd, FiscalYear: r.FiscalYear, FiscalQuarter: r.FiscalQuarter, Currency: r.Currency, DPSCurrency: r.DPSCurrency, Fields: map[string]*float64{},
				Path: "edgar_facts.yaml " + block + "[period_end=" + r.PeriodEnd + "]"}
			for _, k := range StatementFields {
				if v := r.Field(k); v != nil {
					row.Fields[k] = v
				}
			}
			out = append(out, row)
		}
		return sortRows(out)
	}
	s.Interim = conv(f.Quarterly, "quarterly")
	s.setYears(conv(f.Annual, "annual"), ends)
	s.Origin.From, s.Origin.To = spanOf("", "", s.Annual, s.Interim)
	return s, true
}

func vendorStatements(d *eulerpool.Dossier) (Statements, bool) {
	if d == nil || len(d.Years)+len(d.Quarters) == 0 {
		return Statements{}, false
	}
	s := Statements{Origin: Origin{Source: "financial_data.yaml years", Kind: Vendor, By: "eulerpool", AsOf: d.AsOf}, Units: "millions"}
	dps := map[int]*float64{}
	if h := d.Dividends; h != nil {
		for _, y := range h.ByFY {
			v := y.Total
			dps[y.FiscalYear] = &v
		}
	}
	conv := func(ps []eulerpool.Period, block string, annual bool) []Row {
		var out []Row
		for _, p := range ps {
			st := p.Statements
			fy := cmp.Or(p.FiscalYear, yearOf(p.PeriodEnd))
			row := Row{PeriodEnd: p.PeriodEnd, FiscalYear: fy, Currency: strings.ToUpper(d.Currency),
				Fields: map[string]*float64{"revenue": st.Revenue, "op_income": st.OpIncome, "net_income": st.NetIncome, "ocf": st.OCF, "capex": st.Capex,
					"fcf": st.FCF, "total_debt": st.TotalDebt, "net_debt": st.NetDebt, "cash": st.Cash, "dividends_paid": st.DividendsPaid, "shares": st.DilutedShares}}
			row.Path = "financial_data.yaml " + block + "[period_end=" + p.PeriodEnd + "].statements"
			if annual {
				row.Path = "financial_data.yaml years[fiscal_year=" + strconv.Itoa(fy) + "].statements"
				row.Fields["dps"] = dps[fy]
			}
			out = append(out, row)
		}
		return sortRows(out)
	}
	s.Annual, s.Interim = conv(d.Years, "years", true), conv(d.Quarters, "quarters", false)
	s.Origin.Years = len(s.Annual)
	s.Origin.From, s.Origin.To = spanOf("", "", s.Annual, s.Interim)
	return s, true
}

func sortRows(rs []Row) []Row {
	slices.SortStableFunc(rs, func(a, b Row) int { return strings.Compare(a.PeriodEnd, b.PeriodEnd) })
	return rs
}

func spanOf(from, to string, sets ...[]Row) (string, string) {
	for _, rs := range sets {
		for _, r := range rs {
			if r.PeriodEnd == "" {
				continue
			}
			if from == "" || r.PeriodEnd < from {
				from = r.PeriodEnd
			}
			if r.PeriodEnd > to {
				to = r.PeriodEnd
			}
		}
	}
	return from, to
}

func yearOf(day string) int {
	y, _ := strconv.Atoi(day[:min(4, len(day))])
	return y
}

// The cash-flow ratios the safe-dividend rules read, over the latest twelve months.
const (
	FieldFCFPayout = "fcf_payout_pct"
	FieldOCFPayout = "ocf_payout_pct"
	FieldDebtToFCF = "debt_to_fcf"
)

// RatioFields are the ratios TrailingRatios merges, in derived.yaml's names.
var RatioFields = []string{FieldFCFPayout, FieldOCFPayout, FieldDebtToFCF}

// freshDays is how old the latest twelve months may end and still be the window the payout and
// Debt/FCF rules judge: two quarters.
const freshDays = 200

// Ratio is one merged ratio with its origin.
type Ratio struct {
	Value  *float64
	Origin Origin
}

// The disagreement tolerance on a ratio: 10% of the larger, and 2 points of a percentage or 0.2
// of a multiple.
const ratioRel = 0.10

func ratioAbs(field string) float64 {
	if field == FieldDebtToFCF {
		return 0.2
	}
	return 2
}

// trailing is one source's latest twelve months: four consecutive interim quarters summed, else
// the latest annual row; the vendor's own TTM ratios stand for Eulerpool.
type trailing struct {
	origin Origin
	end    string
	values map[string]*float64
}

// TrailingRatios merges fcf_payout_pct, ocf_payout_pct and debt_to_fcf over the latest twelve
// months: the first source in order whose twelve months end within two quarters of asOf, else
// the most recent, marked needs_look. A source's ratio is computed from its own lines, never
// from two sources' lines together.
func TrailingRatios(in Inputs) map[string]Ratio {
	var ts []trailing
	for _, s := range AllStatements(in) {
		if s.Origin.Kind == Vendor {
			continue
		}
		if t, ok := statementTrailing(s); ok {
			ts = append(ts, t)
		}
	}
	if t, ok := vendorTrailing(in.Vendor); ok {
		ts = append(ts, t)
	}
	if len(ts) == 0 {
		return nil
	}
	order := in.Order.For(BlockStatements)
	rank := func(k string) int {
		if i := slices.Index(order, k); i >= 0 {
			return i
		}
		return len(order)
	}
	ts = slices.DeleteFunc(ts, func(t trailing) bool { return rank(t.origin.Kind) == len(order) })
	second, hasSecond := secondTrailing(in)
	hasSecond = hasSecond && rank(Connector) < len(order)
	slices.SortStableFunc(ts, func(a, b trailing) int { return rank(a.origin.Kind) - rank(b.origin.Kind) })
	out := map[string]Ratio{}
	for _, f := range RatioFields {
		var have []trailing
		for _, t := range ts {
			if t.values[f] != nil {
				have = append(have, t)
			}
		}
		if len(have) == 0 {
			continue
		}
		chosen, fresh := have[0], false
		for _, t := range have {
			if fresh = isFresh(t.end, in.AsOf); fresh {
				chosen = t
				break
			}
		}
		if !fresh {
			for _, t := range have {
				if t.end > chosen.end {
					chosen = t
				}
			}
		}
		r := Ratio{Value: chosen.values[f], Origin: chosen.origin}
		if !fresh {
			r.Origin.NeedsLook = "the latest twelve months from " + chosen.origin.Source + " end " + chosen.end + ", over two quarters ago"
		}
		for _, t := range have {
			if t.origin.Kind != chosen.origin.Kind && differ(*t.values[f], *r.Value, ratioRel, ratioAbs(f)) {
				r.Origin.SourcesDisagree = append(r.Origin.SourcesDisagree, Disagreement{Source: t.origin.Source, Period: "twelve months to " + t.end, Value: *t.values[f], Chosen: *r.Value})
			}
		}
		if v := second.values[f]; hasSecond && v != nil && differ(*v, *r.Value, ratioRel, ratioAbs(f)) {
			r.Origin.SourcesDisagree = append(r.Origin.SourcesDisagree, Disagreement{Source: second.origin.Source, Period: "twelve months to " + second.end, Value: *v, Chosen: *r.Value})
		}
		out[f] = r
	}
	return out
}

// secondTrailing is the latest twelve months of the connector's second provider
// (broker.Blocks.Second), compared with the chosen value only.
func secondTrailing(in Inputs) (trailing, bool) {
	b := in.Connector.Second
	if b == nil {
		return trailing{}, false
	}
	s, ok := connectorStatements(b.Statements, cmp.Or(in.Connector.SecondFile, in.connectorFile()+" (second provider)"), yearEnds(in))
	if !ok {
		return trailing{}, false
	}
	return statementTrailing(s)
}

func isFresh(end string, asOf time.Time) bool {
	t, err := time.Parse("2006-01-02", end[:min(10, len(end))])
	return err == nil && asOf.Sub(t) <= freshDays*24*time.Hour
}

// statementTrailing is a connector's or the SEC's latest twelve months.
func statementTrailing(s Statements) (trailing, bool) {
	t := trailing{origin: s.Origin, values: map[string]*float64{}}
	var lines map[string]*float64
	if q := lastFourQuarters(s.Interim); q != nil {
		lines = map[string]*float64{}
		for _, k := range []string{"dividends_paid", "fcf", "ocf", "capex"} {
			lines[k] = sum4(q, k)
		}
		last := q[len(q)-1]
		lines["total_debt"] = last.Get("total_debt")
		t.end = last.PeriodEnd
		t.origin.Source += " (four quarters to " + last.PeriodEnd + ")"
	} else if n := len(s.Annual); n > 0 {
		last := s.Annual[n-1]
		lines, t.end = last.Fields, last.PeriodEnd
		t.origin.Source += " (fiscal year " + strconv.Itoa(last.FiscalYear) + ")"
	} else {
		return trailing{}, false
	}
	fcf := lines["fcf"]
	if fcf == nil && lines["ocf"] != nil && lines["capex"] != nil {
		v := *lines["ocf"] - math.Abs(*lines["capex"])
		fcf = &v
	}
	if div := lines["dividends_paid"]; div != nil && *div != 0 {
		d := math.Abs(*div)
		t.values[FieldFCFPayout] = pct(d, fcf)
		t.values[FieldOCFPayout] = pct(d, lines["ocf"])
	}
	if fcf != nil && *fcf > 0 && lines["total_debt"] != nil {
		v := math.Round(*lines["total_debt"] / *fcf * 100) / 100
		t.values[FieldDebtToFCF] = &v
	}
	return t, true
}

func pct(a float64, b *float64) *float64 {
	if b == nil || *b == 0 {
		return nil
	}
	v := math.Round(a / *b * 100 * 100) / 100
	return &v
}

// lastFourQuarters is the newest four interim rows when they are consecutive quarters (each
// ending 80 to 100 days after the one before); nil otherwise.
func lastFourQuarters(rows []Row) []Row {
	if len(rows) < 4 {
		return nil
	}
	q := rows[len(rows)-4:]
	for i := 1; i < 4; i++ {
		a, e1 := time.Parse("2006-01-02", q[i-1].PeriodEnd)
		b, e2 := time.Parse("2006-01-02", q[i].PeriodEnd)
		if e1 != nil || e2 != nil {
			return nil
		}
		if d := b.Sub(a).Hours() / 24; d < 80 || d > 100 {
			return nil
		}
	}
	return q
}

func sum4(q []Row, k string) *float64 {
	s := 0.0
	for _, r := range q {
		v := r.Get(k)
		if v == nil {
			return nil
		}
		s += *v
	}
	return &s
}

// vendorTrailing is Eulerpool's TTM ratios as financial_data.yaml states them.
func vendorTrailing(d *eulerpool.Dossier) (trailing, bool) {
	if d == nil {
		return trailing{}, false
	}
	r := d.Ratios
	t := trailing{origin: Origin{Source: "financial_data.yaml ratios", Kind: Vendor, By: "eulerpool", AsOf: cmp.Or(d.SectionsAsOf[eulerpool.SectionQuarterly], d.AsOf)},
		values: map[string]*float64{FieldFCFPayout: r.FCFPayoutRatio, FieldOCFPayout: r.OCFPayoutRatio, FieldDebtToFCF: r.DebtToFCF}}
	if d.TTM != nil {
		t.end = d.TTM.PeriodEnd
	}
	t.origin.Years = 1
	return t, true
}
