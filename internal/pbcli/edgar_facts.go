package pbcli

// edgar_facts.go - pb edgar's per-name work: the filings list, and with --facts the XBRL
// statements (edgar_facts.yaml), with --insiders the Form 4 trades (edgar_insiders.yaml).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/cache"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/edgar"
)

// The files --facts and --insiders write next to edgar.yaml.
const (
	edgarFactsFile    = "edgar_facts.yaml"
	edgarInsidersFile = "edgar_insiders.yaml"
)

// insiderMonths is the Form 4 window, and insiderCap the most forms read for one name.
const (
	insiderMonths = 12
	insiderCap    = 100
)

// InsidersDoc is data/stocks/<T>/edgar_insiders.yaml.
type InsidersDoc struct {
	AsOf   string `yaml:"as_of" json:"as_of"`
	Source string `yaml:"source" json:"source"`
	CIK    int    `yaml:"cik" json:"cik"`
	Name   string `yaml:"name" json:"name"`
	From   string `yaml:"from" json:"from"`
	// FormsRead counts the Form 4s read; Trades are their open-market rows, newest first.
	FormsRead int                  `yaml:"forms_read" json:"forms_read"`
	Summary   InsiderSummary       `yaml:"summary" json:"summary"`
	Trades    []edgar.InsiderTrade `yaml:"trades" json:"trades"`
	Notes     []string             `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// InsiderSummary totals the trades; written whenever the file is (0 is a count).
type InsiderSummary struct {
	Buys       int     `yaml:"buys" json:"buys"`
	Sells      int     `yaml:"sells" json:"sells"`
	PlanSells  int     `yaml:"plan_10b5_1_sells" json:"plan_10b5_1_sells"`
	BuyShares  float64 `yaml:"buy_shares" json:"buy_shares"`
	SellShares float64 `yaml:"sell_shares" json:"sell_shares"`
	// BuyValue and SellValue are shares × price over the trades with a price, in the filer's currency.
	BuyValue  float64 `yaml:"buy_value" json:"buy_value"`
	SellValue float64 `yaml:"sell_value" json:"sell_value"`
}

type edgarWant struct{ ffo, facts, insiders bool }

// edgarResult is one name's run: the filings, and the facts and insiders when asked for.
type edgarResult struct {
	ticker, how string
	doc         EdgarDoc
	facts       *edgar.FactsDoc
	insiders    *InsidersDoc
	files       []string
}

func (r edgarResult) summary() map[string]any {
	out := map[string]any{"ticker": r.ticker, "cik": r.doc.CIK, "name": r.doc.Name, "resolved_by": r.how, "filings": len(r.doc.Filings), "files": r.files}
	if r.doc.Late != nil {
		out["late"] = r.doc.Late
	}
	var flagged int
	for _, f := range r.doc.Filings {
		if len(f.Flags) > 0 {
			flagged++
		}
	}
	out["flagged_filings"] = flagged
	if r.facts != nil {
		out["facts"] = map[string]any{"annual": len(r.facts.Annual), "quarterly": len(r.facts.Quarterly), "gaps": r.facts.Gaps}
	}
	if r.insiders != nil {
		out["insiders"] = r.insiders.Summary
	}
	return out
}

// edgarOne resolves one name and writes its files.
func (e *env) edgarOne(ctx context.Context, cl *edgar.Client, t target, w edgarWant) (edgarResult, error) {
	name := ""
	if t.Item != nil {
		name = t.Item.Name
	}
	reg, how, err := cl.Resolve(ctx, symbolOf(t), name)
	if err != nil {
		return edgarResult{}, err
	}
	sub, err := cl.Submissions(ctx, reg.CIK)
	if err != nil {
		return edgarResult{}, err
	}
	now := e.now().UTC()
	r := edgarResult{ticker: t.Ticker, how: how, doc: edgarDocFrom(sub, now)}
	if how != "ticker" {
		r.doc.Notes = append(r.doc.Notes, "resolved by "+how+": CIK "+strconv.Itoa(reg.CIK)+" "+reg.Name)
	}
	var cf *edgar.CompanyFacts
	var cfErr error
	if w.ffo || w.facts {
		f, err := cl.CompanyFacts(ctx, reg.CIK)
		cf, cfErr = &f, err
	}
	if w.ffo {
		if cfErr != nil {
			r.doc.Notes = append(r.doc.Notes, "company facts unreadable: "+cfErr.Error())
		} else {
			years, notes := edgar.FundsFromOperations(*cf)
			r.doc.Notes = append(r.doc.Notes, notes...)
			for _, y := range years {
				r.doc.FFO = append(r.doc.FFO, EdgarFFO{PeriodEnd: y.PeriodEnd, FFOm: round2v(y.FFO / 1e6)})
			}
			slices.SortFunc(r.doc.FFO, func(a, b EdgarFFO) int { return strings.Compare(b.PeriodEnd, a.PeriodEnd) })
			r.doc.Notes = append(r.doc.Notes, readAFFO(ctx, cl, sub, r.doc.FFO, years)...)
		}
	}
	p, err := e.writeYAML(r.doc, "stocks", t.Ticker, "edgar.yaml")
	if err != nil {
		return edgarResult{}, err
	}
	r.files = append(r.files, p)
	if w.facts {
		var fd edgar.FactsDoc
		switch {
		case errors.Is(cfErr, edgar.ErrNoXBRLFacts):
			fd = edgar.FactsDoc{AsOf: e.today(), Source: "sec edgar xbrl companyfacts", CIK: reg.CIK, Name: reg.Name, Units: edgar.FactsUnits, Gaps: []string{edgar.NoteNoXBRL}}
		case cfErr != nil:
			return edgarResult{}, cfErr
		default:
			fd = cf.Statements(e.today())
			fd.Name = cmpOr(fd.Name, reg.Name)
			fd.CIK = reg.CIK
		}
		p, err := e.writeYAML(fd, "stocks", t.Ticker, edgarFactsFile)
		if err != nil {
			return edgarResult{}, err
		}
		r.facts, r.files = &fd, append(r.files, p)
	}
	if w.insiders {
		d, err := readInsiders(ctx, cl, sub, reg, e.today())
		if err != nil {
			return edgarResult{}, err
		}
		p, err := e.writeYAML(d, "stocks", t.Ticker, edgarInsidersFile)
		if err != nil {
			return edgarResult{}, err
		}
		r.insiders, r.files = &d, append(r.files, p)
	}
	return r, nil
}

// readInsiders reads the Form 4s of the window, newest first, up to insiderCap.
func readInsiders(ctx context.Context, cl *edgar.Client, sub edgar.Submissions, reg edgar.Registrant, today string) (InsidersDoc, error) {
	t, _ := parseDate(today)
	from := t.AddDate(0, -insiderMonths, 0)
	d := InsidersDoc{AsOf: today, Source: "sec edgar form 4", CIK: reg.CIK, Name: cmpOr(sub.Name, reg.Name), From: from.Format("2006-01-02"), Trades: []edgar.InsiderTrade{}}
	forms := sub.Form4s(from)
	if len(forms) > insiderCap {
		d.Notes = append(d.Notes, fmt.Sprintf("%d Form 4s were filed in the window; the newest %d were read", len(forms), insiderCap))
		forms = forms[:insiderCap]
	}
	for _, f := range forms {
		url := edgar.Form4XMLURL(f)
		b, err := cl.CachedDocument(ctx, url)
		if err != nil {
			if ctx.Err() != nil {
				return InsidersDoc{}, err
			}
			d.Notes = append(d.Notes, "unreadable Form 4 "+f.Accession+": "+err.Error())
			continue
		}
		trades, err := edgar.ParseForm4(b, f.Accession, url)
		if err != nil {
			d.Notes = append(d.Notes, err.Error())
			continue
		}
		d.FormsRead++
		d.Trades = append(d.Trades, trades...)
	}
	slices.SortStableFunc(d.Trades, func(a, b edgar.InsiderTrade) int { return strings.Compare(b.Date, a.Date) })
	for _, tr := range d.Trades {
		v := 0.0
		if tr.Price != nil {
			v = tr.Shares * *tr.Price
		}
		if tr.Side == "buy" {
			d.Summary.Buys++
			d.Summary.BuyShares += tr.Shares
			d.Summary.BuyValue += v
		} else {
			d.Summary.Sells++
			d.Summary.SellShares += tr.Shares
			d.Summary.SellValue += v
			if tr.Plan10b51 {
				d.Summary.PlanSells++
			}
		}
	}
	d.Summary.BuyValue, d.Summary.SellValue = round2v(d.Summary.BuyValue), round2v(d.Summary.SellValue)
	if len(forms) == 0 {
		d.Notes = append(d.Notes, "no Form 4 filed since "+d.From)
	}
	return d, nil
}

// edgarDocCache keeps filing documents in pb's raw cache (outside the repository).
func (e *env) edgarDocCache() edgar.DocCache {
	c, err := rawCache()
	if err != nil {
		return nil
	}
	return rawDocCache{c}
}

type rawDocCache struct{ c *cache.Cache }

func (r rawDocCache) Get(url string) ([]byte, bool) {
	b, _, ok := r.c.Get("edgar/" + url)
	return b, ok
}

func (r rawDocCache) Put(url string, body []byte) { _, _ = r.c.Put("edgar/"+url, url, body, nil) }

// factsDocMarkdown is edgar_facts.yaml as a table of the annual rows.
func factsDocMarkdown(ticker string, d edgar.FactsDoc) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## XBRL statements: %s, %s (CIK %d), %s\n\nUnits: %s\n\n", ticker, d.Name, d.CIK, edgarFactsFile, d.Units)
	for _, g := range d.Gaps {
		fmt.Fprintf(&b, "%s: %s\n\n", unavailable, g)
	}
	if len(d.Annual) == 0 {
		return b.String()
	}
	fields := []string{"revenue", "op_income", "net_income", "ocf", "capex", "fcf", "total_debt", "cash", "dividends_paid", "shares", "dps"}
	var rows [][]string
	for _, r := range d.Annual {
		line := []string{strconv.Itoa(r.FiscalYear), r.PeriodEnd, r.Currency}
		for _, f := range fields {
			line = append(line, fnum(r.Field(f)))
		}
		rows = append(rows, line)
	}
	b.WriteString(mdTable(append([]string{"FY", "Period end", "Ccy"}, fields...), rows))
	b.WriteString("\nTags (first present wins, per period):\n")
	for _, f := range append(fields, "net_debt") {
		var ts []string
		for _, s := range d.Tags[f] {
			if s.From == "" {
				ts = append(ts, s.Tag)
				continue
			}
			ts = append(ts, fmt.Sprintf("%s:%s %s..%s", s.Taxonomy, s.Tag, s.From, s.To))
		}
		if len(ts) == 0 {
			ts = []string{unavailable}
		}
		fmt.Fprintf(&b, "- %s: %s\n", f, strings.Join(ts, "; "))
	}
	return b.String()
}

// insidersMarkdown is edgar_insiders.yaml as a table.
func insidersMarkdown(ticker string, d InsidersDoc) string {
	var b strings.Builder
	s := d.Summary
	fmt.Fprintf(&b, "## Insider trades (Form 4, open market): %s since %s\n\n%d buys (%s shares, value %s), %d sells (%s shares, value %s), %d of them under a 10b5-1 plan; %d forms read (%s).\n\n",
		ticker, d.From, s.Buys, fnum(&s.BuyShares), fnum(&s.BuyValue), s.Sells, fnum(&s.SellShares), fnum(&s.SellValue), s.PlanSells, d.FormsRead, edgarInsidersFile)
	if len(d.Trades) > 0 {
		var rows [][]string
		for _, t := range d.Trades {
			plan := "–"
			if t.Plan10b51 {
				plan = "10b5-1"
			}
			rows = append(rows, []string{t.Date, t.Insider, dash(t.Role), t.Side, fnum(&t.Shares), fnum(t.Price), plan, t.Accession})
		}
		b.WriteString(mdTable([]string{"Date", "Insider", "Role", "Side", "Shares", "Price", "Plan", "Accession"}, rows))
	}
	for _, n := range d.Notes {
		b.WriteString("\nNote: " + n + "\n")
	}
	return b.String()
}

// affoYears is how many of the newest FFO years pb edgar looks for AFFO in (pb implied reads three).
const affoYears = 3

// readAFFO fills affo_millions for the newest FFO years whose 10-K states adjusted FFO, read from
// the 10-K's own reconciliation line and scaled against the tagged FFO (edgar.ReadAFFO). AFFO is
// tagged nowhere: a year whose 10-K has no such line stays without it, and the note says so.
func readAFFO(ctx context.Context, cl *edgar.Client, sub edgar.Submissions, ffo []EdgarFFO, years map[string]edgar.FFOYear) []string {
	var notes, none []string
	for i := range ffo[:min(len(ffo), affoYears)] {
		f := &ffo[i]
		end, ok := parseDate(f.PeriodEnd)
		if !ok {
			continue
		}
		k, ok := sub.FiledFor(end)
		if !ok || !strings.HasPrefix(strings.ToUpper(k.Form), edgar.Form10K) || k.DocURL == "" {
			none = append(none, f.PeriodEnd+" (no 10-K listed for the year)")
			continue
		}
		b, err := cl.CachedDocument(ctx, k.DocURL)
		if err != nil {
			none = append(none, f.PeriodEnd+" (the 10-K is unreadable: "+err.Error()+")")
			continue
		}
		v, heading, found := edgar.ReadAFFO(edgar.Text(b), years[f.PeriodEnd].FFO)
		if !found {
			none = append(none, f.PeriodEnd)
			continue
		}
		f.AFFOm = rounded(v/1e6, 2)
		notes = append(notes, fmt.Sprintf("edgar: AFFO for %s read from the 10-K's %q line (%s), scaled against the tagged FFO; a non-GAAP figure as the filer states it", f.PeriodEnd, heading, k.DocURL))
	}
	if len(none) > 0 {
		notes = append(notes, "edgar: no AFFO stated in the 10-K for "+strings.Join(none, ", ")+": affo_millions is left out (a gap, not a zero)")
	}
	return notes
}
