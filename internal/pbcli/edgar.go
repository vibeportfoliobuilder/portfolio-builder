package pbcli

// edgar.go - pb edgar (SEC filings and REIT FFO for US filers), and the human_view.yaml schema
// that a research connector (or the user, or the cited web fallback) fills.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
)

// HumanView is data/stocks/<T>/human_view.yaml: a human analyst's moat and fair value (house
// rule 2), from a research connector, the user's own file or a cited web source. A fund's is
// data/etfs/<T>/human_view.yaml, whose view sits in Fund (funds have no moat or fair value). No agent may
// replace these with its own moat rating or fair value. SourceURL and Summary are set when the
// view was read from the web: the link and a short summary in the agent's own words. Rating is
// the house's own overall label, as it states it ("4 stars", "Buy", "Outperform").
type HumanView struct {
	AsOf   string `yaml:"as_of" json:"as_of"`
	Source string `yaml:"source" json:"source"`
	// BrokerID is the name's instrument id at the broker, for its news feed (a connector's).
	BrokerID string `yaml:"broker_id,omitempty" json:"broker_id,omitempty"`
	// Covered says a human analyst states the moat or fair value. Absent, a file with a moat or a
	// fair value counts as covered; false (a model-only report) never does.
	Covered           *bool     `yaml:"covered,omitempty" json:"covered,omitempty"`
	ReportDate        string    `yaml:"report_date,omitempty" json:"report_date,omitempty"`
	Rating            string    `yaml:"rating,omitempty" json:"rating,omitempty"`
	Moat              string    `yaml:"moat,omitempty" json:"moat,omitempty"`
	MoatTrend         string    `yaml:"moat_trend,omitempty" json:"moat_trend,omitempty"`
	FairValue         float64   `yaml:"fair_value,omitempty" json:"fair_value,omitempty"`
	FairValueCurrency string    `yaml:"fair_value_currency,omitempty" json:"fair_value_currency,omitempty"`
	FairValueAsOf     string    `yaml:"fair_value_as_of,omitempty" json:"fair_value_as_of,omitempty"`
	Uncertainty       string    `yaml:"uncertainty,omitempty" json:"uncertainty,omitempty"`
	CapitalAllocation string    `yaml:"capital_allocation,omitempty" json:"capital_allocation,omitempty"`
	BullCase          []string  `yaml:"bull_case,omitempty" json:"bull_case,omitempty"`
	BearCase          []string  `yaml:"bear_case,omitempty" json:"bear_case,omitempty"`
	CasesAsOf         string    `yaml:"cases_as_of,omitempty" json:"cases_as_of,omitempty"`
	Commentary        []Comment `yaml:"commentary,omitempty" json:"commentary,omitempty"`
	// Coverage is "analyst" or "quantitative". A quantitative report has no analyst moat or fair
	// value: Covered is false, and the model's figures sit only in Quantitative, never in moat/fair_value.
	Coverage      string     `yaml:"coverage,omitempty" json:"coverage,omitempty"`
	Quantitative  *QuantView `yaml:"quantitative,omitempty" json:"quantitative,omitempty"`
	FairValueNote string     `yaml:"fair_value_note,omitempty" json:"fair_value_note,omitempty"`
	MoatTrendNote string     `yaml:"moat_trend_note,omitempty" json:"moat_trend_note,omitempty"`
	SourceURL     string     `yaml:"source_url,omitempty" json:"source_url,omitempty"`
	Summary       string     `yaml:"summary,omitempty" json:"summary,omitempty"`
	// Fund is a fund analyst's view, for data/etfs/<T>/ only. It is filled whoever set the rating:
	// Covered still says whether an analyst did; a model's rating also sits in Quantitative.
	Fund *FundView `yaml:"fund,omitempty" json:"fund,omitempty"`
}

// FundView is a research house's fund rating as stated: the overall (Medalist) rating with its
// date, the People, Process and Parent pillars (often inherited from an analyst-covered share
// class), the star rating, the category and its index, and the sustainability rating.
type FundView struct {
	Medalist       string `yaml:"medalist,omitempty" json:"medalist,omitempty"`
	MedalistAsOf   string `yaml:"medalist_as_of,omitempty" json:"medalist_as_of,omitempty"`
	People         string `yaml:"people,omitempty" json:"people,omitempty"`
	Process        string `yaml:"process,omitempty" json:"process,omitempty"`
	Parent         string `yaml:"parent,omitempty" json:"parent,omitempty"`
	StarRating     int    `yaml:"star_rating,omitempty" json:"star_rating,omitempty"`
	Category       string `yaml:"category,omitempty" json:"category,omitempty"`
	CategoryIndex  string `yaml:"category_index,omitempty" json:"category_index,omitempty"`
	Sustainability string `yaml:"sustainability,omitempty" json:"sustainability,omitempty"`
}

