// Package models reads data/config.yaml's models: block (which model runs each analyst, in each
// assistant) and writes it into the agent files and opencode.jsonc (pb models apply).
package models

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/docfmt"
)

// ResearchAgents may name a second model (double research: two independent versions of one file).
var ResearchAgents = []string{"moat-reviewer", "ceo-filter", "scenario-analyst", "news-macro-analyst"}

// Config is data/config.yaml's models: block. Every key is optional: an agent with no model here
// and no default keeps the model its files already name.
type Config struct {
	// Default runs every agent not named under Agents, the conversation (Main) and the title model.
	Default string `yaml:"default,omitempty"`
	// Main is OpenCode's conversation model (opencode.jsonc "model"), where the builder runs.
	Main string `yaml:"main,omitempty"`
	// SmallModel is OpenCode's title model (opencode.jsonc "small_model"): the first message of
	// every untitled session goes to it.
	SmallModel string `yaml:"small_model,omitempty"`
	// Agents names a model per analyst (the .claude/agents/<name>.md file name).
	Agents map[string]Agent `yaml:"agents,omitempty"`
	// Settings are per model (keyed "<provider>/<model>", no "#effort"): its limits and routing.
	Settings map[string]Setting `yaml:"settings,omitempty"`
	// present is false when data/config.yaml has no models: block.
	present bool
}

// Agent is one analyst's entry: a bare model name, or {model, second}.
type Agent struct {
	Model  string `yaml:"model,omitempty"`
	Second string `yaml:"second,omitempty"`
}

// UnmarshalYAML takes "moat-reviewer: <model>" as well as the {model, second} form.
func (a *Agent) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		a.Model = strings.TrimSpace(n.Value)
		return nil
	}
	var v struct {
		Model  string `yaml:"model"`
		Second string `yaml:"second"`
	}
	if err := n.Decode(&v); err != nil {
		return err
	}
	a.Model, a.Second = strings.TrimSpace(v.Model), strings.TrimSpace(v.Second)
	return nil
}

// Setting is what OpenCode is told about one model: providers.<p>.models.<id>.limit, and
// .body.provider (the provider's routing block, passed through as written).
type Setting struct {
	Limit    *Limit    `yaml:"limit,omitempty"`
	Provider yaml.Node `yaml:"provider,omitempty"`
}

// Limit pins a model's context and output tokens, so a catalogue refresh cannot cut them.
type Limit struct {
	Context int `yaml:"context,omitempty"`
	Output  int `yaml:"output,omitempty"`
}

// Present says whether data/config.yaml has a models: block.
func (c Config) Present() bool { return c.present }

// Load reads the models: block of dataDir/config.yaml; no file or no block is an empty Config.
func Load(dataDir string) (Config, error) {
	p := filepath.Join(dataDir, "config.yaml")
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	} else if err != nil {
		return Config{}, err
	}
	var doc struct {
		Models yaml.Node `yaml:"models"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return Config{}, fmt.Errorf("%s: %w", p, err)
	}
	if doc.Models.Kind == 0 {
		return Config{}, nil
	}
	var c Config
	if doc.Models.Tag != "!!null" {
		// Strict: a misspelt key (smal_model) is an error, not a silent no-op.
		b, err := docfmt.MarshalYAML(&doc.Models)
		if err != nil {
			return Config{}, err
		}
		dec := yaml.NewDecoder(bytes.NewReader(b))
		dec.KnownFields(true)
		if err := dec.Decode(&c); err != nil {
			return Config{}, fmt.Errorf("%s: models: %w", p, err)
		}
	}
	c.present = true
	return c, nil
}

// Validate checks names against the agents that exist (the .claude/agents file names).
func (c Config) Validate(agents []string) error {
	var errs []string
	check := func(where, m string) {
		if m == "" {
			return
		}
		if _, _, ok := split(m); !ok {
			errs = append(errs, fmt.Sprintf("%s: %q is not <provider>/<model> (the name OpenCode's /models lists)", where, m))
		}
	}
	check("models.default", c.Default)
	check("models.main", c.Main)
	check("models.small_model", c.SmallModel)
	for _, name := range sortedKeys(c.Agents) {
		a := c.Agents[name]
		if !slices.Contains(agents, name) {
			errs = append(errs, fmt.Sprintf("models.agents.%s: no such agent (agents: %s)", name, strings.Join(agents, ", ")))
			continue
		}
		check("models.agents."+name, a.Model)
		if a.Second != "" && !slices.Contains(ResearchAgents, name) {
			errs = append(errs, fmt.Sprintf("models.agents.%s.second: only the research agents run twice (%s)", name, strings.Join(ResearchAgents, ", ")))
		}
		check("models.agents."+name+".second", a.Second)
	}
	for _, m := range sortedKeys(c.Settings) {
		s := c.Settings[m]
		check("models.settings key", m)
		if strings.Contains(m, "#") {
			errs = append(errs, fmt.Sprintf("models.settings.%s: name the model without its #effort", m))
		}
		if s.Limit != nil && (s.Limit.Context < 0 || s.Limit.Output < 0) {
			errs = append(errs, fmt.Sprintf("models.settings.%s.limit: tokens must be positive", m))
		}
		if s.Provider.Kind != 0 && s.Provider.Kind != yaml.MappingNode {
			errs = append(errs, fmt.Sprintf("models.settings.%s.provider: must be a mapping (the provider's routing block)", m))
		}
	}
	if len(errs) > 0 {
		return errors.New("data/config.yaml " + strings.Join(errs, "; "))
	}
	return nil
}

// AgentModel is the model an agent runs on and where it was set: "config" (its own entry),
// "default" (models.default), or "" (nothing set: the file keeps its own).
func (c Config) AgentModel(name string) (string, string) {
	if m := c.Agents[name].Model; m != "" {
		return m, "config"
	}
	if c.Default != "" {
		return c.Default, "default"
	}
	return "", ""
}

// MainModel is OpenCode's conversation model: main, else default.
func (c Config) MainModel() string { return cmpOr(c.Main, c.Default) }

// TitleModel is OpenCode's small_model: small_model, else default.
func (c Config) TitleModel() string { return cmpOr(c.SmallModel, c.Default) }

// split cuts "<provider>/<model>[#effort]" into the provider and the model id (no effort).
func split(m string) (provider, id string, ok bool) {
	m, _, _ = strings.Cut(m, "#")
	provider, id, ok = strings.Cut(m, "/")
	return provider, id, ok && provider != "" && id != ""
}

// ClaudeAlias is the Claude Code alias (opus, sonnet, haiku) of a Claude model, by its name
// ("claude-agent/opus#high", "anthropic/claude-sonnet-…"); false for any other model.
func ClaudeAlias(m string) (string, bool) {
	m, _, _ = strings.Cut(strings.ToLower(m), "#")
	last := m[strings.LastIndex(m, "/")+1:]
	for _, a := range []string{"opus", "sonnet", "haiku"} {
		if last == a || strings.HasPrefix(last, "claude") && strings.Contains(last, a) {
			return a, true
		}
	}
	return "", false
}

// CodexModel is the model Codex runs: an OpenAI model's id; false for any other provider (Codex
// then keeps the file's value, by default the session's model).
func CodexModel(m string) (string, bool) {
	p, id, ok := split(m)
	if !ok || p != "openai" {
		return "", false
	}
	return id, true
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
