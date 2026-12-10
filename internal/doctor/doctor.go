// Package doctor asks every plugin in use to validate and lint its targets.
package doctor

import (
	"context"
	"fmt"

	"github.com/UnfamousThomas/hop/hopplugin"
	"github.com/UnfamousThomas/hop/internal/config"
)

// Plugins looks plugins up by name (satisfied by *plugin.Registry).
type Plugins interface {
	Get(name string) (hopplugin.Plugin, error)
}

// Run validates the targets of each plugin in use and runs the plugin's own
// checks. A plugin that fails is reported as a finding, not as an error.
func Run(ctx context.Context, cfg *config.Config, plugins Plugins, getenv func(string) string) []hopplugin.Finding {
	var out []hopplugin.Finding
	for _, name := range cfg.Plugins {
		p, err := plugins.Get(name)
		if err != nil {
			out = append(out, hopplugin.Finding{Level: hopplugin.LevelWarn, Subject: name, Message: err.Error()})
			continue
		}
		info := p.Info()
		var targets []hopplugin.Target
		for _, t := range cfg.Targets {
			if t.Type == name {
				targets = append(targets, t.ToPlugin())
			}
		}

		vresp, err := p.Validate(ctx, hopplugin.ValidateRequest{Targets: targets})
		if err != nil {
			out = append(out, hopplugin.Finding{Level: hopplugin.LevelWarn, Subject: name, Message: "validate failed: " + err.Error()})
		}
		for _, e := range vresp.Errors {
			out = append(out, hopplugin.Finding{Level: hopplugin.LevelWarn, Subject: e.Target, Message: e.Message})
		}

		chk, ok := p.(hopplugin.Checker)
		if !info.Check || !ok {
			continue
		}
		env := map[string]string{}
		for _, k := range info.Env {
			if v := getenv(k); v != "" {
				env[k] = v
			}
		}
		cresp, err := chk.Check(ctx, hopplugin.CheckRequest{
			Targets: targets, Envs: cfg.Envs, DangerEnv: cfg.DangerEnv(), Aliases: cfg.AliasMap(), Env: env,
		})
		if err != nil {
			out = append(out, hopplugin.Finding{Level: hopplugin.LevelWarn, Subject: name, Message: "check failed: " + err.Error()})
			continue
		}
		out = append(out, cresp.Findings...)
	}
	return out
}

// Format renders a finding as one line.
func Format(f hopplugin.Finding) string {
	return fmt.Sprintf("%-4s %s: %s", f.Level, f.Subject, f.Message)
}
