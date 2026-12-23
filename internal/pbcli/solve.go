package pbcli

// solve.go - pb portfolio solve <inputs.yaml>: the weights that hold every linear rule of
// pb portfolio check, closest to the builder's targets (rules.Solve), then the check on them.

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/rules"
)

// solveInputs is what a solve reads beside the allocation fields: the goal, the floor of every
// line, and each line's target and range.
type solveInputs struct {
	Goal   string   `yaml:"goal,omitempty"`
	MinPct *float64 `yaml:"min_pct,omitempty"`
	Lines  []struct {
		Ticker       string   `yaml:"ticker"`
		WeightPct    *float64 `yaml:"weight_pct,omitempty"`
		rules.Bounds `yaml:",inline"`
	} `yaml:"lines"`
}

func solveCmd(e *env) *cobra.Command {
	var goal, out string
	var minPct, margin float64
	c := &cobra.Command{
		Use:   "solve <inputs.yaml>",
		Short: "The weights that pass every linear check rule, closest to your targets (or the limits that conflict)",
		Long: `Reads an allocation whose lines carry targets and ranges instead of final weights, fills each line
from data/ exactly as pb portfolio check does, and computes (a linear programme, no model) the weights
that hold every rule of the check that is linear in the weights:
  - weight_cap_pct (per stock), etf_min_pct / etf_max_pct (the fund share), income_cap_pct (income per
    stock), etf_income_cap_pct (per fund), moonshot_income_cap_pct, currency_income_cap_pct,
    income_groups (min_pct / max_pct of the net income), price_growth_pct (with
    price_growth_tolerance_pct), and growth_after_10 (income-weighted dividend growth above the mix's
    inflation);
  - each line's own min_pct / max_pct, and the file's min_pct (or --min-pct) for a line with no min_pct.
An unset strategy key holds nothing (it is listed under limits only when set). The answer is the mix
closest to the targets (least total absolute deviation, in percentage points), then the goal
(goal: or --goal: net_yield, the default; price_growth; none), then the smallest largest deviation;
the same inputs always give the same weights. Every checked limit is kept --margin percentage points
inside its bound, so the weights (two decimals, adding to 100) still pass the check's rounding.
Not held, and judged by the check run on the answer: fees, yoc_year_10, currency_match, withholding,
excluded_in_funds, the switch, and any rule a connector registers.
When the limits cannot hold together: status infeasible and conflicts, a minimal set of limits that
cannot all hold, each with the value it would need (every other limit as it is), or a note that
moving it alone is not enough.
Inputs (YAML; every field of an allocation line is read as pb portfolio check reads it):
  goal: net_yield          # optional
  min_pct: 2               # optional: the floor of every line with no min_pct
  lines:
    - {ticker: TSTA, kind: stock, target_pct: 8, min_pct: 4, max_pct: 10}
    - {ticker: TETA, kind: etf_dist, target_pct: 30}
    - {ticker: TSTB, weight_pct: 6}   # weight_pct is the target when target_pct is absent
A line's yield names its source (yield_source); an unknown yield is DATA UNAVAILABLE and solved as
paying nothing. --out writes the solved allocation (the input's lines and fields, weight_pct set),
which pb portfolio check reads. The output: status, goal, the lines, every limit held (binding: true
where it decides the answer), not_modelled, conflicts, and check: the rules of pb portfolio check on
the answer.
Example:
  pb portfolio solve data/runs/<date>/solve_balanced.yaml --out data/runs/<date>/allocation_balanced.yaml --md`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			var a rules.Allocation
			var in solveInputs
			if err := yaml.Unmarshal(b, &a); err != nil {
				return fmt.Errorf("%s: %w", args[0], err)
			}
			if err := yaml.Unmarshal(b, &in); err != nil {
				return fmt.Errorf("%s: %w", args[0], err)
			}
			o := rules.SolveOptions{Goal: in.Goal, MinPct: in.MinPct, MarginPct: margin}
			if cmd.Flags().Changed("goal") {
				o.Goal = goal
			}
			if o.Goal != "" && !slices.Contains([]string{rules.GoalNetYield, rules.GoalPriceGrowth, rules.GoalNone}, o.Goal) {
				return fmt.Errorf("goal %q: use net_yield, price_growth or none", o.Goal)
			}
			if cmd.Flags().Changed("min-pct") {
				o.MinPct = &minPct
			}
			bounds := make([]rules.Bounds, len(a.Lines))
			for i, l := range in.Lines {
				bounds[i] = l.Bounds
				if bounds[i].TargetPct == nil && l.WeightPct != nil && *l.WeightPct > 0 {
					bounds[i].TargetPct = l.WeightPct
				}
			}
			stated := slices.Clone(a.Lines)
			cp := a
			cp.Lines = slices.Clone(a.Lines)
			filled := e.fill(cp)
			res := rules.Solve(filled, bounds, o)
			for i := range res.Lines {
				res.Lines[i].YieldSource = yieldSource(stated[i], filled.Lines[i])
			}
			doc := map[string]any{"as_of": e.today(), "inputs": args[0], "solve": res}
			var check []rules.Rule
			if res.Status == "optimal" {
				sol := a
				sol.Lines = slices.Clone(stated)
				for i := range sol.Lines {
					sol.Lines[i].WeightPct = res.Lines[i].WeightPct
				}
				probe := sol
				probe.Lines = slices.Clone(sol.Lines) // fill writes into the lines it is given
				_, r := e.checkAllocation(probe)
				check = r.Rules
				doc["check"] = check
				if out != "" {
					y, err := docfmt.MarshalYAML(sol)
					if err != nil {
						return err
					}
					if err := writeOutFile(out, y); err != nil {
						return err
					}
					doc["allocation"] = out
				}
			}
			if e.md {
				return e.solveMD(res, check, out)
			}
			return e.printJSON(doc)
		},
	}
	c.Flags().StringVar(&goal, "goal", "", "after the targets, rank by net_yield (default), price_growth or none")
	c.Flags().Float64Var(&minPct, "min-pct", 0, "the floor of every line with no min_pct (default: the file's min_pct, else none)")
	c.Flags().Float64Var(&margin, "margin", rules.DefaultMarginPct, "keep every checked limit this many percentage points inside its bound")
	c.Flags().StringVar(&out, "out", "", "write the solved allocation here (for pb portfolio check)")
	return c
}

