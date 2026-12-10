package main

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

func fakeKube(t *testing.T, wantPaths ...string) *kubePlugin {
	t.Helper()
	kc, err := kubecfg.Parse([]byte(kubeDoc))
	if err != nil {
		t.Fatal(err)
	}
	return &kubePlugin{Load: func(paths ...string) (*kubecfg.Config, error) {
		if wantPaths != nil && !slices.Equal(paths, wantPaths) {
			t.Errorf("paths = %v, want %v", paths, wantPaths)
		}
		return kc, nil
	}}
}

func TestUse(t *testing.T) {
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

	req.Env = map[string]string{"KUBECONFIG": overlay + sep + "/a" + sep + "/b", "HOP_ORIG_KUBECONFIG": "/a" + sep + "/b"}
	if _, err := k.Plan(context.Background(), req); err != nil {
		t.Fatal(err)
	}

	req.Target = target("billing-live", map[string]any{"context": "billing-live", "namespace": "other"})
	p, err = k.Plan(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Files[overlay]; !strings.Contains(got, "namespace: other") || !strings.Contains(got, "cluster: east-live") {
		t.Errorf("overlay:\n%s", got)
	}
}

func TestKubectlAction(t *testing.T) {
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

func TestMissingContext(t *testing.T) {
	_, err := fakeKube(t).Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", map[string]any{"context": "nope"})})
	if err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestCheck(t *testing.T) {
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

	if !slices.Equal(warned, []string{"ghost", "orders-dev"}) {
		t.Errorf("warned = %v\nall: %v", warned, all)
	}
	if !strings.Contains(strings.Join(all, "\n"), "3 contexts have no target") {
		t.Errorf("findings: %v", all)
	}
}

func TestImport(t *testing.T) {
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
	if first["context"] != "billing-live" || first["env"] != "live" || first["cluster"] != "east-live" || first["namespace"] != "billing-live" {
		t.Errorf("first = %v", first)
	}
}
