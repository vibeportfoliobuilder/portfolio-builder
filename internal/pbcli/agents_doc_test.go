package pbcli

// agents_doc_test.go - the analyst prompts are text, so a few lines are checked as text: each
// Codex pointer (.codex/agents/*.toml) stays in step with its .claude/agents/*.md, and the agents
// that judge funds read the fund's human view and call a model's rating a model rating.

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

const agentsDir, codexDir = "../../.claude/agents", "../../.codex/agents"

func readRepoFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every agent has a Codex pointer with the underscored name, the same description, and
// instructions naming its .md file (which is all a Codex agent reads).
func TestCodexAgentsPointAtTheirPrompts(t *testing.T) {
	mds, _ := filepath.Glob(filepath.Join(agentsDir, "*.md"))
	if len(mds) == 0 {
		t.Fatal("no agent prompts found")
	}
	tomlKey := func(doc, key string) string {
		m := regexp.MustCompile(`(?m)^` + key + ` = (".*")$`).FindStringSubmatch(doc)
		if m == nil {
			return ""
		}
		v, err := strconv.Unquote(m[1])
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		return v
	}
	for _, md := range mds {
		base := strings.TrimSuffix(filepath.Base(md), ".md")
		var front struct{ Name, Description string }
		parts := strings.SplitN(readRepoFile(t, md), "---", 3)
		if len(parts) < 3 || yaml.Unmarshal([]byte(parts[1]), &front) != nil {
			t.Fatalf("%s: no frontmatter", md)
		}
		toml := readRepoFile(t, filepath.Join(codexDir, base+".toml"))
		if got := tomlKey(toml, "name"); got != strings.ReplaceAll(front.Name, "-", "_") {
			t.Errorf("%s.toml name %q", base, got)
		}
		if got := tomlKey(toml, "description"); got != front.Description {
			t.Errorf("%s.toml description differs from the prompt's frontmatter", base)
		}
		if !strings.Contains(toml, ".claude/agents/"+base+".md") {
			t.Errorf("%s.toml does not name .claude/agents/%s.md", base, base)
		}
	}
}

// The chair reads the fund's human view, and its Codex twin reads the chair's prompt.
func TestChairNamesTheFundsHumanView(t *testing.T) {
	const line = "data/etfs/<T>/human_view.yaml"
	if !strings.Contains(readRepoFile(t, filepath.Join(agentsDir, "committee-chair.md")), line) {
		t.Errorf("committee-chair.md does not name %s", line)
	}
	if !strings.Contains(readRepoFile(t, filepath.Join(codexDir, "committee-chair.toml")), ".claude/agents/committee-chair.md") {
		t.Error("committee-chair.toml does not point at committee-chair.md")
	}
}

// A fund rated only by a model gets "model rating", not "no human view": the prompts that judge
// and size funds say so, and name quantitative as where a model's rating sits.
func TestFundPromptsCallAModelRatingSo(t *testing.T) {
	for _, name := range []string{"committee-chair.md", "portfolio-strategist.md", "stress-tester.md"} {
		s := readRepoFile(t, filepath.Join(agentsDir, name))
		i := strings.Index(s, "data/etfs/<T>/human_view.yaml")
		if i < 0 {
			t.Errorf("%s does not read the fund's human view", name)
			continue
		}
		etf := s[i:]
		if !strings.Contains(etf, "model rating") || !strings.Contains(etf, "covered: false") {
			t.Errorf("%s: a model-rated fund is not called a model rating", name)
		}
		if name != "stress-tester.md" && !strings.Contains(etf, "`quantitative`") {
			t.Errorf("%s: does not name quantitative for funds", name)
		}
	}
}
