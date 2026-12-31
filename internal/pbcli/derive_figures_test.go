package pbcli

// derive_figures_test.go - every figure pb derive writes for three made-up companies (testdata/derive):
// a German mill, an American REIT and a depositary receipt with no ledger. The goldens were checked by
// hand; a line that changes is a figure the investor would read differently.

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeriveEveryFigure(t *testing.T) {
	data := t.TempDir()
	copyTree(t, "derive", data)
	var out bytes.Buffer
	e := &env{data: data, out: &out, md: true, now: func() time.Time { return time.Date(2030, 3, 5, 0, 0, 0, 0, time.UTC) }}
	c := deriveCmd(e)
	c.SetArgs([]string{"--watchlist"})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, tk := range []string{"MILL", "BRIK", "RCPT"} {
		b, err := os.ReadFile(filepath.Join(data, "stocks", tk, "derived.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "../derive/"+tk+".golden", b) // go test -run DeriveEveryFigure -update-dossier rewrites them
	}
	golden(t, "../derive/md.golden", out.Bytes())
}
