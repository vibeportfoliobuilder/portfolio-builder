package pbcli

// get_merged_test.go - pb get <T> --merged reads the merged view with each block's source, and
// --source names a derived.yaml field's merged origin.

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/broker"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

func TestGetMergedWithASourceColumn(t *testing.T) {
	data := dossierData(t)
	writeFile(t, filepath.Join(data, "stocks", "TSTD", "broker.yaml"), "as_of: \"2026-12-01\"\nsource: Test Broker\n"+tstdLedger(2004, 1))
	var got struct {
		Values  map[string]any    `json:"values"`
		Sources map[string]string `json:"sources"`
	}
	out := run(t, data, "get", "TSTD", "--merged", "dividend_history.streak_years.increase", "statements.annual.-1.revenue", "price_history.closes", "--source")
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.Values["dividend_history.streak_years.increase"] != float64(21) || got.Values["statements.annual.-1.revenue"] != float64(9600) {
		t.Errorf("%s", out)
	}
	if got.Sources["dividend_history.streak_years.increase"] != "broker.yaml dividend_payments" || got.Sources["statements.annual.-1.revenue"] != "financial_data.yaml years" || got.Values["price_history.closes"] != nil {
		t.Errorf("%s", out)
	}
	run(t, data, "derive", "TSTD")
	md := run(t, data, "get", "TSTD", "derived.yaml", "streak_years", "pe", "--source", "--md")
	if !strings.Contains(md, "| streak_years | ") || !strings.Contains(md, "| broker.yaml dividend_payments |") || !strings.Contains(md, "| pe | 15 | stocks/TSTD/derived.yaml |") {
		t.Errorf("%s", md)
	}
}

// A registered dossier source supplies the blocks from where its connector keeps them; with
// nothing for a name, broker.yaml is read.
func TestARegisteredDossierSourceComesBeforeBrokerYAML(t *testing.T) {
	data := dossierData(t)
	key := strings.ToLower(pack.Active().Broker.Key)
	RegisterDossierSource(key, func(dataDir, kind, ticker string) (*broker.Blocks, error) {
		if ticker != "TSTD" || kind != kindStock || dataDir != data {
			return nil, nil
		}
		var s broker.Stock
		if err := yaml.Unmarshal([]byte(tstdLedger(2004, 1)), &s); err != nil {
			return nil, err
		}
		b := s.Blocks()
		return &b, nil
	})
	t.Cleanup(func() { delete(dossierSources, key) })
	out := run(t, data, "get", "TSTD", "--merged", "dividend_history.streak_years.increase", "--source", "--md")
	if !strings.Contains(out, "| 21 | dossier source "+pack.Active().Broker.Key+" dividend_payments |") {
		t.Errorf("%s", out)
	}
}