// IsCovered reports a view a human analyst stands behind (see Covered). A fund rating alone never
// implies one: most are a model's, so a fund file is covered only when it says covered: true.
func (h HumanView) IsCovered() bool {
	if h.Covered != nil {
		return *h.Covered
	}
	return h.Moat != "" || h.FairValue > 0
}

// QuantView is a research house's quantitative (model) rating, labelled so: not a human view.
type QuantView struct {
	Rating            string  `yaml:"rating,omitempty" json:"rating,omitempty"`
	Moat              string  `yaml:"moat,omitempty" json:"moat,omitempty"`
	FairValue         float64 `yaml:"fair_value,omitempty" json:"fair_value,omitempty"`
	FairValueCurrency string  `yaml:"fair_value_currency,omitempty" json:"fair_value_currency,omitempty"`
	FairValueAsOf     string  `yaml:"fair_value_as_of,omitempty" json:"fair_value_as_of,omitempty"`
	Uncertainty       string  `yaml:"uncertainty,omitempty" json:"uncertainty,omitempty"`
	FinancialHealth   string  `yaml:"financial_health,omitempty" json:"financial_health,omitempty"`
	Note              string  `yaml:"note" json:"note"`
}

// finite turns NaN or infinity (an absent figure in the decoder) into 0, which omitempty leaves out.
func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// Comment is one titled block of the analyst note, clipped.
type Comment struct {
	Title string `yaml:"title" json:"title"`
	Date  string `yaml:"date,omitempty" json:"date,omitempty"`
	Text  string `yaml:"text" json:"text"`
	// FairValue is the fair value a dated note states, when the writer records it (optional); pb
	// derive takes a newer note's figure over fair_value and keeps the older one as history.
	FairValue         float64 `yaml:"fair_value,omitempty" json:"fair_value,omitempty"`
	FairValueCurrency string  `yaml:"fair_value_currency,omitempty" json:"fair_value_currency,omitempty"`
}

// commentLimit keeps human_view.yaml small: the agents read the headline fields first.
const commentLimit = 1500

func day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

func clipText(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + " …"
}

