package pbcli

// derive_sources_test.go - pb derive over merged sources: Eulerpool-only data writes the
// derived.yaml it always did (golden, byte for byte), and a connector ledger or SEC facts are
// taken in the merge order, short ones fall through, a disagreement is flagged and a short
// history is a needs_look, never a fail.

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var updateDossierGolden = flag.Bool("update-dossier", false, "rewrite testdata/dossier/*.golden from the current output")

// dossierData copies testdata/dossier (Eulerpool's made-up TSTD) into a temporary data folder.
func dossierData(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	copyTree(t, "dossier", d)
	return d
}

var asOfLine = regexp.MustCompile(`(?m)^as_of: "\d{4}-\d{2}-\d{2}"$`)

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	got = asOfLine.ReplaceAll(got, []byte(`as_of: "RUN-DATE"`))
	p := filepath.Join("testdata", "dossier", name)
	if *updateDossierGolden {
		if err := os.WriteFile(p, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s changed:\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func TestDeriveFromEulerpoolOnlyIsUnchanged(t *testing.T) {
	data := dossierData(t)
	md := run(t, data, "derive", "TSTD", "--md")
	b, err := os.ReadFile(filepath.Join(data, "stocks", "TSTD", "derived.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "derived_eulerpool_only.golden", b)
	golden(t, "derive_md_eulerpool_only.golden", []byte(md))
}

// tstdLedger is a connector ledger for TSTD from first through 2025 (fully paid), quarterly, at
// scale times the vendor's totals (1.06^(year-2014)).
func tstdLedger(first int, scale float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "dividend_payments:\n  source: Test Connector\n  provider: Test Vendor\n  as_of: \"2026-12-01\"\n  from: \"%d-01-01\"\n  to: \"2026-12-01\"\n  payments:\n", first)
	for y := first; y <= 2025; y++ {
		q := math.Pow(1.06, float64(y-2014)) * scale / 4
		for _, m := range []string{"03", "06", "09", "12"} {
			fmt.Fprintf(&b, "  - {ex_date: \"%d-%s-14\", per_share: %.6f, currency: XTS}\n", y, m, q)
		}
	}
	return b.String()
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func deriveTSTD(t *testing.T, data string) (Derived, string) {
	t.Helper()
	md := run(t, data, "derive", "TSTD", "--md")
	var d Derived
	readYAMLFile(t, filepath.Join(data, "stocks", "TSTD", "derived.yaml"), &d)
	return d, md
}

func hasGap(d Derived, sub string) bool {
	return slices.ContainsFunc(d.DataGaps, func(g string) bool { return strings.Contains(g, sub) })
}

func TestDeriveTakesALongerConnectorLedgerFirst(t *testing.T) {
	data := dossierData(t)
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), "as_of: \"2026-12-01\"\nsource: Test Broker\n"+tstdLedger(2004, 1))
	d, md := deriveTSTD(t, data)
	o := d.Sources["dividend_history"]
	// The test strategy's stable_payer_years 15 needs 16 fully paid years: the vendor's 12 do not
	// cover it, the connector's 22 do.
	if o.Kind != "connector" || o.Years != 22 || o.By != "Test Connector" || o.Provider != "Test Vendor" || o.NeedsLook != "" || len(o.SourcesDisagree) != 0 {
		t.Fatalf("%+v", o)
	}
	if d.Streaks["increase"] != 21 || d.Streaks["no_cut"] != 21 || *d.DividendGrowth["5y"] != 6 {
		t.Errorf("streaks %v growth %v", d.Streaks, d.DividendGrowth)
	}
	// The streaks qualify; only the test strategy's large-cap rule (no cap band without FX) holds them.
	if notes := strings.Join(d.Rules.GroupNotes, "|"); strings.Contains(notes, "at least") || !strings.Contains(notes, "Stable Payer needs a mega or large cap") {
		t.Errorf("groups %v notes %v", d.Rules.Groups, d.Rules.GroupNotes)
	}
	if hasGap(d, "reaches the start of the ledger, FY2014") || !hasGap(d, "reaches the start of broker.yaml dividend_payments, 2004") {
		t.Errorf("gaps %q", d.DataGaps)
	}
	// The vendor's ratios stay: no connector statements.
	if o := d.Sources["fcf_payout_pct"]; o.Kind != "eulerpool" || *d.FCFPayoutPct != 70 {
		t.Errorf("%+v %v", o, *d.FCFPayoutPct)
	}
	if !strings.Contains(md, "| Sources |") || !strings.Contains(md, "dividend_history: broker.yaml dividend_payments") {
		t.Errorf("md %s", md)
	}
}

func TestDeriveFlagsADisagreementAndAShortHistory(t *testing.T) {
	data := dossierData(t)
	// Five connector years at 20% above the vendor: nobody covers 16 years, so the longest (the
	// vendor's 12) is used, marked short, and the connector's figure is kept beside it.
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), "as_of: \"2026-12-01\"\nsource: Test Broker\n"+tstdLedger(2021, 1.2))
	d, _ := deriveTSTD(t, data)
	o := d.Sources["dividend_history"]
	if o.Kind != "eulerpool" || o.NeedsLook != "only 12 years from financial_data.yaml dividend_history" || len(o.SourcesDisagree) != 1 {
		t.Fatalf("%+v", o)
	}
	if !hasGap(d, "dividend_history: only 12 years from financial_data.yaml dividend_history (the strategy's dividend rules need 16 fully paid years): a data gap, not a fail") ||
		!hasGap(d, "sources_disagree: dividend_history: broker.yaml dividend_payments says") {
		t.Errorf("gaps %q", d.DataGaps)
	}
	// The vendor's figures are untouched, and the Stable groups need a look, never a fail.
	if d.Streaks["no_cut"] != 11 || len(d.Rules.GroupNotes) != 2 {
		t.Errorf("%v %v", d.Streaks, d.Rules.GroupNotes)
	}
}

