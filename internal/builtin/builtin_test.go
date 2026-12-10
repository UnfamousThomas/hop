package builtin

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/UnfamousThomas/hop/hopplugin"
	"github.com/UnfamousThomas/hop/internal/kubecfg"
)

func target(name string, fields map[string]any) hopplugin.Target {
	return hopplugin.Target{Name: name, Fields: fields}
}

func TestSSHPlan(t *testing.T) {
	tests := []struct {
		name   string
		fields map[string]any
		action string
		args   []string
		want   []string
	}{
		{"minimal", map[string]any{"host": "h"}, "", nil, []string{"ssh", "h"}},
		{"full", map[string]any{
			"host": "h", "user": "u", "port": 2222, "jump": "jumphost", "identity_file": "/k",
			"options": map[string]any{"B": "2", "A": "1"},
		}, "", nil, []string{"ssh", "-J", "jumphost", "-i", "/k", "-p", "2222", "-o", "A=1", "-o", "B=2", "u@h"}},
		{"no jump", map[string]any{"host": "h", "jump": "none"}, "", nil, []string{"ssh", "-o", "ProxyJump=none", "h"}},
		{"tunnel", map[string]any{"host": "h", "tunnel": true, "forwards": []any{"1:a:2"}}, "",
			nil, []string{"ssh", "-L", "1:a:2", "-N", "-o", "ExitOnForwardFailure=yes", "h"}},
		{"remote command", map[string]any{"host": "h", "command": "sudo -i"}, "", nil, []string{"ssh", "h", "-t", "sudo -i"}},
		{"run action", map[string]any{"host": "h", "user": "u"}, "run", []string{"uptime", "-p"}, []string{"ssh", "u@h", "uptime", "-p"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := SSH{}.Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", tc.fields), Action: tc.action, Args: tc.args})
			if err != nil {
				t.Fatal(err)
			}
			if p.Kind != hopplugin.KindExec || !slices.Equal(p.Argv, tc.want) {
				t.Errorf("argv = %q, want %q", p.Argv, tc.want)
			}
		})
	}
	if _, err := (SSH{}).Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", map[string]any{"host": "h"}), Action: "run"}); err == nil {
		t.Error("run without a command must fail")
	}
}

