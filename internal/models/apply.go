package models

// apply.go - what pb models apply writes: the model: line of each agent file in the three
// assistants' folders, the second-model OpenCode pointers, and opencode.jsonc's model,
// small_model and providers.<p>.models.<id> (limit, body.provider).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Folders of the three assistants, relative to the repository root.
const (
	ClaudeDir   = ".claude/agents"
	CodexDir    = ".codex/agents"
	OpenCodeDir = ".opencode/agents"
	OpenCodeCfg = "opencode.jsonc"
)

// secondMark is the first comment line of a pointer pb models apply wrote for a second model; a
// file that has it is pb's to rewrite or remove.
const secondMark = "# Written by pb models apply"

// Change is one file pb models apply writes (New: did not exist; Remove: deleted).
type Change struct {
	Path     string `json:"path" yaml:"path"`
	Old, New string `json:"-" yaml:"-"`
	Created  bool   `json:"created,omitempty" yaml:"created,omitempty"`
	Removed  bool   `json:"removed,omitempty" yaml:"removed,omitempty"`
}

// Row is which model each assistant runs for one agent, after apply.
type Row struct {
	Agent string `json:"agent" yaml:"agent"`
	// From is where the OpenCode model comes from: config (models.agents), default, or file.
	From     string `json:"from" yaml:"from"`
	OpenCode string `json:"opencode" yaml:"opencode"`
	Claude   string `json:"claude_code" yaml:"claude_code"`
	Codex    string `json:"codex" yaml:"codex"`
	// Second is the double research's second model (OpenCode agent <agent>-second).
	Second       string   `json:"second,omitempty" yaml:"second,omitempty"`
	SecondClaude string   `json:"second_claude_code,omitempty" yaml:"second_claude_code,omitempty"`
	Notes        []string `json:"notes,omitempty" yaml:"notes,omitempty"`
}

// Plan is everything apply would write, and the resulting model per assistant.
type Plan struct {
	Changes []Change `json:"changes" yaml:"changes"`
	Rows    []Row    `json:"agents" yaml:"agents"`
	// Main and Title are opencode.jsonc's "model" and "small_model" after apply ("" when unset).
	Main  string   `json:"opencode_main" yaml:"opencode_main"`
	Title string   `json:"opencode_small_model" yaml:"opencode_small_model"`
	Notes []string `json:"notes,omitempty" yaml:"notes,omitempty"`
}

