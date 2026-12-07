package pbcli

// agents_edgar_test.go - the news and CEO prompts read pb edgar's Red flags for every US filer,
// and AGENTS.md says what pb edgar lists.

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTheNewsAndCEOPromptsReadTheSECRedFlags(t *testing.T) {
	for name, wants := range map[string][]string{
		"news-macro-analyst.md": {"`./pb edgar <T> --md`", "every US filer in scope", "late_filing", "Serious Issue until read", "accession number"},
		"ceo-filter.md":         {"`./pb edgar <T> --md`", "Red flags", "5.02 for the CEO or CFO", "accession number"},
	} {
		s := readRepoFile(t, filepath.Join(agentsDir, name))
		for _, w := range wants {
			if !strings.Contains(s, w) {
				t.Errorf("%s does not say %q", name, w)
			}
		}
	}
	if !strings.Contains(readRepoFile(t, filepath.Join("..", "..", "AGENTS.md")), "plus any red-flag 8-K and any late-filing notice of the last 12 months") {
		t.Error("AGENTS.md does not say what pb edgar lists")
	}
}
