package docfmt

// ocr.go - an image-only call deck read by OCR when the tools are on PATH: pdftoppm (poppler)
// renders each page, tesseract reads it. Both are optional; without them the caller says so.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ErrNoOCR is pdftoppm or tesseract missing from PATH: an image-only deck cannot be read as text.
var ErrNoOCR = errors.New("no OCR tool (pdftoppm and tesseract)")

// ocrDPI is the render resolution: enough for slide text, small enough to stay quick.
const ocrDPI = "200"

var pageImage = regexp.MustCompile(`-(\d+)\.png$`)

// OCRPageTexts renders every page of pdfPath with pdftoppm and reads each image with tesseract,
// returning the cleaned page texts (index 0 is page 1) as SplitPDFText does. ErrNoOCR when either tool
// is missing, ErrNoTextLayer when OCR finds (almost) no text either.
func OCRPageTexts(ctx context.Context, pdfPath string) ([]string, error) {
	ppm, err1 := exec.LookPath("pdftoppm")
	tess, err2 := exec.LookPath("tesseract")
	if err1 != nil || err2 != nil {
		return nil, ErrNoOCR
	}
	dir, err := os.MkdirTemp("", "pb-ocr-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, ppm, "-r", ocrDPI, "-png", pdfPath, filepath.Join(dir, "p"))
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("pdftoppm %s: %v: %s", pdfPath, err, strings.TrimSpace(stderr.String()))
	}
	imgs, _ := filepath.Glob(filepath.Join(dir, "p-*.png"))
	sort.Slice(imgs, func(i, j int) bool { return pageNo(imgs[i]) < pageNo(imgs[j]) })
	var pages []string
	for _, img := range imgs {
		var out bytes.Buffer
		stderr.Reset()
		c := exec.CommandContext(ctx, tess, img, "stdout")
		c.Stdout, c.Stderr = &out, &stderr
		if err := c.Run(); err != nil {
			return nil, fmt.Errorf("tesseract %s: %v: %s", filepath.Base(img), err, strings.TrimSpace(stderr.String()))
		}
		pages = append(pages, out.String())
	}
	return SplitPDFText(strings.Join(pages, "\f") + "\f")
}

func pageNo(p string) int {
	m := pageImage.FindStringSubmatch(p)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// OCRCallText reads an image-only deck by OCR and selects its pages as EarningsCallText does.
func OCRCallText(ctx context.Context, pdfPath string, maxBytes int) (CallText, error) {
	pages, err := OCRPageTexts(ctx, pdfPath)
	if err != nil {
		return CallText{}, err
	}
	ct := SelectCallPages(pages, maxBytes)
	ct.Method = "OCR: pdftoppm and tesseract; the deck has no text layer, so check every figure in the PDF"
	return ct, nil
}