// Agents lists the analysts: the .claude/agents/<name>.md files under root.
func Agents(root string) ([]string, error) {
	ms, err := filepath.Glob(filepath.Join(root, ClaudeDir, "*.md"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range ms {
		out = append(out, strings.TrimSuffix(filepath.Base(m), ".md"))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no agents under %s", filepath.Join(root, ClaudeDir))
	}
	sort.Strings(out)
	return out, nil
}

var (
	mdModelRe   = regexp.MustCompile(`(?m)^model:[ \t]*(.*?)[ \t]*$`)
	tomlModelRe = regexp.MustCompile(`(?m)^model[ \t]*=[ \t]*"(.*)"[ \t]*$`)
	descTomlRe  = regexp.MustCompile(`(?m)^description[ \t]*=.*$`)
	descMdRe    = regexp.MustCompile(`(?m)^description:[ \t]*(.*)$`)
)

// frontModel is a Markdown file's frontmatter model: value ("" when none).
func frontModel(doc string) string {
	fm, _, ok := frontmatter(doc)
	if !ok {
		return ""
	}
	if m := mdModelRe.FindStringSubmatch(fm); m != nil {
		return strings.Trim(m[1], `"'`)
	}
	return ""
}

// frontmatter splits "---\n<fm>\n---\n<body>".
func frontmatter(doc string) (fm, rest string, ok bool) {
	if !strings.HasPrefix(doc, "---\n") {
		return "", "", false
	}
	end := strings.Index(doc[4:], "\n---")
	if end < 0 {
		return "", "", false
	}
	return doc[4 : 4+end+1], doc[4+end+1:], true
}

// setFrontModel puts model: m in the frontmatter (replaced, else added as its last line).
func setFrontModel(doc, m string) (string, error) {
	fm, rest, ok := frontmatter(doc)
	if !ok {
		return "", errors.New("no frontmatter")
	}
	if mdModelRe.MatchString(fm) {
		fm = mdModelRe.ReplaceAllLiteralString(fm, "model: "+m)
	} else {
		fm += "model: " + m + "\n"
	}
	return "---\n" + fm + rest, nil
}

// setTomlModel puts model = "m" after the description line (replaced when there is one).
func setTomlModel(doc, m string) string {
	line := "model = " + strconv.Quote(m)
	if tomlModelRe.MatchString(doc) {
		return tomlModelRe.ReplaceAllLiteralString(doc, line)
	}
	if loc := descTomlRe.FindStringIndex(doc); loc != nil {
		return doc[:loc[1]] + "\n" + line + doc[loc[1]:]
	}
	return line + "\n" + doc
}

// Build works out every change for cfg under root, without writing.
func Build(root string, cfg Config) (Plan, error) {
	agents, err := Agents(root)
	if err != nil {
		return Plan{}, err
	}
	if err := cfg.Validate(agents); err != nil {
		return Plan{}, err
	}
	var p Plan
	var keepClaude, keepCodex []string
	files := map[string]*Change{}
	read := func(rel string) (string, bool, error) {
		if c, ok := files[rel]; ok {
			return c.New, !c.Created, nil
		}
		b, err := os.ReadFile(filepath.Join(root, rel))
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return string(b), true, err
	}
	write := func(rel, old, content string, exists bool) {
		if c, ok := files[rel]; ok {
			c.New = content
			return
		}
		if exists && old == content {
			return
		}
		files[rel] = &Change{Path: rel, Old: old, New: content, Created: !exists}
	}
	for _, a := range agents {
		row := Row{Agent: a, From: "file"}
		m, from := cfg.AgentModel(a)
		// OpenCode runs any provider.
		ocRel := filepath.Join(OpenCodeDir, a+".md")
		oc, ocOK, err := read(ocRel)
		if err != nil {
			return Plan{}, err
		}
		if m != "" && ocOK {
			nd, err := setFrontModel(oc, m)
			if err != nil {
				return Plan{}, fmt.Errorf("%s: %w", ocRel, err)
			}
			write(ocRel, oc, nd, true)
			row.From = from
			row.OpenCode = m
		} else {
			row.OpenCode = frontModel(oc)
			if !ocOK {
				row.OpenCode = "(no " + ocRel + ")"
			}
		}
		// Claude Code takes a Claude alias only; another provider's model leaves its alias.
		clRel := filepath.Join(ClaudeDir, a+".md")
		cl, _, err := read(clRel)
		if err != nil {
			return Plan{}, err
		}
		row.Claude = frontModel(cl)
		if m != "" {
			if alias, ok := ClaudeAlias(m); ok {
				nd, err := setFrontModel(cl, alias)
				if err != nil {
					return Plan{}, fmt.Errorf("%s: %w", clRel, err)
				}
				write(clRel, cl, nd, true)
				row.Claude = alias
			} else {
				keepClaude = append(keepClaude, a)
			}
		}
		// Codex runs an OpenAI model; any other leaves the file (no model line: the session's).
		cxRel := filepath.Join(CodexDir, a+".toml")
		cx, cxOK, err := read(cxRel)
		if err != nil {
			return Plan{}, err
		}
		row.Codex = "the session's model"
		if mm := tomlModelRe.FindStringSubmatch(cx); mm != nil {
			row.Codex = mm[1]
		}
		if id, ok := CodexModel(m); ok && cxOK {
			write(cxRel, cx, setTomlModel(cx, id), true)
			row.Codex = id
		} else if m != "" {
			keepCodex = append(keepCodex, a)
		}
		// The second model: an OpenCode pointer of its own; Claude Code passes the alias when it
		// spawns the agent a second time.
		secRel := filepath.Join(OpenCodeDir, a+"-second.md")
		sec, secOK, err := read(secRel)
		if err != nil {
			return Plan{}, err
		}
		if s := cfg.Agents[a].Second; s != "" {
			row.Second = s
			if ocOK {
				write(secRel, sec, secondPointer(oc, a, s), secOK)
			}
			if alias, ok := ClaudeAlias(s); ok {
				row.SecondClaude = alias
			} else {
				row.Notes = append(row.Notes, "the second model runs in OpenCode only (agent "+a+"-second); Claude Code and Codex run the agent once")
			}
		} else if secOK && strings.Contains(sec, secondMark) && cfg.Present() {
			files[secRel] = &Change{Path: secRel, Old: sec, Removed: true}
		}
		p.Rows = append(p.Rows, row)
	}
	if len(keepClaude) > 0 {
		p.Notes = append(p.Notes, "Claude Code runs Claude models only: "+strings.Join(keepClaude, ", ")+" keep their Claude alias in "+ClaudeDir)
	}
	if len(keepCodex) > 0 {
		p.Notes = append(p.Notes, "Codex is given OpenAI models only: "+strings.Join(keepCodex, ", ")+" keep their "+CodexDir+" value")
	}
	if err := openCodeConfig(root, cfg, read, write, &p); err != nil {
		return Plan{}, err
	}
	var keys []string
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p.Changes = append(p.Changes, *files[k])
	}
	return p, nil
}

// secondPointer is the OpenCode pointer of an agent's second model: the first pointer with the
// model replaced, marked as pb's, and its description saying which version it writes.
func secondPointer(first, agent, model string) string {
	nd, err := setFrontModel(first, model)
	if err != nil {
		nd = first
	}
	nd = descMdRe.ReplaceAllStringFunc(nd, func(line string) string {
		d := strings.TrimSpace(strings.TrimPrefix(line, "description:"))
		if uq, err := strconv.Unquote(d); err == nil {
			d = uq
		}
		return "description: " + strconv.Quote("Second model of "+agent+" (double research): the same analyst, writing the <file>.b.md version. "+d)
	})
	head := secondMark + ` from data/config.yaml (models.agents.` + agent + `.second); it is removed when that key is unset.
# The double research's second version: the task names the file to write, <file>.b.md.
`
	return "---\n" + head + strings.TrimPrefix(nd, "---\n")
}

// openCodeConfig sets opencode.jsonc's model, small_model and the per-model limits and routing.
func openCodeConfig(root string, cfg Config, read func(string) (string, bool, error), write func(string, string, string, bool), p *Plan) error {
	src, ok, err := read(OpenCodeCfg)
	if err != nil {
		return err
	}
	if !ok {
		if cfg.MainModel() != "" || cfg.TitleModel() != "" || len(cfg.Settings) > 0 {
			p.Notes = append(p.Notes, "no "+OpenCodeCfg+" at the root: its model, small_model and limits are not written")
		}
		return nil
	}
	doc := src
	if m := cfg.MainModel(); m != "" {
		if doc, err = setTop(doc, "model", jstr(m).raw, nil); err != nil {
			return fmt.Errorf("%s: %w", OpenCodeCfg, err)
		}
	}
	if m := cfg.TitleModel(); m != "" {
		doc, err = setTop(doc, "small_model", jstr(m).raw, []string{
			"The title model (pb models apply): OpenCode sends the first message of every untitled session",
			"to it. Unset, it picks a catalogue default outside the provider settings below."}, "model")
		if err != nil {
			return fmt.Errorf("%s: %w", OpenCodeCfg, err)
		}
	}
	if len(cfg.Settings) > 0 {
		cur, err := topValue(doc, "providers")
		if err != nil {
			return fmt.Errorf("%s: %w", OpenCodeCfg, err)
		}
		prov := &jv{kind: 'o'}
		if cur != "" {
			if prov, err = parseJV(cur); err != nil || prov.kind != 'o' {
				return fmt.Errorf("%s: providers is not an object: %v", OpenCodeCfg, err)
			}
		}
		for _, name := range sortedKeys(cfg.Settings) {
			s := cfg.Settings[name]
			pv, id, _ := split(name)
			mod := prov.child(pv).child("models").child(id)
			if s.Limit != nil {
				lim := mod.child("limit")
				if s.Limit.Context > 0 {
					lim.set("context", jnum(s.Limit.Context))
				}
				if s.Limit.Output > 0 {
					lim.set("output", jnum(s.Limit.Output))
				}
			}
			if s.Provider.Kind != 0 {
				v, err := fromYAML(&s.Provider)
				if err != nil {
					return fmt.Errorf("models.settings.%s.provider: %w", name, err)
				}
				mod.child("body").set("provider", v)
			}
		}
		doc, err = setTop(doc, "providers", prov.render("  "), []string{
			"Per model (pb models apply, from data/config.yaml models.settings): limit pins the context and",
			"output tokens against a catalogue refresh; body.provider is the provider's routing block."}, "small_model", "model")
		if err != nil {
			return fmt.Errorf("%s: %w", OpenCodeCfg, err)
		}
	}
	write(OpenCodeCfg, src, doc, true)
	main, _ := topValue(doc, "model")
	title, _ := topValue(doc, "small_model")
	p.Main, _ = strconv.Unquote(main)
	p.Title, _ = strconv.Unquote(title)
	if p.Title == "" {
		p.Notes = append(p.Notes, "small_model is unset: OpenCode titles each untitled session with a catalogue default model of its own; set models.small_model or models.default")
	}
	return nil
}

// Write applies the plan's changes under root.
func Write(root string, p Plan, writeFile func(string, []byte) error) error {
	for _, c := range p.Changes {
		path := filepath.Join(root, c.Path)
		if c.Removed {
			if err := os.Remove(path); err != nil {
				return err
			}
			continue
		}
		if err := writeFile(path, []byte(c.New)); err != nil {
			return err
		}
	}
	return nil
}