func TestSSHValidateAndImport(t *testing.T) {
	resp, _ := SSH{}.Validate(context.Background(), hopplugin.ValidateRequest{Targets: []hopplugin.Target{
		target("ok", map[string]any{"host": "h", "port": 22}),
		target("bad", map[string]any{"host": "h", "port": "ssh"}),
	}})
	if len(resp.Errors) != 1 || resp.Errors[0].Target != "bad" {
		t.Errorf("errors = %+v", resp.Errors)
	}

	cfgFile := filepath.Join(t.TempDir(), "config")
	err := os.WriteFile(cfgFile, []byte(`
Host *
    User nobody

Host web1 web1.alias
    HostName web1.example.com
    User alice
    Port 2200
    ProxyJump jumphost

Host db1
    IdentityFile ~/.ssh/db

Host known
    HostName known.example.com
`), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	imp, err := SSH{}.Import(context.Background(), hopplugin.ImportRequest{
		Args:     map[string]string{"file": cfgFile},
		Existing: []hopplugin.Target{target("known", map[string]any{"host": "known.example.com"})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Targets) != 2 {
		t.Fatalf("targets = %v", imp.Targets)
	}
	web := imp.Targets[0]
	if web["name"] != "web1" || web["host"] != "web1.example.com" || web["user"] != "alice" || web["port"] != "2200" || web["jump"] != "jumphost" {
		t.Errorf("web1 = %v", web)
	}
	if db := imp.Targets[1]; db["host"] != "db1" || db["identity_file"] != "~/.ssh/db" {
		t.Errorf("db1 = %v", db)
	}
}

func TestExecPlan(t *testing.T) {
	p, err := Exec{}.Plan(context.Background(), hopplugin.PlanRequest{
		Target: target("x", map[string]any{"command": []any{"psql", "-h"}, "env": map[string]any{"PGUSER": "u"}, "dir": "/tmp"}),
		Args:   []string{"my host"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Argv, []string{"psql", "-h", "my host"}) || p.Env["PGUSER"] != "u" || p.Dir != "/tmp" {
		t.Errorf("plan = %+v", p)
	}
	resp, _ := Exec{}.Validate(context.Background(), hopplugin.ValidateRequest{Targets: []hopplugin.Target{target("empty", nil)}})
	if len(resp.Errors) != 1 {
		t.Errorf("a target without command or shell must be invalid: %+v", resp)
	}
}

func TestURL(t *testing.T) {
	p, err := URL{}.Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", map[string]any{"url": "https://example.com"})})
	if err != nil || p.Kind != hopplugin.KindOpen || p.URL != "https://example.com" {
		t.Fatalf("plan = %+v, err %v", p, err)
	}
	resp, _ := URL{}.Validate(context.Background(), hopplugin.ValidateRequest{Targets: []hopplugin.Target{
		target("file", map[string]any{"url": "file:///etc/passwd"}),
		target("ok", map[string]any{"url": "http://example.com"}),
	}})
	if len(resp.Errors) != 1 || resp.Errors[0].Target != "file" {
		t.Errorf("errors = %+v", resp.Errors)
	}
}

const kubeDoc = `
clusters:
- {name: east-dev, cluster: {server: "https://east-devmaster.example.com"}}
- {name: east-live, cluster: {server: "https://east-livemaster.example.com"}}
contexts:
- {name: billing-dev, context: {cluster: east-dev, namespace: billing-dev}}
- {name: billing-test, context: {cluster: east-dev, namespace: billing-test}}
- {name: billing-live, context: {cluster: east-live, namespace: billing-live}}
- {name: orders-dev, context: {cluster: east-live, namespace: orders-dev}}
`

func fakeKube(t *testing.T, wantPaths ...string) *Kube {
	t.Helper()
	kc, err := kubecfg.Parse([]byte(kubeDoc))
	if err != nil {
		t.Fatal(err)
	}
	return &Kube{Load: func(paths ...string) (*kubecfg.Config, error) {
		if wantPaths != nil && !slices.Equal(paths, wantPaths) {
			t.Errorf("paths = %v, want %v", paths, wantPaths)
		}
		return kc, nil
	}}
}

func TestKubeUse(t *testing.T) {
	sep := string(os.PathListSeparator)
	k := fakeKube(t, "/a", "/b")
	state := t.TempDir()
	req := hopplugin.PlanRequest{
		Target:   target("billing-live", map[string]any{"context": "billing-live"}),
		StateDir: state,
		Env:      map[string]string{"KUBECONFIG": "/a" + sep + "/b"},
	}
	p, err := k.Plan(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(state, "billing-live.yaml")
	if p.Kind != hopplugin.KindEnv || p.SetEnv["KUBECONFIG"] != overlay+sep+"/a"+sep+"/b" || p.SetEnv["HOP_ORIG_KUBECONFIG"] != "/a"+sep+"/b" {
		t.Errorf("plan = %+v", p)
	}
	if got := p.Files[overlay]; !strings.Contains(got, "current-context: billing-live") || strings.Contains(got, "contexts:") {
		t.Errorf("overlay:\n%s", got)
	}

	// A second switch starts from the original kubeconfig, not the overlay.
	req.Env = map[string]string{"KUBECONFIG": overlay + sep + "/a" + sep + "/b", "HOP_ORIG_KUBECONFIG": "/a" + sep + "/b"}
	if _, err := k.Plan(context.Background(), req); err != nil {
		t.Fatal(err)
	}

	// A namespace override shadows the context.
	req.Target = target("billing-live", map[string]any{"context": "billing-live", "namespace": "other"})
	p, err = k.Plan(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Files[overlay]; !strings.Contains(got, "namespace: other") || !strings.Contains(got, "cluster: east-live") {
		t.Errorf("overlay:\n%s", got)
	}
}

func TestKubeKubectlAction(t *testing.T) {
	p, err := fakeKube(t).Plan(context.Background(), hopplugin.PlanRequest{
		Target: target("x", map[string]any{"context": "billing-live", "namespace": "ns"}),
		Action: "kubectl", Args: []string{"get", "pods"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"kubectl", "--context", "billing-live", "--namespace", "ns", "get", "pods"}; !slices.Equal(p.Argv, want) {
		t.Errorf("argv = %q, want %q", p.Argv, want)
	}
}

func TestKubeMissingContext(t *testing.T) {
	_, err := fakeKube(t).Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", map[string]any{"context": "nope"})})
	if err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestKubeCheck(t *testing.T) {
	resp, err := fakeKube(t).Check(context.Background(), hopplugin.CheckRequest{
		Targets: []hopplugin.Target{
			target("ghost", map[string]any{"context": "nope"}),
			target("mine", map[string]any{"context": "billing-dev"}),
		},
		Envs:      []string{"dev", "test", "live"},
		DangerEnv: map[string]bool{"live": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	var warned []string
	var all []string
	for _, f := range resp.Findings {
		all = append(all, f.Subject+": "+f.Message)
		if f.Level == hopplugin.LevelWarn {
			warned = append(warned, f.Subject)
		}
	}
	slices.Sort(warned)
	// A test namespace on a dev cluster is fine; a dev name on a live cluster is not.
	if !slices.Equal(warned, []string{"ghost", "orders-dev"}) {
		t.Errorf("warned = %v\nall: %v", warned, all)
	}
	if !strings.Contains(strings.Join(all, "\n"), "3 contexts have no target") {
		t.Errorf("findings: %v", all)
	}
}

func TestKubeImport(t *testing.T) {
	resp, err := fakeKube(t).Import(context.Background(), hopplugin.ImportRequest{
		Existing: []hopplugin.Target{target("mine", map[string]any{"context": "billing-dev"})},
		Envs:     []string{"dev", "test", "live"},
		Aliases:  map[string]string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Targets) != 3 {
		t.Fatalf("targets = %v (billing-dev is covered)", resp.Targets)
	}
	first := resp.Targets[0]
	if first["context"] != "billing-live" || first["env"] != "live" || first["cluster"] != "east-live" || first["ns"] != "billing-live" {
		t.Errorf("first = %v", first)
	}
}

func TestEveryBuiltinDescribesItself(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range All() {
		info := p.Info()
		if info.Name == "" || info.Description == "" || len(info.Actions) == 0 {
			t.Errorf("incomplete info: %+v", info)
		}
		if seen[info.Name] {
			t.Errorf("duplicate plugin %q", info.Name)
		}
		seen[info.Name] = true
		if info.NameField != "" && !slices.ContainsFunc(info.Fields, func(f hopplugin.Field) bool { return f.Name == info.NameField }) {
			t.Errorf("%s: name_field %q is not a field", info.Name, info.NameField)
		}
	}
	for _, want := range []string{"kube", "ssh", "exec", "url"} {
		if !seen[want] {
			t.Errorf("missing built-in %q", want)
		}
	}
}