// EdgarDoc is data/stocks/<T>/edgar.yaml.
type EdgarDoc struct {
	AsOf   string `yaml:"as_of" json:"as_of"`
	Source string `yaml:"source" json:"source"`
	CIK    int    `yaml:"cik" json:"cik"`
	Name   string `yaml:"name" json:"name"`
	SIC    string `yaml:"sic,omitempty" json:"sic,omitempty"`
	FYEnd  string `yaml:"fiscal_year_end,omitempty" json:"fiscal_year_end,omitempty"`
	// Late is set when the next 10-Q or 10-K is past its deadline.
	Late    *EdgarLate    `yaml:"late,omitempty" json:"late,omitempty"`
	Filings []EdgarFiling `yaml:"filings" json:"filings"`
	FFO     []EdgarFFO    `yaml:"ffo,omitempty" json:"ffo,omitempty"`
	Notes   []string      `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// EdgarLate is a periodic report past its deadline. NTFiled is written whenever the block is:
// false is a fact (no notice was filed).
type EdgarLate struct {
	PeriodEnd   string `yaml:"period_end" json:"period_end"`
	Due         string `yaml:"due" json:"due"`
	Form        string `yaml:"form" json:"form"`
	NTFiled     bool   `yaml:"nt_filed" json:"nt_filed"`
	NTAccession string `yaml:"nt_accession,omitempty" json:"nt_accession,omitempty"`
	DueBasis    string `yaml:"due_basis,omitempty" json:"due_basis,omitempty"`
}

// EdgarFiling is one filing with its document and index addresses. Flags are the red-flag 8-K
// items it carries, late_filing for an NT form and amendment for an "/A" (edgar.Filing.Flags).
type EdgarFiling struct {
	Form      string   `yaml:"form" json:"form"`
	Filed     string   `yaml:"filed" json:"filed"`
	Period    string   `yaml:"period,omitempty" json:"period,omitempty"`
	Items     string   `yaml:"items,omitempty" json:"items,omitempty"`
	Flags     []string `yaml:"flags,omitempty" json:"flags,omitempty"`
	Accession string   `yaml:"accession,omitempty" json:"accession,omitempty"`
	URL       string   `yaml:"url" json:"url"`
	Index     string   `yaml:"index_url,omitempty" json:"index_url,omitempty"`
}

// EdgarFFO is one fiscal year's funds from operations, assembled from XBRL tags, in millions of USD.
type EdgarFFO struct {
	PeriodEnd string  `yaml:"period_end" json:"period_end"`
	FFOm      float64 `yaml:"ffo_millions" json:"ffo_millions"`
	// AFFOm is the year's adjusted FFO in millions of USD where a filing states it (optional; read
	// by pb implied for a REIT's cash-flow view).
	AFFOm *float64 `yaml:"affo_millions,omitempty" json:"affo_millions,omitempty"`
}

// redFlagMonths is how far back late-filing notices and red-flag 8-Ks are listed, and
// noticeCap how many notices: they are rare.
const (
	redFlagMonths = 12
	noticeCap     = 5
)

// edgarDocFrom lists what pb edgar keeps from a filer's submissions on asOf (everything but FFO).
func edgarDocFrom(sub edgar.Submissions, asOf time.Time) EdgarDoc {
	doc := EdgarDoc{AsOf: day(asOf), Source: "sec edgar", CIK: sub.CIK, Name: sub.Name, SIC: sub.SICDesc, FYEnd: sub.FYEnd}
	seen := map[string]bool{}
	add := func(fs ...edgar.Filing) {
		for _, f := range fs {
			if seen[f.Accession] {
				continue
			}
			seen[f.Accession] = true
			doc.Filings = append(doc.Filings, EdgarFiling{Form: f.Form, Filed: day(f.Filed), Period: day(f.Period), Items: f.Items,
				Flags: f.Flags(), Accession: f.Accession, URL: f.DocURL, Index: f.IndexURL})
		}
	}
	latest := func(form string) {
		if f, ok := sub.Latest(form); ok {
			add(f)
		}
	}
	from := asOf.AddDate(0, -redFlagMonths, 0)
	latest(edgar.Form10K)
	latest(edgar.FormDEF14A)
	add(sub.Recent(edgar.Form10Q, 3)...)
	// The last five 8-Ks, and every red-flag 8-K a routine stream pushed out of them.
	add(edgar.MergeFilings(sub.Recent(edgar.Form8K, 5), sub.RedFlag8Ks(from))...)
	add(sub.Since(from, noticeCap, edgar.FormNT10K, edgar.FormNT10Q)...)
	domestic := len(filingsOfForm(doc.Filings, edgar.Form10K)) > 0 || len(filingsOfForm(doc.Filings, edgar.Form10Q)) > 0
	if domestic {
		if l, ok := sub.LateReport(asOf); ok {
			doc.Late = &EdgarLate{PeriodEnd: day(l.PeriodEnd), Due: day(l.Due), Form: l.Form, DueBasis: l.DueBasis}
			if l.Notice != nil {
				doc.Late.NTFiled, doc.Late.NTAccession = true, l.Notice.Accession
			}
		}
		return doc
	}
	// A foreign private issuer (an ADR) files a 20-F (40-F from Canada) and 6-Ks instead; an 8-K or
	// a proxy now and then (a registration's) does not make it a domestic filer.
	latest("20-F")
	latest("40-F")
	add(sub.Recent("6-K", 5)...)
	add(sub.Since(from, noticeCap, edgar.FormNT20F)...)
	if len(filingsOfForm(doc.Filings, "20-F")) > 0 || len(filingsOfForm(doc.Filings, "40-F")) > 0 || len(filingsOfForm(doc.Filings, "6-K")) > 0 {
		doc.Notes = append(doc.Notes, "foreign private issuer: the annual report is the 20-F (or 40-F), interim news the 6-K")
	}
	return doc
}

// filingsOfForm keeps the filings of one form, an amendment counting as the form.
func filingsOfForm(fs []EdgarFiling, form string) []EdgarFiling {
	var out []EdgarFiling
	for _, f := range fs {
		if f.Form == form || strings.HasPrefix(f.Form, form+"/") {
			out = append(out, f)
		}
	}
	return out
}

// edgarMarkdown is pb edgar --md: the Red flags first (only when there are any), then the filings.
func edgarMarkdown(ticker string, doc EdgarDoc) string {
	var b strings.Builder
	var flags []string
	if l := doc.Late; l != nil {
		nt := "no NT " + l.Form + " filed"
		if l.NTFiled {
			nt = "NT " + l.Form + " filed (" + l.NTAccession + ")"
		}
		flags = append(flags, fmt.Sprintf("- LATE: the %s for the period ended %s was due %s and is not filed; %s. Basis: %s.", l.Form, l.PeriodEnd, l.Due, nt, l.DueBasis))
	}
	// The flagged filings newest first, after the late block.
	flagged := slices.DeleteFunc(slices.Clone(doc.Filings), func(f EdgarFiling) bool { return len(f.Flags) == 0 })
	slices.SortStableFunc(flagged, func(a, b EdgarFiling) int { return strings.Compare(b.Filed, a.Filed) })
	for _, f := range flagged {
		var what []string
		for _, fl := range f.Flags {
			switch fl {
			case edgar.FlagLateFiling:
				what = append(what, "late-filing notice (Form 12b-25)")
			case edgar.FlagAmendment:
				what = append(what, "amendment")
			default:
				m, _ := edgar.RedFlagMeaning(fl)
				what = append(what, "Item "+fl+" "+m)
			}
		}
		line := fmt.Sprintf("- %s filed %s", f.Form, f.Filed)
		if f.Period != "" {
			line += ", period " + f.Period
		}
		flags = append(flags, fmt.Sprintf("%s, %s: %s. %s", line, f.Accession, strings.Join(what, "; "), f.URL))
	}
	if len(flags) > 0 {
		fmt.Fprintf(&b, "## Red flags: %s\n\n%s\n\n", ticker, strings.Join(flags, "\n"))
	}
	fmt.Fprintf(&b, "## Filings: %s, %s (CIK %d), as of %s\n\n", ticker, doc.Name, doc.CIK, doc.AsOf)
	rows := make([][]string, 0, len(doc.Filings))
	for _, f := range doc.Filings {
		rows = append(rows, []string{f.Form, f.Filed, dash(f.Period), dash(f.Items), dash(strings.Join(f.Flags, ", ")), f.Accession, f.URL})
	}
	b.WriteString(mdTable([]string{"Form", "Filed", "Period", "Items", "Flags", "Accession", "URL"}, rows))
	if len(doc.FFO) > 0 {
		b.WriteString("\nFFO (millions of USD, XBRL): ")
		var ys []string
		for _, y := range doc.FFO {
			s := fmt.Sprintf("%s %.2f", y.PeriodEnd, y.FFOm)
			if y.AFFOm != nil {
				s += fmt.Sprintf(" (AFFO %.2f, from the 10-K)", *y.AFFOm)
			}
			ys = append(ys, s)
		}
		b.WriteString(strings.Join(ys, "; ") + "\n")
	}
	for _, n := range doc.Notes {
		b.WriteString("\nNote: " + n + "\n")
	}
	return b.String()
}

// dash is an empty table cell, shown as one.
func dash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

func edgarCmd(e *env) *cobra.Command {
	var ffo, facts, insiders, watch bool
	c := &cobra.Command{
		Use:   "edgar <TICKER ...> | --watchlist [--facts] [--insiders]",
		Short: "SEC filings (10-K or 20-F/40-F, 10-Qs or 6-Ks, proxy, 8-Ks, red flags), XBRL statements and Form 4 insiders",
		Long: `For SEC filers: US companies and foreign private issuers (20-F, 40-F). A line is resolved to its
filer by ticker and by name (the watchlist's), so a foreign filer is found whatever its ISIN says; a line
that files only with its home regulator is an error line ("not in the SEC's ticker map").

Writes data/stocks/<T>/edgar.yaml: the latest 10-K, the last three 10-Qs, the latest DEF 14A, the last
five 8-Ks plus any red-flag 8-K and any late-filing notice of the last 12 months, with their document
and index URLs (open one with pb fetch-url; the index lists the exhibits). A foreign filer's 20-F or
40-F, its last five 6-Ks and any NT 20-F are listed instead.

Red-flag 8-K items: 1.03 bankruptcy or receivership; 2.06 material impairment; 3.01 delisting notice
or failure to meet a listing standard; 4.01 change of the certifying accountant; 4.02 non-reliance on
previously issued financial statements (a restatement); 5.02 departure or appointment of a director
or officer. Each filing's flags name those items, late_filing for an NT 10-K / NT 10-Q / NT 20-F, and
amendment for an "/A". A late block says the next 10-Q or 10-K is past its deadline (by the filer
category EDGAR states, else the longest; an NT form extends a 10-Q by 5 days and a 10-K by 15).
--md prints a Red flags section first when there are any, then the filings.

--facts also writes data/stocks/<T>/edgar_facts.yaml from the XBRL companyfacts document (1 request):
annual and quarterly rows of revenue, op_income, net_income, ocf, capex, fcf (ocf - capex), total_debt,
cash, net_debt (total_debt - cash), dividends_paid, shares and dps, in millions of the row's currency
(dps per share). Each field has one tag list (us-gaap, then ifrs-full for a 20-F or 40-F filer); per
period the first tag present wins, and tags: names it. dps is CommonStockDividendsPerShareDeclared
(else ...CashPaid): every fiscal year tagged, for the dividend streaks. A filer with no XBRL facts gets
a file whose gaps: says so (DATA UNAVAILABLE from the SEC), never zeros.

--insiders also writes data/stocks/<T>/edgar_insiders.yaml: the open-market purchases (code P) and
sales (code S) on the Form 4s filed in the last 12 months (insider, role, date, shares, price, shares
after), each sale marked plan_10b5_1 when the form says it was made under a Rule 10b5-1 plan. One
request per Form 4 (at most 100 a name, newest first); a filed form is cached and never asked again.

--ffo (default on for REITs in financial_data.yaml) assembles annual FFO from the company's XBRL
facts; pb derive then judges a REIT's payout on FFO. For the newest three years it also reads AFFO
(affo_millions) from the 10-K's own reconciliation line when the 10-K states one, scaled against the
tagged FFO; a 10-K without that line leaves the year without AFFO, and a note says so.

No credential. The SEC's fair-access rules: a declared User-Agent with a contact (SEC_USER_AGENT
overrides the default; never a browser's), at most 10 requests a second.
Examples:
  pb edgar KO --md
  pb edgar --watchlist --facts
  pb edgar KO --insiders --md`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if watch && len(args) > 0 {
				return fmt.Errorf("give tickers or --watchlist, not both")
			}
			ts, err := e.targets(args, watch, kindStock)
			if err != nil {
				return err
			}
			cl := edgar.New(nil)
			if docs := e.edgarDocCache(); docs != nil {
				cl.Docs = docs
			}
			var names []edgarResult
			var errs []string
			var md strings.Builder
			for _, t := range ts {
				want := ffo
				if !cmd.Flags().Changed("ffo") {
					want = e.isREIT(t.Ticker)
				}
				r, err := e.edgarOne(cmd.Context(), cl, t, edgarWant{ffo: want, facts: facts, insiders: insiders})
				if err != nil {
					if errors.Is(err, edgar.ErrNotARegistrant) {
						err = fmt.Errorf("%w: no SEC filer found by ticker or name (a line that files only with its home regulator has no EDGAR filings)", err)
					}
					if len(ts) == 1 {
						return err
					}
					errs = append(errs, t.Ticker+": "+err.Error())
					continue
				}
				names = append(names, r)
				if e.md {
					md.WriteString(edgarMarkdown(t.Ticker, r.doc))
					if r.facts != nil {
						md.WriteString("\n" + factsDocMarkdown(t.Ticker, *r.facts))
					}
					if r.insiders != nil {
						md.WriteString("\n" + insidersMarkdown(t.Ticker, *r.insiders))
					}
				}
			}
			if e.md {
				if len(errs) > 0 {
					md.WriteString("\nErrors:\n- " + strings.Join(errs, "\n- ") + "\n")
				}
				_, err = fmt.Fprint(e.out, md.String())
				return err
			}
			// One name with neither flag prints its edgar.yaml, as it always has.
			if len(ts) == 1 && !watch && !facts && !insiders {
				return e.printJSON(names[0].doc)
			}
			out := make([]map[string]any, 0, len(names))
			for _, r := range names {
				out = append(out, r.summary())
			}
			return e.printJSON(map[string]any{"names": out, "errors": errs})
		},
	}
	c.Flags().BoolVar(&ffo, "ffo", false, "assemble annual FFO from XBRL (default: on when the name is a REIT)")
	c.Flags().BoolVar(&facts, "facts", false, "also write edgar_facts.yaml: XBRL statements and dividends per share")
	c.Flags().BoolVar(&insiders, "insiders", false, "also write edgar_insiders.yaml: the last 12 months' open-market Form 4 trades")
	c.Flags().BoolVar(&watch, "watchlist", false, "every stock in data/watchlist.yaml")
	return c
}
