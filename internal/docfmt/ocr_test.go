package docfmt

// ocr_test.go - an image-only deck read through stand-in pdftoppm and tesseract scripts (no real
// tools needed), and ErrNoOCR without them.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// FakeOCRTools writes stand-in pdftoppm (two page images) and tesseract (a text per page) into dir.
func fakeOCRTools(t *testing.T, dir string, page2 string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-ins")
	}
	ppm := "#!/bin/sh\nfor a; do p=$a; done\n: > \"$p-1.png\"\n: > \"$p-2.png\"\n"
	tess := "#!/bin/sh\ncase \"$1\" in\n*-1.png) echo 'Testco 2030 first quarter results and the long view for the business';;\n*) echo '" + page2 + "';;\nesac\n"
	for name, body := range map[string]string{"pdftoppm": ppm, "tesseract": tess} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOCRCallTextWithStandInTools(t *testing.T) {
	bin := t.TempDir()
	fakeOCRTools(t, bin, "2030 Guidance: dividend up 5 percent and free cash flow of XTS 2 billion")
	t.Setenv("PATH", bin)
	ct, err := OCRCallText(context.Background(), "deck.pdf", 0)
	if err != nil {
		t.Fatal(err)
	}
	if ct.Pages != 2 || !slices.Equal(ct.Kept, []int{1, 2}) || !strings.Contains(ct.Text, "[p.2]\n2030 Guidance") {
		t.Errorf("%+v", ct)
	}
	if r := ct.Render("earnings_call.pdf"); !strings.Contains(r, "as text (OCR: pdftoppm and tesseract;") {
		t.Errorf("render %q", r)
	}
}

func TestOCRWithoutTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := OCRCallText(context.Background(), "deck.pdf", 0); !errors.Is(err, ErrNoOCR) {
		t.Errorf("got %v", err)
	}
}
