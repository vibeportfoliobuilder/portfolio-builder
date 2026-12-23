package livetool

// ledgerlock_test.go - parallel batches share a ledger: writers appending at the same time must
// not lose each other's rows.

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestConcurrentAppendsKeepEveryRow(t *testing.T) {
	dir := t.TempDir()
	const writers, each = 8, 5
	var wg sync.WaitGroup
	errs := make(chan error, writers*each*2)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < each; i++ {
				if _, err := Append(dir, day("2026-09-24"), []Source{{URL: fmt.Sprintf("https://w%d.example/%d", w, i)}}); err != nil {
					errs <- err
				}
				rec := NewsRecord{Vendor: "test", ArticleID: fmt.Sprintf("w%d-%d", w, i), Headline: "h"}
				if _, err := AppendNews(dir, day("2026-09-24"), []NewsRecord{rec}); err != nil {
					errs <- err
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	l, err := ReadLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Sources) != writers*each {
		t.Errorf("sources.yaml has %d of %d rows", len(l.Sources), writers*each)
	}
	n, err := ReadNewsLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.Items) != writers*each {
		t.Errorf("news.yaml has %d of %d items", len(n.Items), writers*each)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".tmp-*"))
	if len(left) > 0 {
		t.Errorf("lockfiles left behind: %v", left)
	}
	if _, err := os.Stat(filepath.Join(dir, LedgerFile)); err != nil {
		t.Error(err)
	}
}
