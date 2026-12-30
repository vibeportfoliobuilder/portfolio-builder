package pbcli

// facts_judge.go - the gate tests of pb facts over every source of a name: one source and one currency
// per test, the newest reported year only, and a word for what a yes or no would hide.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// The results of a gate test, besides unavailable.
const (
	resultPass     = "PASS"
	resultFail     = "FAIL"
	resultDisputed = "DISPUTED"
	resultNA       = "NOT APPLICABLE"
)

// notForBanks are the tests on free cash flow and debt: deposits and loans run through both, so for
// a bank or an insurer they say nothing.
var notForBanks = []string{"gate1_profitable", "gate1_cash_vs_debt", "gate2_rule_of_40"}

// dropZeros takes a stored 0 for a figure the source lacks: a listed company with exactly none of these
// is rarer than a vendor's empty cell. The names dropped are kept for the note.
func (y *factYear) dropZeros() {
	for _, f := range factFields {
		if p := f.at(y); *p != nil && **p == 0 {
			*p = nil
			y.zeros = append(y.zeros, f.name)
		}
	}
	if y.DPS == nil {
		y.DPSSource = ""
	}
	y.margins()
}

// zeroNotes names the printed figures that are missing because a source stores a 0.
func zeroNotes(printed []factYear, srcs []factSource) []string {
	var out []string
	for i := range printed {
		y := &printed[i]
		for _, s := range srcs {
			for _, r := range s.rows {
				if !samePeriod(*y, r) {
					continue
				}
				for _, f := range factFields {
					if f.name != "dps" && *f.at(y) == nil && slices.Contains(r.zeros, f.name) { // a dps of 0 is often a company that pays none
						out = append(out, fmt.Sprintf("FY%d %s is stored as 0 in %s: treated as missing", y.FY, f.name, r.Source))
					}
				}
			}
		}
	}
	return out
}

// upTo is the source's rows to the latest year, in that year's currency; nil when it has no row for it.
func (s factSource) upTo(latest factYear) []factYear {
	k := slices.IndexFunc(s.rows, func(r factYear) bool { return samePeriod(r, latest) })
	if k < 0 {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(s.rows[:k+1]), func(r factYear) bool { return r.ccy != s.rows[k].ccy })
}

// judge computes the gates for the latest year with a revenue: each test on the first source that has all
// its lines, DISPUTED when another source in the same currency would change the result.
func judge(srcs []factSource, all []factYear, financial bool) map[string]factGate {
	latest := all[len(all)-1]
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Revenue != nil {
			latest = all[i]
			break
		}
	}
	type answer struct {
		rows  []factYear
		gates map[string]factGate
	}
	var as []answer
	for _, s := range srcs {
		rows := s.upTo(latest)
		if len(rows) == 0 {
			continue
		}
		ttm := s.ttm
		if ttm != nil && ttm.PeriodEnd != "" && ttm.PeriodEnd < rows[len(rows)-1].PeriodEnd {
			ttm = nil // older than the year it would stand for
		}
		as = append(as, answer{rows, gates(rows, ttm)})
	}
	out := map[string]factGate{}
	passed, count := 0, map[string]int{}
	for _, k := range []string{"gate1_revenue_cagr_3y_pct", "gate1_profitable", "gate1_cash_vs_debt", "gate2_rule_of_40"} {
		i := max(0, slices.IndexFunc(as, func(a answer) bool { return a.gates[k].Passed != nil }))
		g := as[i].gates[k]
		last := as[i].rows[len(as[i].rows)-1]
		if len(srcs) > 1 {
			g.Currency = last.ccy
		}
		switch {
		case financial && slices.Contains(notForBanks, k):
			g = factGate{Test: g.Test, Result: resultNA, Source: "derived.yaml rules.financial",
				Note: "a bank, insurer or other lender: its cash flow and debt are its business, so the test says nothing"}
		case g.Passed == nil:
			g.Result = unavailable
		default:
			g.Result = resultFail
			if *g.Passed {
				g.Result = resultPass
			}
			var against []string
			for j, o := range as {
				if j == i || o.rows[len(o.rows)-1].ccy != last.ccy {
					continue
				}
				alt := o.gates[k]
				if alt.Passed == nil && slices.Contains(notForBanks[:2], k) {
					alt = gates(withFigures(as[i].rows, o.rows[len(o.rows)-1]), nil)[k]
				}
				if alt.Passed != nil && *alt.Passed != *g.Passed {
					against = append(against, fmt.Sprintf("%s gives %s", o.rows[len(o.rows)-1].Source, cell(alt.Parts)))
				}
			}
			if len(against) > 0 {
				g.Passed, g.Result = nil, resultDisputed
				g.Note = strings.TrimPrefix(g.Note+"; another source changes the result: "+strings.Join(against, "; "), "; ")
			}
		}
		out[k] = g
		if k != "gate2_rule_of_40" {
			count[g.Result]++
			if g.Result == resultPass {
				passed++
			}
		}
	}
	n := float64(passed)
	t := factGate{Value: &n, Test: "passed of the three tests above (2 of 3 passes gate 1)", Source: "computed: the three gate1_ tests",
		Parts: map[string]any{"passed": passed, "known": count[resultPass] + count[resultFail]}}
	for _, x := range []struct{ part, result string }{{"disputed", resultDisputed}, {"not_applicable", resultNA}} {
		if c := count[x.result]; c > 0 {
			t.Parts[x.part] = c
		}
	}
	out["gate1_tests"] = t
	return out
}

// withFigures is the rows with the newest year's cash flow, operating income and debt taken from
// another source where it has them: whether that figure alone would change a test.
func withFigures(rows []factYear, o factYear) []factYear {
	rows = slices.Clone(rows)
	y := &rows[len(rows)-1]
	y.FCF, y.OpIncome, y.Debt = cmp.Or(o.FCF, y.FCF), cmp.Or(o.OpIncome, y.OpIncome), cmp.Or(o.Debt, y.Debt)
	y.margins()
	return rows
}

// isFinancial reads derived.yaml's rules.financial.
func (e *env) isFinancial(t string) bool {
	v, err := e.readUnder("stocks/" + t + "/derived.yaml")
	if err != nil {
		return false
	}
	b, _ := dig(v, "rules.financial").(bool)
	return b
}
