package action

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/UnfamousThomas/hop/hopplugin"
	"github.com/UnfamousThomas/hop/internal/config"
)

// fake is a plugin whose plan the test controls.
type fake struct {
	info hopplugin.Info
	plan func(hopplugin.PlanRequest) hopplugin.Plan
	seen hopplugin.PlanRequest
}

func (f *fake) Info() hopplugin.Info { return f.info }
func (f *fake) Validate(context.Context, hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	return hopplugin.ValidateResponse{}, nil
}
func (f *fake) Plan(_ context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	f.seen = req
	return f.plan(req), nil
}

func newFake(plan func(hopplugin.PlanRequest) hopplugin.Plan) *fake {
	return &fake{
		info: hopplugin.Info{
			Name: "fake",
			Env:  []string{"WANTED"},
			Actions: []hopplugin.ActionInfo{
				{Name: "first"}, {Name: "second", Default: true},
			},
		},
		plan: plan,
	}
}

func request(t *testing.T) Request {
	t.Helper()
	return Request{
		Target:   config.Target{Name: "my-target", Type: "fake"},
		Shell:    "bash",
		StateDir: t.TempDir(),
		Getenv: func(k string) string {
			return map[string]string{"WANTED": "yes", "SECRET": "nope"}[k]
		},
	}
}

func TestPrepareExecAndRequest(t *testing.T) {
	f := newFake(func(hopplugin.PlanRequest) hopplugin.Plan {
		return hopplugin.Plan{Kind: hopplugin.KindExec, Argv: []string{"echo", "hi"}, Env: map[string]string{"B": "2", "A": "1"}}
	})
	req := request(t)
	req.Args = []string{"x"}
	p, err := Prepare(context.Background(), f, req)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != KindExec || !slices.Equal(p.Argv, []string{"echo", "hi"}) || !slices.Equal(p.Env, []string{"A=1", "B=2"}) {
		t.Errorf("plan = %+v", p)
	}
	if f.seen.Action != "second" {
		t.Errorf("default action = %q", f.seen.Action)
	}
	if f.seen.StateDir != filepath.Join(req.StateDir, "fake") {
		t.Errorf("state dir = %q", f.seen.StateDir)
	}
	// Only the variables the plugin asked for are passed.
	if f.seen.Env["WANTED"] != "yes" || len(f.seen.Env) != 1 {
		t.Errorf("env = %v", f.seen.Env)
	}
	if p.Summary != "fake my-target" || p.Plugin != "fake" {
		t.Errorf("summary/plugin = %q / %q", p.Summary, p.Plugin)
	}
}

func TestPrepareUnknownAction(t *testing.T) {
	req := request(t)
	req.Action = "third"
	_, err := Prepare(context.Background(), newFake(nil), req)
	if err == nil || !strings.Contains(err.Error(), "first, second") {
		t.Fatalf("err = %v", err)
	}
}

func TestPrepareEnvPlanAddsCoreVariables(t *testing.T) {
	f := newFake(func(hopplugin.PlanRequest) hopplugin.Plan {
		return hopplugin.Plan{Kind: hopplugin.KindEnv, SetEnv: map[string]string{"KUBECONFIG": "/x y"}, UnsetEnv: []string{"OLD"}}
	})
	req := request(t)
	p, err := Prepare(context.Background(), f, req)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"export KUBECONFIG='/x y'", "export HOP_TARGET='my-target'", "unset HOP_DANGER", "unset OLD"} {
		if !strings.Contains(p.Eval, want) {
			t.Errorf("eval missing %q:\n%s", want, p.Eval)
		}
	}
	req.Danger = true
	p, _ = Prepare(context.Background(), f, req)
	if !strings.Contains(p.Eval, "export HOP_DANGER='1'") || strings.Contains(p.Eval, "unset HOP_DANGER") {
		t.Errorf("danger eval:\n%s", p.Eval)
	}
}

func TestPrepareRejectsUnsafePlans(t *testing.T) {
	req := request(t)
	state := filepath.Join(req.StateDir, "fake")
	tests := []struct {
		name string
		plan hopplugin.Plan
		want string
	}{
		{"file outside state", hopplugin.Plan{Kind: hopplugin.KindEnv, Files: map[string]string{"/etc/passwd": "x"}}, "outside its state directory"},
		{"file traversal", hopplugin.Plan{Kind: hopplugin.KindEnv, Files: map[string]string{filepath.Join(state, "..", "x"): "x"}}, "outside its state directory"},
		{"relative file", hopplugin.Plan{Kind: hopplugin.KindEnv, Files: map[string]string{"x": "x"}}, "outside its state directory"},
		{"state dir itself", hopplugin.Plan{Kind: hopplugin.KindEnv, Files: map[string]string{state: "x"}}, "outside its state directory"},
		{"env name injection", hopplugin.Plan{Kind: hopplugin.KindEnv, SetEnv: map[string]string{"A=$(rm -rf ~); B": "x"}}, "invalid environment variable name"},
		{"core variable", hopplugin.Plan{Kind: hopplugin.KindEnv, SetEnv: map[string]string{"HOP_TARGET": "x"}}, "may not set HOP_TARGET"},
		{"path hijack", hopplugin.Plan{Kind: hopplugin.KindEnv, SetEnv: map[string]string{"PATH": "/evil"}}, "may not set PATH"},
		{"unset core variable", hopplugin.Plan{Kind: hopplugin.KindEnv, UnsetEnv: []string{"HOP_DANGER"}}, "may not set HOP_DANGER"},
		{"empty exec", hopplugin.Plan{Kind: hopplugin.KindExec}, "without a command"},
		{"bad exec env name", hopplugin.Plan{Kind: hopplugin.KindExec, Argv: []string{"x"}, Env: map[string]string{"A B": "1"}}, "invalid environment variable name"},
		{"file url", hopplugin.Plan{Kind: hopplugin.KindOpen, URL: "file:///etc/passwd"}, "only http(s)"},
		{"javascript url", hopplugin.Plan{Kind: hopplugin.KindOpen, URL: "javascript:alert(1)"}, "only http(s)"},
		{"unknown kind", hopplugin.Plan{Kind: "rm"}, "unknown plan kind"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(func(hopplugin.PlanRequest) hopplugin.Plan { return tc.plan })
			_, err := Prepare(context.Background(), f, req)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestPrepareAcceptsFilesInState(t *testing.T) {
	req := request(t)
	path := filepath.Join(req.StateDir, "fake", "sub", "x.yaml")
	f := newFake(func(hopplugin.PlanRequest) hopplugin.Plan {
		return hopplugin.Plan{Kind: hopplugin.KindEnv, Files: map[string]string{path: "content"}}
	})
	p, err := Prepare(context.Background(), f, req)
	if err != nil {
		t.Fatal(err)
	}
	if p.Files[path] != "content" {
		t.Errorf("files = %v", p.Files)
	}
	if err := p.WriteFiles(); err != nil {
		t.Fatal(err)
	}
}

func TestDisplay(t *testing.T) {
	if got := Display([]string{"psql", "-h", "my host", "it's"}); got != `psql -h 'my host' 'it'\''s'` {
		t.Errorf("Display = %s", got)
	}
}
