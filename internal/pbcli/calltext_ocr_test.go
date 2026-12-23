package pbcli

// calltext_ocr_test.go - an image-only deck: read by OCR when the tools are on PATH (stand-in
// scripts here), else a gap note in earnings_call.txt, never silence or a stale text.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func callTextRun(t *testing.T, data string) callTextResult {
	t.Helper()
	var out bytes.Buffer
	e := &env{data: data, out: &out, now: func() time.Time { return time.Date(2030, 3, 10, 0, 0, 0, 0, time.UTC) }}
	c := callTextCmd(e)
	c.SetArgs([]string{"TSTC"})
	c.SetOut(&bytes.Buffer{})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Results []callTextResult `json:"results"`
	}
	if err := json.Unmarshal(out.Bytes(), &v); err != nil || len(v.Results) != 1 {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return v.Results[0]
}

func TestCallTextImageOnlyDeck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-ins")
	}
	data := t.TempDir()
	dir := filepath.Join(data, "stocks", "TSTC")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, callPDF), []byte("%PDF-1.4\n"), 0o644)
	os.WriteFile(filepath.Join(dir, callText), []byte("an older deck's text\n"), 0o644)
	bin := t.TempDir()
	// pdftotext finds no text layer: form feeds only.
	os.WriteFile(filepath.Join(bin, "pdftotext"), []byte("#!/bin/sh\nprintf '\\f\\f'\n"), 0o755)
	t.Setenv("PATH", bin)

	r := callTextRun(t, data)
	body, _ := os.ReadFile(filepath.Join(dir, callText))
	if r.Status != "no text layer" || !strings.Contains(r.Note, "wrote a gap note") || !strings.Contains(string(body), "images only (no text layer) and no OCR tool is installed") ||
		!strings.Contains(string(body), "DATA UNAVAILABLE") {
		t.Fatalf("without OCR: %+v\n%s", r, body)
	}

	os.WriteFile(filepath.Join(bin, "pdftoppm"), []byte("#!/bin/sh\nfor a; do p=$a; done\n: > \"$p-1.png\"\n: > \"$p-2.png\"\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "tesseract"), []byte("#!/bin/sh\ncase \"$1\" in\n*-1.png) echo 'Testco first quarter 2030 results for every holder of the shares';;\n*) echo 'Outlook: the dividend rises and margins hold through the year';;\nesac\n"), 0o755)
	r = callTextRun(t, data)
	body, _ = os.ReadFile(filepath.Join(dir, callText))
	if r.Status != "written" || !strings.Contains(r.Note, "read by OCR") || !strings.Contains(string(body), "(OCR: pdftoppm and tesseract;") || !strings.Contains(string(body), "[p.2]\nOutlook") {
		t.Fatalf("with OCR: %+v\n%s", r, body)
	}
}
