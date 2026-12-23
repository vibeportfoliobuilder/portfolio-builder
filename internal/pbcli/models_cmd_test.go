package pbcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
)

// modelsRepo copies the shipped agent folders and opencode.jsonc into a temp repository with a
// data/config.yaml holding doc.
func modelsRepo(t *testing.T, doc string) (root, data string) {
	t.Helper()
	// A config.yaml makes pb load its packs: put the tests' packs back afterwards.
	prev := pack.Active()
	t.Cleanup(func() { pack.Use(prev) })
	root = t.TempDir()
	for _, d := range []string{".claude/agents", ".codex/agents", ".opencode/agents"} {
		ms, _ := filepath.Glob(filepath.Join("../..", d, "*"))
		_ = os.MkdirAll(filepath.Join(root, d), 0o755)
		for _, m := range ms {
			b, _ := os.ReadFile(m)
			_ = os.WriteFile(filepath.Join(root, d, filepath.Base(m)), b, 0o644)
		}
	}
	b, _ := os.ReadFile("../../opencode.jsonc")
	_ = os.WriteFile(filepath.Join(root, "opencode.jsonc"), b, 0o644)
	data = filepath.Join(root, "data")
	_ = os.MkdirAll(data, 0o755)
	_ = os.WriteFile(filepath.Join(data, "config.yaml"), []byte(doc), 0o644)
	return root, data
}

// pb models apply --dry-run prints the diff and writes nothing; apply writes it; pb models then
// says which assistant runs which model and that nothing is pending.
func TestModelsApply(t *testing.T) {
	root, data := modelsRepo(t, "language: en\nmodels:\n  default: prov/fast-1\n  agents:\n    ceo-filter: {model: prov/fast-1, second: prov/big-2}\n")
	before, _ := os.ReadFile(filepath.Join(root, ".opencode/agents/ceo-filter.md"))
	out := run(t, data, "models", "apply", "--dry-run")
	if !strings.Contains(out, "+++ b/.opencode/agents/ceo-filter.md") || !strings.Contains(out, "+model: prov/fast-1") ||
		!strings.Contains(out, "+++ b/.opencode/agents/ceo-filter-second.md") || !strings.Contains(out, `+  "small_model": "prov/fast-1",`) {
		t.Errorf("dry run:\n%s", out)
	}
	if after, _ := os.ReadFile(filepath.Join(root, ".opencode/agents/ceo-filter.md")); string(after) != string(before) {
		t.Error("--dry-run wrote a file")
	}
	out = run(t, data, "models", "apply")
	if !strings.Contains(out, `.opencode/agents/ceo-filter-second.md (new)`) {
		t.Errorf("apply:\n%s", out)
	}
	out = run(t, data, "models", "--md")
	for _, w := range []string{"| ceo-filter | config | prov/fast-1 | sonnet | the session's model | prov/big-2 / not a Claude model |",
		"title model (small_model): prov/fast-1", "Claude Code runs Claude models only", "The files are in step"} {
		if !strings.Contains(out, w) {
			t.Errorf("pb models --md lacks %q:\n%s", w, out)
		}
	}
}

func TestModelsApplyNeedsTheBlock(t *testing.T) {
	_, data := modelsRepo(t, "language: en\n")
	var errOut strings.Builder
	root := NewRoot(&errOut)
	root.SetArgs([]string{"--data", data, "models", "apply"})
	root.SetErr(&errOut)
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "no models: block") {
		t.Errorf("apply without a models: block: %v", err)
	}
	if out := run(t, data, "models"); !strings.Contains(out, `"configured": false`) {
		t.Errorf("pb models:\n%s", out)
	}
}
