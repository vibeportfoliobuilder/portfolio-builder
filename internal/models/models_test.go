package models

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

const ocPointer = `---
# OpenCode subagent: a pointer.
description: Tester the Example Analyst. Writes data/runs/<date>/example.md.
mode: subagent
model: claude-agent/sonnet#medium
permissions:
  - { action: read, resource: "*", effect: allow }
---

You are the analyst defined in .claude/agents/%s.md.
`

const claudeAgent = `---
name: %s
description: Tester the Example Analyst. Writes data/runs/<date>/example.md.
tools: Read, Grep
model: sonnet
---

Body of %s.
`

const codexPointer = `# Codex pointer.
name = "%s"
description = "Tester the Example Analyst."
developer_instructions = """
You are the analyst defined in .claude/agents/%s.md.
"""
`

const ocConfig = `{
  "$schema": "https://opencode.ai/config.json",
  // The conversation's model.
  "model": "claude-agent/sonnet#medium",
  /* Rules, last match wins. */
  "permissions": [
    { "action": "shell", "resource": "./pb *", "effect": "allow" }
  ]
}
`

// testRepo writes made-up agent files for two agents into a temp repository.
func testRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	put := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []string{"moat-reviewer", "committee-chair"} {
		put(ClaudeDir+"/"+a+".md", sprintf(claudeAgent, a, a))
		put(OpenCodeDir+"/"+a+".md", sprintf(ocPointer, a))
		put(CodexDir+"/"+a+".toml", sprintf(codexPointer, strings.ReplaceAll(a, "-", "_"), a))
	}
	put(OpenCodeCfg, ocConfig)
	return root
}

func sprintf(f string, a ...string) string {
	for _, x := range a {
		f = strings.Replace(f, "%s", x, 1)
	}
	return f
}

