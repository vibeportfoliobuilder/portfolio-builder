package pbcli

// facts_fill_test.go - pb facts over three made-up sources: a connector in ones without an operating
// income, the SEC in millions, Eulerpool in millions with the balance sheet. A figure one lacks comes
// from the next, labelled, in one unit; a ratio never mixes two sources; another currency fills nothing.

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// yearRow is one fiscal year of a made-up source; a nil figure is left out.
type yearRow struct {
	fy     int
	end    string // default <fy>-12-31
	fields string
}

func (y yearRow) endDay() string {
	if y.end != "" {
		return y.end
	}
	return fmt.Sprintf("%d-12-31", y.fy)
}

func connectorFile(units, ccy string, ys ...yearRow) string {
	s := "as_of: \"2030-03-01\"\nsource: Test Broker\nstatements:\n  source: Test Connector\n  units: " + units + "\n  annual:\n"
	for _, y := range ys {
		s += fmt.Sprintf("  - {period_end: %q, fiscal_year: %d, currency: %s, %s}\n", y.endDay(), y.fy, ccy, y.fields)
	}
	return s
}

func secFile(ccy string, ys ...yearRow) string {
	s := "as_of: \"2030-03-01\"\nsource: sec edgar xbrl companyfacts\nannual:\n"
	for _, y := range ys {
		s += fmt.Sprintf("- {period_end: %q, fiscal_year: %d, currency: %s, %s}\n", y.endDay(), y.fy, ccy, y.fields)
	}
	return s
}

func vendorFile(ccy string, ys ...yearRow) string {
	s := "as_of: \"2030-03-01\"\nsource: eulerpool\nisin: XX0000000012\ncurrency: " + ccy + "\nunits: Monetary amounts in millions.\nyears:\n"
	for _, y := range ys {
		s += fmt.Sprintf("- {fiscal_year: %d, period_end: %q, statements: {%s}}\n", y.fy, y.endDay(), y.fields)
	}
	return s
}

// mergedFactsOf runs pb facts on the files given for one made-up stock.
func mergedFactsOf(t *testing.T, files map[string]string, args ...string) (factsDoc, string) {
	t.Helper()
	data := t.TempDir()
	for name, body := range files {
		writeFile(t, filepath.Join(data, "stocks", "TSTX", name), body)
	}
	var docs []factsDoc
	out := run(t, data, append([]string{"facts", "TSTX"}, args...)...)
	if err := yaml.Unmarshal([]byte(out), &docs); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return docs[0], run(t, data, append([]string{"facts", "TSTX", "--md"}, args...)...)
}

func years4(f func(i int) string) []yearRow {
	var out []yearRow
	for i := range 4 {
		out = append(out, yearRow{fy: 2026 + i, fields: f(i)})
	}
	return out
}

func TestAMissingFigureComesFromTheNextSource(t *testing.T) {
	d, md := mergedFactsOf(t, map[string]string{
		"broker.yaml": connectorFile("ones", "XTS", years4(func(i int) string { return fmt.Sprintf("revenue: %d.0e+9, fcf: 2.5e+8", 1+i) })...),
		"edgar_facts.yaml": secFile("XTS", years4(func(i int) string {
			return fmt.Sprintf("revenue: %d, op_income: 400, cash: 30, total_debt: 70, dps: 1.5", 2000*(1+i))
		})...),
		"financial_data.yaml": vendorFile("XTS", years4(func(i int) string {
			return "revenue: 999, op_income: 401, diluted_shares: 50, cash_and_st_inv: 90, total_debt: 80"
		})...),
	}, "--years", "4")
	y := d.Years[3]
	if d.MergedFrom == nil || d.MergedFrom.Kind != "connector" || !strings.HasPrefix(d.Units, "millions") || d.Currency != "XTS" {
		t.Fatalf("%+v", d)
	}
	// The connector's ones and the others' millions come out in one unit.
	if *y.Revenue != 4000 || *y.FCF != 250 || *y.OpIncome != 400 || *y.Shares != 50 || *y.DPS != 1.5 {
		t.Errorf("row %+v", y)
	}
	// A balance figure comes from the SEC last: Eulerpool's cash holds the short-term investments.
	if *y.Cash != 90 || *y.Debt != 80 {
		t.Errorf("cash %v debt %v", *y.Cash, *y.Debt)
	}
	// 400 / 8000 of the SEC's own revenue, never 400 / 4000 across two sources.
	if *y.OpMarginPct != 5 || *y.FCFMarginPc != 6.25 {
		t.Errorf("margins %v %v", *y.OpMarginPct, *y.FCFMarginPc)
	}
	for f, want := range map[string]string{"op_income": "edgar_facts.yaml annual[period_end=2029-12-31].op_income (millions of XTS)", "dps": "edgar_facts.yaml annual[period_end=2029-12-31].dps (per share, XTS)",
		"cash_and_st_inv": "financial_data.yaml years[fiscal_year=2029].statements.cash_and_st_inv (millions of XTS)", "diluted_shares": "financial_data.yaml years[fiscal_year=2029].statements.diluted_shares (millions of shares)"} {
		if y.Filled[f] != want {
			t.Errorf("%s filled %q, want %q", f, y.Filled[f], want)
		}
	}
	if y.Filled["revenue"] != "" {
		t.Error("the row's own revenue is marked as filled")
	}
	if !strings.Contains(md, "| 2029 | 4000 | 400 S | 5 | 250 | 6.25 | 50 E | 1.5 S | 90 E | 80 E |") || !strings.Contains(md, "S = edgar_facts.yaml annual") {
		t.Errorf("md\n%s", md)
	}
}

