package pack

// veto.go - the closed set of veto flags a strategy may name (veto: [...]). pb derive knows how to
// check each one; a flag outside the set is an error, like an unknown strategy key.

import (
	"fmt"
	"slices"
	"strings"
)

// VetoFlags are the flags pb derive checks, in the order it reports them.
var VetoFlags = []string{
	"edgar_red_flag_12m", // a red-flag 8-K item in edgar.yaml filed in the last 12 months
	"late_filing",        // edgar.yaml's late block, or an NT filing in the last 12 months
	"dividend_cut_12m",   // a payment in the last 12 months below the one a year earlier (the ledger)
	"safe_dividend_fail", // derived.yaml rules.safe_dividend is fail
	"moat_none",          // the human view's moat is None
	"negative_fcf_3y",    // FCF below zero in each of the last three fiscal years
}

// checkVeto refuses a veto flag outside VetoFlags.
func (s Strategy) checkVeto() error {
	for _, f := range s.Veto {
		if !slices.Contains(VetoFlags, f) {
			return fmt.Errorf("veto: unknown flag %q (known: %s)", f, strings.Join(VetoFlags, ", "))
		}
	}
	return nil
}
