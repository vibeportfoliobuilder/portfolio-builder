package pbcli

// facts_merge_test.go - pb facts reads a connector's statements first when they cover the years
// asked for, names each row's source in the gates, and lists a differing Eulerpool line; with
// fewer years it falls back to financial_data.yaml as before.

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func connectorStatements(first, last int, bump float64) string {
	var b strings.Builder
	b.WriteString("as_of: \"2026-12-01\"\nsource: Test Broker\nstatements:\n  source: Test Connector\n  as_of: \"2026-12-01\"\n  units: millions\n  annual:\n")
	for y := first; y <= last; y++ {
		rev := float64(6000 + 400*(y-2016))
		if y == last {
			rev *= bump
		}
		fmt.Fprintf(&b, "  - {period_end: \"%d-12-31\", fiscal_year: %d, currency: XTS, revenue: %g, op_income: %g, ocf: %g, capex: %g, cash: 900, total_debt: 6000}\n",
			y, y, rev, rev/4, rev/4, rev/14)
	}
	return b.String()
}

func TestFactsFromTheConnectorFirst(t *testing.T) {
	data := dossierData(t)
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), connectorStatements(2021, 2025, 1.1))
	var docs []factsDoc
	if err := yaml.Unmarshal([]byte(run(t, data, "facts", "TSTD")), &docs); err != nil {
		t.Fatal(err)
	}
	d := docs[0]
	if d.MergedFrom == nil || d.MergedFrom.Kind != "connector" || d.File != "stocks/TSTD/broker.yaml" || len(d.Years) != 5 {
		t.Fatalf("%+v", d)
	}
	if d.Years[4].Source != "broker.yaml statements.annual[period_end=2025-12-31]" || math.Abs(*d.Years[4].FCF-(10560.0/4-10560.0/14)) > 1e-6 {
		t.Errorf("row %+v", d.Years[4])
	}
	if g := d.Gates["gate1_cash_vs_debt"]; g.Source != "broker.yaml statements.annual[period_end=2025-12-31].cash and .total_debt" {
		t.Errorf("gate source %q", g.Source)
	}
	if len(d.Disagree) != 2 || !strings.Contains(d.Disagree[0], "FY2025 revenue 10560 (broker.yaml statements.annual[period_end=2025-12-31]) against 9600") {
		t.Errorf("disagree %q", d.Disagree)
	}
	md := run(t, data, "facts", "TSTD", "--md")
	if !strings.Contains(md, "Merged: the rows are broker.yaml statements (Test Connector") || !strings.Contains(md, "sources_disagree: FY2025 revenue") {
		t.Errorf("md %s", md)
	}
	// Three connector years do not cover the gates' four: Eulerpool's file is read as before.
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), connectorStatements(2023, 2025, 1))
	if err := yaml.Unmarshal([]byte(run(t, data, "facts", "TSTD", "--years", "3")), &docs); err != nil {
		t.Fatal(err)
	}
	if docs[0].MergedFrom != nil || docs[0].File != "stocks/TSTD/financial_data.yaml" {
		t.Errorf("%+v", docs[0])
	}
}