// A year the first source lacks is the next source's row; the newest year counts, whoever has it.
func TestAMissingYearComesFromTheNextSource(t *testing.T) {
	d, _ := mergedFactsOf(t, map[string]string{
		"broker.yaml":         connectorFile("millions", "XTS", years4(func(i int) string { return "revenue: 10" })...),
		"financial_data.yaml": vendorFile("XTS", yearRow{fy: 2025, fields: "revenue: 9"}, yearRow{fy: 2030, end: "2030-12-28", fields: "revenue: 11"}),
	}, "--years", "10")
	var got []string
	for _, y := range d.Years {
		got = append(got, fmt.Sprintf("%d %s", y.FY, strings.Fields(y.Source)[0]))
	}
	if strings.Join(got, ", ") != "2025 financial_data.yaml, 2026 broker.yaml, 2027 broker.yaml, 2028 broker.yaml, 2029 broker.yaml, 2030 financial_data.yaml" {
		t.Errorf("%v", got)
	}
}

func TestAnotherCurrencyFillsNothing(t *testing.T) {
	d, _ := mergedFactsOf(t, map[string]string{
		"broker.yaml":         connectorFile("millions", "XTS", years4(func(i int) string { return "revenue: 10" })...),
		"financial_data.yaml": vendorFile("USD", years4(func(i int) string { return "revenue: 5, op_income: 1, total_debt: 3" })...),
	})
	if y := d.Years[3]; y.OpIncome != nil || y.Debt != nil || len(y.Filled) != 0 {
		t.Errorf("%+v", y)
	}
	if len(d.Notes) != 1 || !strings.Contains(d.Notes[0], "is in USD") {
		t.Errorf("notes %q", d.Notes)
	}
}

// Rows in a scale nobody states cannot be converted: they give way to a source that says it.
func TestAScaleNotStatedIsNotMixed(t *testing.T) {
	conn := strings.Replace(connectorFile("millions", "XTS", years4(func(i int) string { return "revenue: 123456" })...), "  units: millions\n", "", 1)
	d, _ := mergedFactsOf(t, map[string]string{"broker.yaml": conn,
		"financial_data.yaml": vendorFile("XTS", years4(func(i int) string { return "revenue: 12, op_income: 2" })...)})
	if *d.Years[3].Revenue != 12 || len(d.Notes) != 1 || !strings.Contains(d.Notes[0], "does not state its units") {
		t.Errorf("%+v %q", d.Years[3], d.Notes)
	}
	d, _ = mergedFactsOf(t, map[string]string{"broker.yaml": conn})
	if *d.Years[3].Revenue != 123456 || !strings.HasPrefix(d.Units, "not stated") {
		t.Errorf("%+v", d)
	}
}

// The SEC's cash has no short-term investments: alone, it is shown and says so.
func TestTheSECsCashSaysWhatItLeavesOut(t *testing.T) {
	d, _ := mergedFactsOf(t, map[string]string{"edgar_facts.yaml": secFile("XTS", years4(func(i int) string { return "revenue: 10, cash: 5, total_debt: 9" })...)})
	if y := d.Years[3]; y.Cash == nil || *y.Cash != 5 || !strings.Contains(y.Filled["cash_and_st_inv"], "without short-term investments") {
		t.Errorf("%+v", y)
	}
}
