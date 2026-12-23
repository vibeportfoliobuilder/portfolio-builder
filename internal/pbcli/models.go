package pbcli

// models.go - pb models: which model each analyst runs in each assistant (data/config.yaml's
// models: block), and pb models apply, which writes it into the agent files and opencode.jsonc.

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/models"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/store"
)

const modelsLong = `data/config.yaml's models: block names the model each analyst runs on:
  models:
    default: <provider>/<model>      # every agent not named below, the conversation and the title model
    main: <provider>/<model>         # optional: OpenCode's conversation model (where the builder runs)
    small_model: <provider>/<model>  # optional: OpenCode's title model (unset: default)
    agents:
      scenario-analyst: <provider>/<model>[#effort]
      moat-reviewer: {model: <provider>/<model>, second: <provider>/<model>}
    settings:                        # optional, per model (no #effort)
      <provider>/<model>:
        limit: {context: <tokens>, output: <tokens>}
        provider: {...}              # the provider's routing block, written as given
Names are OpenCode's (<provider>/<model>, as its /models lists; "#high" is the effort). second: is
for the research agents only (moat-reviewer, ceo-filter, scenario-analyst, news-macro-analyst): the
double research runs them twice and pb run merge joins the two files. An agent with no entry and no
default keeps the model its files name. README "Choosing the models" lists the presets.
Where each assistant runs what:
  OpenCode     .opencode/agents/<agent>.md model: (any provider), <agent>-second.md for second:,
               opencode.jsonc "model" (main), "small_model", providers.<p>.models.<id>.limit and
               .body.provider (settings)
  Claude Code  .claude/agents/<agent>.md model: takes a Claude alias only (opus, sonnet, haiku): an
               agent set to another provider's model keeps its alias there
  Codex        .codex/agents/<agent>.toml model = an OpenAI model only; otherwise the file stays
               (no model line: the session's model)`

func modelsCmd(e *env) *cobra.Command {
	var root string
	plan := func() (models.Plan, models.Config, string, error) {
		r := root
		if r == "" {
			abs, err := filepath.Abs(e.data)
			if err != nil {
				return models.Plan{}, models.Config{}, "", err
			}
			r = filepath.Dir(abs)
		}
		cfg, err := models.Load(e.data)
		if err != nil {
			return models.Plan{}, cfg, r, err
		}
		p, err := models.Build(r, cfg)
		return p, cfg, r, err
	}
	c := &cobra.Command{
		Use:   "models",
		Short: "Show which model each analyst runs in OpenCode, Claude Code and Codex (data/config.yaml: models:)",
		Long: modelsLong + `

pb models prints, per agent, the model each assistant runs once pb models apply has written the
files (from: config, default, or file when nothing is set), the second model, and pending: the
files apply would still change (empty when the files are in step). Read-only.
Example:
  pb models --md`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			p, cfg, _, err := plan()
			if err != nil {
				return err
			}
			if e.md {
				return e.writeModelsMD(p, cfg, false)
			}
			return e.printJSON(modelsOut(p, cfg))
		},
	}
	c.PersistentFlags().StringVar(&root, "root", "", "the repository folder holding .opencode, .claude, .codex and opencode.jsonc (default: the data folder's parent)")
	var dry bool
	apply := &cobra.Command{
		Use:   "apply [--dry-run]",
		Short: "Write data/config.yaml's models: into the agent files and opencode.jsonc",
		Long: modelsLong + `

apply rewrites only the model: lines (and adds or removes the <agent>-second.md pointers it wrote),
and in opencode.jsonc only "model", "small_model" and "providers", leaving the rest of the file as
it is; comments inside "providers" are not kept. Nothing else in an agent file changes, so it is not
a prompt change. It prints the files written and which assistant runs which model.
--dry-run prints the changes as a unified diff and writes nothing.
Examples:
  pb models apply --dry-run
  pb models apply --md          # or: make models`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			p, cfg, r, err := plan()
			if err != nil {
				return err
			}
			if !cfg.Present() {
				return fmt.Errorf("data/config.yaml has no models: block: nothing to apply (pb models apply --help shows the block)")
			}
			if dry {
				d := models.Diff(p)
				if d == "" {
					d = "no changes: the files already run the configured models\n"
				}
				_, err := fmt.Fprint(e.out, d)
				return err
			}
			if err := models.Write(r, p, store.WriteFileAtomic); err != nil {
				return err
			}
			if e.md {
				return e.writeModelsMD(p, cfg, true)
			}
			out := modelsOut(p, cfg)
			delete(out, "pending")
			out["written"] = changedPaths(p)
			return e.printJSON(out)
		},
	}
	apply.Flags().BoolVar(&dry, "dry-run", false, "print the diff and write nothing")
	c.AddCommand(apply)
	return c
}

func changedPaths(p models.Plan) []string {
	out := []string{}
	for _, ch := range p.Changes {
		s := ch.Path
		switch {
		case ch.Created:
			s += " (new)"
		case ch.Removed:
			s += " (removed)"
		}
		out = append(out, s)
	}
	return out
}

func modelsOut(p models.Plan, cfg models.Config) map[string]any {
	out := map[string]any{
		"configured":           cfg.Present(),
		"agents":               p.Rows,
		"opencode_main":        p.Main,
		"opencode_small_model": p.Title,
		"pending":              changedPaths(p),
	}
	if !cfg.Present() {
		out["note"] = "data/config.yaml has no models: block: the files' own models (pb models --help shows the block)"
	}
	if len(p.Notes) > 0 {
		out["notes"] = p.Notes
	}
	return out
}

func (e *env) writeModelsMD(p models.Plan, cfg models.Config, applied bool) error {
	var b strings.Builder
	b.WriteString("# Models per agent and assistant\n\n")
	if !cfg.Present() {
		b.WriteString("data/config.yaml has no models: block: the files' own models.\n\n")
	}
	b.WriteString("| Agent | From | OpenCode | Claude Code | Codex | Second (OpenCode / Claude Code) |\n|---|---|---|---|---|---|\n")
	var notes []string
	for _, r := range p.Rows {
		sec := "-"
		if r.Second != "" {
			sec = r.Second + " / " + cmpOr(r.SecondClaude, "not a Claude model")
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", r.Agent, r.From, r.OpenCode, cmpOr(r.Claude, "-"), r.Codex, sec)
		for _, n := range r.Notes {
			notes = append(notes, r.Agent+": "+n)
		}
	}
	fmt.Fprintf(&b, "\nOpenCode conversation (opencode.jsonc model): %s; title model (small_model): %s\n",
		cmpOr(p.Main, "DATA UNAVAILABLE (not set)"), cmpOr(p.Title, "not set"))
	notes = append(notes, p.Notes...)
	if len(notes) > 0 {
		b.WriteString("\n## Notes\n")
		for _, n := range notes {
			b.WriteString("- " + n + "\n")
		}
	}
	label := "Pending (pb models apply would write)"
	if applied {
		label = "Written"
	}
	if ch := changedPaths(p); len(ch) > 0 {
		fmt.Fprintf(&b, "\n%s: %s\n", label, strings.Join(ch, ", "))
	} else if !applied {
		b.WriteString("\nThe files are in step with data/config.yaml.\n")
	}
	_, err := fmt.Fprint(e.out, b.String())
	return err
}
