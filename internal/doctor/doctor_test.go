package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/UnfamousThomas/hop/hopplugin"
	"github.com/UnfamousThomas/hop/internal/config"
)

type checkPlugin struct {
	name    string
	invalid string
	checks  bool
	seen    hopplugin.CheckRequest
}

func (c *checkPlugin) Info() hopplugin.Info {
	return hopplugin.Info{Name: c.name, Check: c.checks, Fields: []hopplugin.Field{{Name: "x"}}}
}

func (c *checkPlugin) Validate(_ context.Context, req hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	var resp hopplugin.ValidateResponse
	for _, t := range req.Targets {
		if t.Name == c.invalid {
			resp.Errors = append(resp.Errors, hopplugin.TargetError{Target: t.Name, Message: "bad target"})
		}
	}
	return resp, nil
}

func (*checkPlugin) Plan(context.Context, hopplugin.PlanRequest) (hopplugin.Plan, error) {
	return hopplugin.Plan{}, nil
}

func (c *checkPlugin) Check(_ context.Context, req hopplugin.CheckRequest) (hopplugin.CheckResponse, error) {
	c.seen = req
	return hopplugin.CheckResponse{Findings: []hopplugin.Finding{{Level: hopplugin.LevelInfo, Subject: c.name, Message: "checked"}}}, nil
}

type plugins map[string]hopplugin.Plugin

func (p plugins) Get(name string) (hopplugin.Plugin, error) {
	if pl, ok := p[name]; ok {
		return pl, nil
	}
	return nil, errors.New("no plugin named " + name)
}

type infoReg map[string]hopplugin.Plugin

func (r infoReg) Info(name string) (hopplugin.Info, error) {
	p, err := plugins(r).Get(name)
	if err != nil {
		return hopplugin.Info{}, err
	}
	return p.Info(), nil
}

func TestRunValidatesAndChecksEachPlugin(t *testing.T) {
	a := &checkPlugin{name: "alpha", invalid: "a2", checks: true}
	b := &checkPlugin{name: "beta"} // no checks
	all := infoReg{"alpha": a, "beta": b}
	doc, err := config.Parse([]byte(`
aliases: {live: [prod]}
alpha:
  targets:
    - {name: a1, env: dev}
    - {name: a2, env: prod}
beta:
  targets:
    - {name: b1}
`))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Build("", all, []string{"x"}, []config.Document{doc})
	if err != nil {
		t.Fatal(err)
	}

	findings := Run(context.Background(), cfg, plugins(all), func(string) string { return "" })
	var lines []string
	for _, f := range findings {
		lines = append(lines, Format(f))
	}
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"warn a2: bad target", "info alpha: checked"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "beta: checked") {
		t.Errorf("beta does not check:\n%s", joined)
	}
	// The plugin only receives its own targets, plus what it needs to judge environments.
	if len(a.seen.Targets) != 2 || a.seen.Aliases["prod"] != "live" || !a.seen.DangerEnv["live"] {
		t.Errorf("check request = %+v", a.seen)
	}
}

func TestMissingPluginIsAFinding(t *testing.T) {
	cfg := &config.Config{Plugins: []string{"gone"}}
	findings := Run(context.Background(), cfg, plugins{}, func(string) string { return "" })
	if len(findings) != 1 || findings[0].Level != hopplugin.LevelWarn || !strings.Contains(findings[0].Message, "gone") {
		t.Errorf("findings = %+v", findings)
	}
}
