package pbcli

import (
	"strings"
	"testing"
)

const brokenYAML = "a: [1, 2\nb: }\n"

// A file that is there but broken is named as broken: it is never "missing", and another source never
// takes its place without a word.
func TestABrokenFileIsNamed(t *testing.T) {
	watch := "as_of: x\nsource: t\nitems:\n  - {ticker: TDDD, kind: stock}\n  - {ticker: TEEE, kind: stock}\n  - {ticker: TFFF, kind: stock}\n"
	good := "currency: XTS\nunits: millions\nyears:\n- {fiscal_year: 2029, period_end: \"2029-12-31\", statements: {revenue: 100, op_income: 20, fcf: 10}}\n- {fiscal_year: 2030, period_end: \"2030-12-31\", statements: {revenue: 110, op_income: 22, fcf: 11}}\n"
	data := t.TempDir()
	writeData(t, data, map[string]string{"watchlist.yaml": watch, "stocks/TDDD/derived.yaml": "yield_pct: 5\n", "stocks/TEEE/derived.yaml": brokenYAML})
	want := "| TDDD | 5 |\n| TEEE | derived.yaml cannot be read |\n| TFFF | no derived.yaml |"
	if md := run(t, data, "get", "--watchlist", "derived.yaml", "yield_pct", "--md"); !strings.Contains(md, want) {
		t.Errorf("%s", md)
	}
	for _, tc := range []struct {
		what  string
		files map[string]string
		want  []string
	}{
		{"nothing broken", map[string]string{"financial_data.yaml": good}, nil},
		{"the broker's", map[string]string{"financial_data.yaml": good, "broker.yaml": brokenYAML}, []string{"broker.yaml"}},
		{"the SEC's", map[string]string{"financial_data.yaml": good, "edgar_facts.yaml": brokenYAML}, []string{"edgar_facts.yaml"}},
		{"a field of the wrong type", map[string]string{"financial_data.yaml": good, "edgar_facts.yaml": "as_of: x\nannual: 7\n"}, []string{"edgar_facts.yaml"}},
		{"Eulerpool's", map[string]string{"financial_data.yaml": brokenYAML}, []string{"financial_data.yaml"}},
		{"all three", map[string]string{"financial_data.yaml": brokenYAML, "broker.yaml": brokenYAML, "edgar_facts.yaml": brokenYAML}, []string{"financial_data.yaml", "broker.yaml", "edgar_facts.yaml"}},
	} {
		data := t.TempDir()
		files := map[string]string{}
		for f, body := range tc.files {
			files["stocks/TDDD/"+f] = body
		}
		writeData(t, data, files)
		for _, args := range [][]string{{"facts", "TDDD"}, {"facts", "TDDD", "--md"}, {"get", "TDDD", "--merged", "notes", "--md"}} {
			out, _ := runAny(t, data, args...) // with no good file left, --merged says it in its error
			for _, f := range []string{"financial_data.yaml", "broker.yaml", "edgar_facts.yaml"} {
				named := strings.Contains(out, f+" is not used: ")
				if named != strings.Contains(" "+strings.Join(tc.want, " ")+" ", " "+f+" ") {
					t.Errorf("%s, %v: %s named %v\n%s", tc.what, args, f, named, out)
				}
			}
		}
		if out := run(t, data, "facts", "TDDD"); tc.files["financial_data.yaml"] == brokenYAML && strings.Contains(out, "no stocks/TDDD/financial_data.yaml") {
			t.Errorf("%s: a broken file is called missing\n%s", tc.what, out)
		}
	}
}

// Eulerpool's file with one odd field still gives the facts when it is the only one, and is then not called unused.
func TestAnOddFieldAloneKeepsTheFile(t *testing.T) {
	data := t.TempDir()
	writeData(t, data, map[string]string{"stocks/TDDD/financial_data.yaml": "currency: XTS\nshares: seven\nyears:\n- {fiscal_year: 2030, statements: {revenue: 110, op_income: 22, fcf: 11}}\n"})
	if out := run(t, data, "facts", "TDDD", "--md"); !strings.Contains(out, "110") || strings.Contains(out, brokenMark) {
		t.Errorf("%s", out)
	}
	// Beside the SEC's rows the merge cannot use it, and that is said.
	writeData(t, data, map[string]string{"stocks/TDDD/edgar_facts.yaml": "as_of: \"2031-01-05\"\nannual:\n- {fiscal_year: 2030, period_end: \"2030-12-31\", currency: XTS, revenue: 120000000}\n"})
	if out := run(t, data, "facts", "TDDD", "--md"); !strings.Contains(out, "financial_data.yaml"+brokenMark) {
		t.Errorf("%s", out)
	}
}

// pb derive says it too, also when Eulerpool's is the only file left.
func TestDeriveNamesABrokenFile(t *testing.T) {
	data := t.TempDir()
	writeData(t, data, map[string]string{"watchlist.yaml": "as_of: x\nsource: t\nitems:\n  - {ticker: TDDD, kind: stock}\n",
		"stocks/TDDD/financial_data.yaml": impliedFinancial, "stocks/TDDD/edgar_facts.yaml": brokenYAML, "stocks/TDDD/edgar.yaml": brokenYAML, "stocks/TDDD/human_view.yaml": brokenYAML})
	run(t, data, "derive", "TDDD")
	out := run(t, data, "get", "TDDD", "derived.yaml", "data_gaps")
	for _, f := range []string{"edgar_facts.yaml", "edgar.yaml", "human_view.yaml"} {
		if strings.Count(out, " "+f+" is not used: ") != 1 {
			t.Errorf("%s: %s", f, out)
		}
	}
}
