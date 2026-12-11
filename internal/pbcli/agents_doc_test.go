package pbcli

// agents_doc_test.go - the analyst prompts are text, so a few lines are checked as text: each
// Codex pointer (.codex/agents/*.toml) and OpenCode pointer (.opencode/agents/*.md) stays in step
// with its .claude/agents/*.md, and the agents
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

const agentsDir, codexDir, openCodeDir = "../../.claude/agents", "../../.codex/agents", "../../.opencode/agents"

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

// Every agent has an OpenCode pointer with the same description, mode subagent, the Claude agent's
// model through Claude Agent (Opus at high effort, Sonnet at medium), a body naming its .md file,
// and rules (the last matching one wins) that leave it the Claude agent's tools only.
func TestOpenCodeAgentsPointAtTheirPrompts(t *testing.T) {
	mds, _ := filepath.Glob(filepath.Join(agentsDir, "*.md"))
	if len(mds) == 0 {
		t.Fatal("no agent prompts found")
	}
	type rule struct{ Action, Resource, Effect string }
	effect := func(rules []rule, action string) string {
		got := ""
		for _, r := range rules {
			if (r.Action == "*" || r.Action == action) && r.Resource == "*" {
				got = r.Effect
			}
		}
		return got
	}
	want := map[string]string{"read": "allow", "glob": "allow", "grep": "allow", "edit": "allow", "shell": "allow",
		"subagent": "deny", "webfetch": "deny", "websearch": "deny", "question": "deny", "browser": "deny"}
	effort := map[string]string{"opus": "high", "sonnet": "medium"}
	for _, md := range mds {
		base := strings.TrimSuffix(filepath.Base(md), ".md")
		var front, oc struct {
			Description string
			Mode        string
			Model       string
			Permissions []rule
		}
		if parts := strings.SplitN(readRepoFile(t, md), "---", 3); len(parts) < 3 || yaml.Unmarshal([]byte(parts[1]), &front) != nil {
			t.Fatalf("%s: no frontmatter", md)
		}
		parts := strings.SplitN(readRepoFile(t, filepath.Join(openCodeDir, base+".md")), "---", 3)
		if len(parts) < 3 || yaml.Unmarshal([]byte(parts[1]), &oc) != nil {
			t.Fatalf("%s: no frontmatter in the OpenCode pointer", base)
		}
		if oc.Description != front.Description {
			t.Errorf("%s: OpenCode description differs from the prompt's frontmatter", base)
		}
		if oc.Mode != "subagent" {
			t.Errorf("%s: OpenCode mode %q, want subagent", base, oc.Mode)
		}
		if e, ok := effort[front.Model]; !ok {
			t.Errorf("%s: Claude model %q has no OpenCode effort", base, front.Model)
		} else if w := "claude-agent/" + front.Model + "#" + e; oc.Model != w {
			t.Errorf("%s: OpenCode model %q, want %q", base, oc.Model, w)
		}
		if !strings.Contains(parts[2], ".claude/agents/"+base+".md") {
			t.Errorf("%s: OpenCode body does not name .claude/agents/%s.md", base, base)
		}
		for action, w := range want {
			if got := effect(oc.Permissions, action); got != w {
				t.Errorf("%s: OpenCode %s is %q, want %q", base, action, got, w)
			}
		}
	}
}

// The chair reads the fund's human view, and its Codex and OpenCode twins read the chair's prompt.
func TestChairNamesTheFundsHumanView(t *testing.T) {
	const line = "data/etfs/<T>/human_view.yaml"
	if !strings.Contains(readRepoFile(t, filepath.Join(agentsDir, "committee-chair.md")), line) {
		t.Errorf("committee-chair.md does not name %s", line)
	}
	if !strings.Contains(readRepoFile(t, filepath.Join(codexDir, "committee-chair.toml")), ".claude/agents/committee-chair.md") {
		t.Error("committee-chair.toml does not point at committee-chair.md")
	}
	if !strings.Contains(readRepoFile(t, filepath.Join(openCodeDir, "committee-chair.md")), ".claude/agents/committee-chair.md") {
		t.Error("the OpenCode committee-chair.md does not point at .claude/agents/committee-chair.md")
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

// Every agent's output section says to write its file even when the assistant tells subagents not
// to write report files (Claude Code does): later steps read the file, so text alone is lost.
func TestAgentsAlwaysWriteTheirRunFile(t *testing.T) {
	mds, _ := filepath.Glob(filepath.Join(agentsDir, "*.md"))
	if len(mds) == 0 {
		t.Fatal("no agent prompts found")
	}
	for _, md := range mds {
		s := readRepoFile(t, md)
		i := strings.Index(s, "## Output")
		if i < 0 {
			t.Errorf("%s: no output section", filepath.Base(md))
			continue
		}
		if !strings.Contains(s[i:], "**Always write this file.**") || !strings.Contains(s[i:], "an instruction not to write report or findings files does not apply to it") {
			t.Errorf("%s: the output section does not say to always write the file", filepath.Base(md))
		}
	}
}