func cfgOf(t *testing.T, doc string) Config {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func apply(t *testing.T, root string, c Config) Plan {
	t.Helper()
	p, err := Build(root, c)
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(root, p, func(p string, b []byte) error { return os.WriteFile(p, b, 0o644) }); err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Only the model lines change; an agent with no entry keeps its file's model when there is no
// default; Claude Code gets an alias or keeps its own; Codex gets OpenAI models only.
func TestApplyWritesModelLinesOnly(t *testing.T) {
	root := testRepo(t)
	c := cfgOf(t, `country: testland
models:
  agents:
    moat-reviewer: {model: prov/fast-1, second: anthropic/claude-opus-x}
`)
	p := apply(t, root, c)
	oc := read(t, root, OpenCodeDir+"/moat-reviewer.md")
	if want := strings.Replace(sprintf(ocPointer, "moat-reviewer"), "model: claude-agent/sonnet#medium", "model: prov/fast-1", 1); oc != want {
		t.Errorf("opencode pointer:\n%s", oc)
	}
	if got := read(t, root, OpenCodeDir+"/committee-chair.md"); got != sprintf(ocPointer, "committee-chair") {
		t.Errorf("an agent with no entry and no default changed:\n%s", got)
	}
	if got := read(t, root, ClaudeDir+"/moat-reviewer.md"); got != sprintf(claudeAgent, "moat-reviewer", "moat-reviewer") {
		t.Errorf("Claude Code was given another provider's model:\n%s", got)
	}
	if got := read(t, root, OpenCodeCfg); got != ocConfig {
		t.Errorf("opencode.jsonc changed with no main, small_model, default or settings:\n%s", got)
	}
	sec := read(t, root, OpenCodeDir+"/moat-reviewer-second.md")
	if !strings.Contains(sec, "model: anthropic/claude-opus-x\n") || !strings.Contains(sec, secondMark) || !strings.Contains(sec, ".claude/agents/moat-reviewer.md") {
		t.Errorf("second pointer:\n%s", sec)
	}
	var fm struct{ Description, Mode string }
	f, _, _ := frontmatter(sec)
	if err := yaml.Unmarshal([]byte(f), &fm); err != nil || fm.Mode != "subagent" || !strings.HasPrefix(fm.Description, "Second model of moat-reviewer") {
		t.Errorf("second pointer frontmatter %+v %v", fm, err)
	}
	var row Row
	for _, r := range p.Rows {
		if r.Agent == "moat-reviewer" {
			row = r
		}
	}
	if row.From != "config" || row.OpenCode != "prov/fast-1" || row.Claude != "sonnet" || row.Codex != "the session's model" || row.SecondClaude != "opus" {
		t.Errorf("row %+v", row)
	}
	// Applying again changes nothing; dropping second removes the pointer pb wrote.
	if p2, _ := Build(root, c); len(p2.Changes) != 0 {
		t.Errorf("second apply would change %v", changes(p2))
	}
	apply(t, root, cfgOf(t, "models:\n  agents:\n    moat-reviewer: prov/fast-1\n"))
	if _, err := os.Stat(filepath.Join(root, OpenCodeDir, "moat-reviewer-second.md")); !os.IsNotExist(err) {
		t.Errorf("second pointer kept after second was unset: %v", err)
	}
}

func changes(p Plan) []string {
	var out []string
	for _, c := range p.Changes {
		out = append(out, c.Path)
	}
	return out
}

// default covers every agent and the conversation; Claude models reach Claude Code as aliases,
// OpenAI models reach Codex; opencode.jsonc gains small_model and the per-model settings, with
// its comments kept.
func TestApplyDefaultAndOpenCodeConfig(t *testing.T) {
	root := testRepo(t)
	c := cfgOf(t, `models:
  default: anthropic/claude-haiku-x
  agents:
    committee-chair: openai/gpt-x#high
  settings:
    openai/gpt-x:
      limit: {context: 400000, output: 128000}
      provider: {order: [one, two], allow_fallbacks: false}
`)
	p := apply(t, root, c)
	if got := read(t, root, ClaudeDir+"/moat-reviewer.md"); !strings.Contains(got, "\nmodel: haiku\n") {
		t.Errorf("Claude alias not written:\n%s", got)
	}
	cx := read(t, root, CodexDir+"/committee-chair.toml")
	if !strings.Contains(cx, "description = \"Tester the Example Analyst.\"\nmodel = \"gpt-x\"\ndeveloper_instructions") {
		t.Errorf("codex model:\n%s", cx)
	}
	if got := read(t, root, CodexDir+"/moat-reviewer.toml"); strings.Contains(got, "model =") {
		t.Errorf("codex got a non-OpenAI model:\n%s", got)
	}
	oc := read(t, root, OpenCodeCfg)
	for _, w := range []string{"// The conversation's model.", "/* Rules, last match wins. */", `"model": "anthropic/claude-haiku-x",`,
		`"small_model": "anthropic/claude-haiku-x",`, `"limit": { "context": 400000, "output": 128000 }`,
		`"provider": { "order": ["one", "two"], "allow_fallbacks": false }`, `{ "action": "shell", "resource": "./pb *", "effect": "allow" }`} {
		if !strings.Contains(oc, w) {
			t.Errorf("opencode.jsonc lacks %s:\n%s", w, oc)
		}
	}
	v, err := parseJV(oc)
	if err != nil {
		t.Fatalf("opencode.jsonc no longer parses: %v\n%s", err, oc)
	}
	if v.get("providers").get("openai").get("models").get("gpt-x").get("limit").get("output").raw != "128000" {
		t.Errorf("providers block: %s", v.get("providers").render(""))
	}
	if p.Main != "anthropic/claude-haiku-x" || p.Title != "anthropic/claude-haiku-x" {
		t.Errorf("main %q title %q", p.Main, p.Title)
	}
	// A provider block already there keeps its other keys.
	src := strings.Replace(oc, `"providers": {`, `"providers": { "custom": { "options": { "baseURL": "http://localhost" } },`, 1)
	if err := os.WriteFile(filepath.Join(root, OpenCodeCfg), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	apply(t, root, c)
	if got := read(t, root, OpenCodeCfg); !strings.Contains(got, `"baseURL": "http://localhost"`) {
		t.Errorf("an unrelated provider was dropped:\n%s", got)
	}
}

// The diff names each file and shows the model line replaced, and Build writes nothing.
func TestDiff(t *testing.T) {
	root := testRepo(t)
	p, err := Build(root, cfgOf(t, "models:\n  agents:\n    moat-reviewer: prov/fast-1\n"))
	if err != nil {
		t.Fatal(err)
	}
	d := Diff(p)
	if !strings.Contains(d, "--- a/.opencode/agents/moat-reviewer.md\n+++ b/.opencode/agents/moat-reviewer.md\n@@ ") ||
		!strings.Contains(d, "-model: claude-agent/sonnet#medium\n+model: prov/fast-1\n") {
		t.Errorf("diff:\n%s", d)
	}
	if got := read(t, root, OpenCodeDir+"/moat-reviewer.md"); got != sprintf(ocPointer, "moat-reviewer") {
		t.Error("Build wrote a file")
	}
}

func TestValidate(t *testing.T) {
	root := testRepo(t)
	for doc, want := range map[string]string{
		"models:\n  agents:\n    no-such-agent: p/m\n":                         "no such agent",
		"models:\n  agents:\n    committee-chair: {model: p/m, second: p/n}\n": "only the research agents",
		"models:\n  default: justaname\n":                                      "not <provider>/<model>",
		"models:\n  smal_model: p/m\n":                                         "smal_model",
		"models:\n  settings:\n    p/m:\n      provider: [a]\n":                "must be a mapping",
	} {
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(doc), 0o644)
		c, err := Load(dir)
		if err == nil {
			_, err = Build(root, c)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", doc, err, want)
		}
	}
	if c := cfgOf(t, "country: testland\n"); c.Present() {
		t.Error("no models: block read as present")
	}
}

func TestClaudeAlias(t *testing.T) {
	for m, want := range map[string]string{"claude-agent/opus#high": "opus", "anthropic/claude-sonnet-9": "sonnet",
		"router/anthropic/claude-haiku-9.1": "haiku", "prov/deep-model": "", "prov/opusculum": ""} {
		if got, _ := ClaudeAlias(m); got != want {
			t.Errorf("%s: %q, want %q", m, got, want)
		}
	}
}

// The shipped files run the claude preset: applying it only adds small_model to opencode.jsonc.
func TestShippedFilesAreTheClaudePreset(t *testing.T) {
	c := cfgOf(t, `models:
  default: claude-agent/sonnet#medium
  agents:
    scenario-analyst: claude-agent/opus#high
    committee-chair: claude-agent/opus#high
    portfolio-strategist: claude-agent/opus#high
    mix-builder: claude-agent/opus#high
`)
	p, err := Build("../..", c)
	if err != nil {
		t.Fatal(err)
	}
	if got := changes(p); len(got) != 1 || got[0] != OpenCodeCfg {
		t.Fatalf("changes %v\n%s", got, Diff(p))
	}
	d := Diff(p)
	if strings.Count(d, "\n+ ") != 3 || strings.Contains(d, "\n- ") || !strings.Contains(d, `+  "small_model": "claude-agent/sonnet#medium",`) {
		t.Errorf("diff:\n%s", d)
	}
}