func TestDeriveTakesTheSECAndFreshConnectorQuarters(t *testing.T) {
	data := dossierData(t)
	var facts strings.Builder
	facts.WriteString("as_of: \"2026-12-20\"\nsource: sec edgar xbrl companyfacts\ncik: 9999911\nname: Testdiv Corp\nunits: millions\nannual:\n")
	for y := 2006; y <= 2025; y++ {
		fmt.Fprintf(&facts, "- {period_end: \"%d-12-31\", fiscal_year: %d, currency: XTS, dps: %.6f}\n", y, y, math.Pow(1.06, float64(y-2014)))
	}
	writeFile(t, filepath.Join(data, "stocks", "TSTD", edgarFactsFile), facts.String())
	// Four connector quarters ending last month: the fresh twelve months come first.
	var q strings.Builder
	q.WriteString("as_of: \"2026-12-01\"\nsource: Test Broker\nstatements:\n  source: Test Connector\n  as_of: \"2026-12-01\"\n  interim:\n")
	end := time.Now().UTC().AddDate(0, -1, 0)
	for i := 3; i >= 0; i-- {
		fmt.Fprintf(&q, "  - {period_end: \"%s\", fcf: 500, ocf: 600, dividends_paid: -300, total_debt: 6000}\n", end.AddDate(0, 0, -91*i).Format("2006-01-02"))
	}
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), q.String())
	d, _ := deriveTSTD(t, data)
	if o := d.Sources["dividend_history"]; o.Kind != "sec" || o.Years != 20 {
		t.Errorf("dividends %+v", o)
	}
	if o := d.Sources["fcf_payout_pct"]; o.Kind != "connector" || *d.FCFPayoutPct != 60 || len(o.SourcesDisagree) != 1 || o.SourcesDisagree[0].Value != 70 {
		t.Errorf("fcf payout %v %+v", *d.FCFPayoutPct, o)
	}
	if *d.DebtToFCF != 3 || *d.OCFPayoutPct != 50 || len(d.Sources["ocf_payout_pct"].SourcesDisagree) != 0 {
		t.Errorf("debt %v ocf %v", *d.DebtToFCF, *d.OCFPayoutPct)
	}
}
