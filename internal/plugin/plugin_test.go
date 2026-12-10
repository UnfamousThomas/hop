package plugin

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/UnfamousThomas/hop/hopplugin"
	"github.com/UnfamousThomas/hop/internal/builtin"
)

// installDocker builds the example plugin from the repository into a fresh
// plugins directory, exercising the real wire protocol.
func installDocker(t *testing.T) *Registry {
	t.Helper()
	if testing.Short() {
		t.Skip("builds a plugin")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	reg := NewRegistry(t.TempDir(), builtin.All()...)
	src, err := ResolveSource(filepath.Join("..", "..", "plugins", "hop-docker"))
	if err != nil {
		t.Fatal(err)
	}
	if src.Kind != "dir" || src.Name != "docker" {
		t.Fatalf("source = %+v", src)
	}
	info, err := reg.Install(context.Background(), src, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if info.Name != "docker" || info.Protocol != hopplugin.ProtocolVersion {
		t.Fatalf("info = %+v", info)
	}
	return reg
}

func TestInstallAndUseExternalPlugin(t *testing.T) {
	reg := installDocker(t)

	if got := reg.Installed(); !slices.Equal(got, []string{"docker"}) {
		t.Fatalf("installed = %v", got)
	}
	p, err := reg.Get("docker")
	if err != nil {
		t.Fatal(err)
	}
	if p.Info().NameField != "container" || len(p.Info().Commands) != 1 {
		t.Errorf("info = %+v", p.Info())
	}

	plan, err := p.Plan(context.Background(), hopplugin.PlanRequest{
		Target: hopplugin.Target{Name: "api", Fields: map[string]any{"container": "example-api", "context": "remote"}},
		Action: "logs",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"docker", "--context", "remote", "logs", "-f", "--tail", "100", "example-api"}
	if plan.Kind != hopplugin.KindExec || !slices.Equal(plan.Argv, want) {
		t.Errorf("plan = %+v", plan)
	}

	// Errors from the plugin come back with its name.
	_, err = p.Plan(context.Background(), hopplugin.PlanRequest{Target: hopplugin.Target{Name: "x"}, Action: "nonsense"})
	if err == nil || !strings.Contains(err.Error(), "plugin docker plan") || !strings.Contains(err.Error(), "unknown action") {
		t.Errorf("err = %v", err)
	}

	ck, ok := p.(hopplugin.Checker)
	if !ok {
		t.Fatal("external plugins implement Checker")
	}
	if _, err := ck.Check(context.Background(), hopplugin.CheckRequest{}); err != nil {
		t.Errorf("check: %v", err)
	}
}

func TestInfoIsCachedUntilTheBinaryChanges(t *testing.T) {
	reg := installDocker(t)
	cache := filepath.Join(reg.Dir(), "hop-docker"+exeSuffix()+".json")
	if _, err := os.Stat(cache); err == nil {
		t.Fatal("install must not leave a stale cache")
	}
	if _, err := reg.Info("docker"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cache); err != nil {
		t.Fatalf("describing the plugin should write the cache: %v", err)
	}

	// A fresh registry uses the cache; replacing the binary invalidates it.
	reg2 := NewRegistry(reg.Dir(), builtin.All()...)
	if _, err := reg2.Info("docker"); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(reg.Dir(), "hop-docker"+exeSuffix())
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho broken >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRegistry(reg.Dir(), builtin.All()...).Info("docker"); err == nil {
		t.Error("a changed binary must be described again (and this one is broken)")
	}
}

func TestRemoveAndErrors(t *testing.T) {
	reg := installDocker(t)
	if err := reg.Remove("docker"); err != nil {
		t.Fatal(err)
	}
	if got := reg.Installed(); len(got) != 0 {
		t.Errorf("installed after remove = %v", got)
	}
	if _, err := reg.Get("docker"); err == nil || !strings.Contains(err.Error(), "hop plugin install") {
		t.Errorf("err = %v", err)
	}
	if err := reg.Remove("ssh"); err == nil || !strings.Contains(err.Error(), "built-in") {
		t.Errorf("removing a built-in: %v", err)
	}
}

func TestBuiltinsCannotBeReplaced(t *testing.T) {
	reg := NewRegistry(t.TempDir(), builtin.All()...)
	_, err := reg.Install(context.Background(), Source{Kind: "file", Value: "x", Name: "ssh"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "built-in") {
		t.Errorf("err = %v", err)
	}
}

func TestPluginNamesCannotEscapeTheDirectory(t *testing.T) {
	reg := NewRegistry(t.TempDir(), builtin.All()...)
	for _, name := range []string{"../evil", "a/b", "", "Up", "-x", ".."} {
		if _, err := reg.Get(name); err == nil {
			t.Errorf("Get(%q) must fail", name)
		}
	}
}

func TestUnknownPluginMessage(t *testing.T) {
	reg := NewRegistry(t.TempDir(), builtin.All()...)
	_, err := reg.Info("nope")
	if err == nil || !strings.Contains(err.Error(), "built in: exec, kube, ssh, url") {
		t.Errorf("err = %v", err)
	}
}

func TestResolveSource(t *testing.T) {
	dir := t.TempDir()
	hopFoo := filepath.Join(dir, "hop-foo")
	if err := os.Mkdir(hopFoo, 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		arg  string
		want Source
	}{
		{"docker", Source{Kind: "go", Value: FirstPartyBase + "/hop-docker@latest", Name: "docker"}},
		{"hop-docker", Source{Kind: "go", Value: FirstPartyBase + "/hop-docker@latest", Name: "docker"}},
		{"github.com/someone/hop-foo", Source{Kind: "go", Value: "github.com/someone/hop-foo@latest", Name: "foo"}},
		{"github.com/someone/hop-foo@v1.2.3", Source{Kind: "go", Value: "github.com/someone/hop-foo@v1.2.3", Name: "foo"}},
		{hopFoo, Source{Kind: "dir", Value: hopFoo, Name: "foo"}},
	}
	for _, tc := range tests {
		got, err := ResolveSource(tc.arg)
		if err != nil {
			t.Errorf("%s: %v", tc.arg, err)
			continue
		}
		if runtime.GOOS == "windows" && tc.want.Kind == "dir" {
			continue // the temp dir may be reported by its short name
		}
		if got != tc.want {
			t.Errorf("ResolveSource(%q) = %+v, want %+v", tc.arg, got, tc.want)
		}
	}
	if _, err := ResolveSource(""); err == nil {
		t.Error("empty source must fail")
	}
}

func TestScaffoldWritesFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := Scaffold(context.Background(), dir, "Bad Name", false); err == nil {
		t.Error("invalid names must be rejected")
	}
	target, err := Scaffold(context.Background(), dir, "hello", false)
	if err != nil {
		t.Fatalf("scaffold: %v", err)
	}
	for _, f := range []string{"main.go", "README.md"} {
		data, rerr := os.ReadFile(filepath.Join(target, f))
		if rerr != nil || strings.Contains(string(data), "__NAME__") {
			t.Errorf("%s: %v / placeholder left: %v", f, rerr, strings.Contains(string(data), "__NAME__"))
		}
	}
	if _, err := Scaffold(context.Background(), dir, "hello", false); err == nil {
		t.Error("scaffolding over an existing directory must fail")
	}
}
