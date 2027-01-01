package eulerpool

// routes.go - the documented routes a dossier fetch asks for, and the section of a light refresh
// that asks for each: pb ep fetch --only names routes, --gaps-only the routes behind a missing field.

import (
	"fmt"
	"slices"
	"strings"
)

// Route is one documented route of the dossier and the section that asks for it ("" for the
// profile, which only a full fetch asks for).
type Route struct {
	Path    string
	Section string
}

// Routes are every route a dossier fetch or a refresh can ask for, in the order a refresh asks for them.
// A section's second route for the same data (charting/ohlcv, equity/dividends and its by-fy) is asked
// only when the first cannot be used.
var Routes = []Route{
	{"equity/profile", ""},
	{"equity/income-statement-quarterly", SectionQuarterly},
	{"equity/balance-sheet-quarterly", SectionQuarterly},
	{"equity/cashflow-statement-quarterly", SectionQuarterly},
	{"equity/financials-ltm", SectionQuarterly},
	{"equity/incomestatement", SectionAnnual},
	{"equity/balancesheet", SectionAnnual},
	{"equity/cashflowstatement", SectionAnnual},
	{"equity/overview", SectionPrice},
	{"equity/candles", SectionPrice},
	{"charting/ohlcv", SectionPrice},
	{"equity/metrics", SectionRatios},
	{"equity/valuation-history", SectionRatios},
	{"equity/estimates", SectionAnalyst},
	{"equity/price-target", SectionAnalyst},
	{"desk/dividends", SectionDividends},
	{"equity/dividends", SectionDividends},
	{"equity/dividends-by-fy", SectionDividends},
	{"equity/dividend-safety", SectionDividends},
	{"equity/ownership", SectionOwnership},
	{"sentiment/fund-ownership", SectionOwnership},
	{"equity/sec-form4", SectionInsider},
	{"equity/insider-trades-eu", SectionInsider},
	{"equity/revenue-segments", SectionSegments},
	{"events/filings", SectionFilings},
}

// SectionRoutes are the routes a section asks for.
func SectionRoutes(section string) []string {
	var out []string
	for _, r := range Routes {
		if r.Section == section {
			out = append(out, r.Path)
		}
	}
	return out
}

// RouteSections reads a comma-separated list of documented routes (a trailing slash or a leading
// "/api/1/" is accepted) into the sections that ask for them, in Sections order. A route outside
// Routes, or the profile (a full fetch's), is an error.
func RouteSections(list string) ([]string, error) {
	var names []string
	for _, r := range Routes {
		if r.Section != "" {
			names = append(names, r.Path)
		}
	}
	want := map[string]bool{}
	for _, p := range strings.Split(list, ",") {
		p = strings.Trim(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(p)), "/api/1/"), "/")
		if p == "" {
			continue
		}
		i := slices.IndexFunc(Routes, func(r Route) bool { return r.Path == p })
		if i < 0 || Routes[i].Section == "" {
			return nil, fmt.Errorf("unknown route %q (routes: %s)", p, strings.Join(names, ", "))
		}
		want[Routes[i].Section] = true
	}
	if len(want) == 0 {
		return nil, fmt.Errorf("no route named (routes: %s)", strings.Join(names, ", "))
	}
	var out []string
	for _, s := range Sections {
		if want[s] {
			out = append(out, s)
		}
	}
	return out, nil
}