// yieldSource names where a line's yield came from, as fill read it.
func yieldSource(stated, filled rules.Line) string {
	dir := dirName(filled.Ticker)
	switch {
	case filled.Kind == rules.KindETFAcc:
		return "accumulating fund: no distribution"
	case stated.YieldPct != nil:
		return "the inputs: yield_pct"
	case filled.YieldPct == nil:
		return unavailable
	case filled.IsETF():
		return "data/etfs/" + dir + "/broker.yaml: fund.yield_pct"
	}
	return "data/stocks/" + dir + "/derived.yaml: yield_pct"
}

func (e *env) solveMD(r rules.SolveResult, check []rules.Rule, out string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "## Portfolio solve: %s\n\nGoal: %s.\n\n", r.Status, r.Goal)
	if r.Status == "optimal" {
		fmt.Fprintf(&b, "Net yield %s%% · price growth %s%% · deviation from the targets %s pp · margin %g pp\n\n",
			num(r.NetYieldPct, 4), num(r.PriceGrowthPct, 2), num(r.DeviationPct, 2), r.MarginPct)
	}
	var rows [][]string
	for _, l := range r.Lines {
		ny := num(l.NetYieldPct, 2)
		if l.NetYieldPct == nil {
			ny = unavailable
		}
		w := fmt.Sprintf("%.2f", l.WeightPct)
		if r.Status != "optimal" {
			w = "–"
		}
		rows = append(rows, []string{l.Ticker, l.Kind, num(l.TargetPct, 2), num(l.MinPct, 2), num(l.MaxPct, 2), w, ny,
			fmt.Sprintf("%g", l.PriceGrowthPct), l.YieldSource, strings.Join(l.Notes, "; ")})
	}
	b.WriteString(mdTable([]string{"Ticker", "Kind", "Target %", "Min %", "Max %", "Weight %", "Net yield %", "Price growth %", "Yield source", "Notes"}, rows))
	rows = nil
	for _, l := range r.Limits {
		bind := ""
		if l.Binding {
			bind = "binding"
		}
		rows = append(rows, []string{l.Rule, l.Key, fmt.Sprintf("%g", l.Value), bind})
	}
	b.WriteString("\nLimits held:\n\n" + mdTable([]string{"Rule", "Key", "Value", "At the answer"}, rows))
	if len(r.Conflicts) > 0 {
		rows = nil
		for _, c := range r.Conflicts {
			rows = append(rows, []string{c.Rule, c.Key, fmt.Sprintf("%g", c.Value), num(c.Needs, 2), c.Note})
		}
		b.WriteString("\nThese limits cannot all hold (a minimal set):\n\n" + mdTable([]string{"Rule", "Key", "Value", "Would need", "Note"}, rows))
	}
	if len(check) > 0 {
		rows = nil
		for _, x := range check {
			rows = append(rows, []string{x.Name, x.Status, x.Detail})
		}
		b.WriteString("\npb portfolio check on the answer:\n\n" + mdTable([]string{"Rule", "Status", "Detail"}, rows))
	}
	b.WriteString("\nNot held by the solve:\n- " + strings.Join(r.NotModelled, "\n- ") + "\n")
	if len(r.Notes) > 0 {
		b.WriteString("\nNotes:\n- " + strings.Join(r.Notes, "\n- ") + "\n")
	}
	if out != "" && r.Status == "optimal" {
		fmt.Fprintf(&b, "\nWrote %s.\n", out)
	}
	_, err := fmt.Fprint(e.out, b.String())
	return err
}
