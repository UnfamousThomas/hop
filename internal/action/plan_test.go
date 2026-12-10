package action

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/UnfamousThomas/hop/internal/config"
	"github.com/UnfamousThomas/hop/internal/kubecfg"
)

func TestSSHArgs(t *testing.T) {
	tests := []struct {
		name string
		spec config.SSHSpec
		want []string
	}{
		{"minimal", config.SSHSpec{Host: "h"}, []string{"ssh", "h"}},
		{"full", config.SSHSpec{
			Host: "h", User: "u", Port: "2222", Jump: "bastion",
			IdentityFile: "/k", Options: config.Vars{"B": "2", "A": "1"},
		}, []string{"ssh", "-J", "bastion", "-i", "/k", "-p", "2222", "-o", "A=1", "-o", "B=2", "u@h"}},
		{"no jump", config.SSHSpec{Host: "h", Jump: "none"}, []string{"ssh", "-o", "ProxyJump=none", "h"}},
		{"tunnel", config.SSHSpec{Host: "h", Tunnel: true, Forwards: []string{"1:a:2"}},
			[]string{"ssh", "-L", "1:a:2", "-N", "-o", "ExitOnForwardFailure=yes", "h"}},
		{"remote command", config.SSHSpec{Host: "h", Command: "sudo -i"}, []string{"ssh", "h", "-t", "sudo -i"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Build(config.Target{Name: "x", Type: config.TypeSSH, SSH: &tc.spec}, false, Env{})
			if err != nil {
				t.Fatal(err)
			}
			if p.Kind != KindExec || !slices.Equal(p.Argv, tc.want) {
				t.Errorf("argv = %q, want %q", p.Argv, tc.want)
			}
		})
	}
}

func TestExecPlan(t *testing.T) {
	p, err := Build(config.Target{Name: "x", Type: config.TypeExec, Exec: &config.ExecSpec{
		Command: []string{"psql", "-h", "my host"}, Env: config.Vars{"PGUSER": "u"},
	}}, false, Env{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Env, []string{"PGUSER=u"}) {
		t.Errorf("env = %v", p.Env)
	}
	if got := Display(p.Argv); got != "psql -h 'my host'" {
		t.Errorf("Display = %q", got)
	}
}

func kubeFixture(t *testing.T) *kubecfg.Config {
	t.Helper()
	kc, err := kubecfg.Parse([]byte(`
clusters:
- name: c-live
  cluster: {server: "https://c-livemaster.example.com"}
contexts:
- name: billing-live
  context: {cluster: c-live, user: me, namespace: billing}
`))
	if err != nil {
		t.Fatal(err)
	}
	return kc
}

func TestKubePlan(t *testing.T) {
	state := t.TempDir()
	sep := string(os.PathListSeparator)
	orig := "/a" + sep + "/b"
	env := Env{
		Shell:    "bash",
		StateDir: state,
		Getenv:   func(k string) string { return map[string]string{"KUBECONFIG": orig}[k] },
		LoadKube: func(paths ...string) (*kubecfg.Config, error) {
			if !slices.Equal(paths, []string{"/a", "/b"}) {
				t.Errorf("paths = %v", paths)
			}
			return kubeFixture(t), nil
		},
	}
	tgt := config.Target{Name: "billing-live", Type: config.TypeKube, Kube: &config.KubeSpec{Context: "billing-live"}}

	p, err := Build(tgt, true, env)
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(state, "kube", "billing-live.yaml")
	for _, want := range []string{
		"export HOP_DANGER='1'",
		"export HOP_ORIG_KUBECONFIG='" + orig + "'",
		"export HOP_TARGET='billing-live'",
		"export KUBECONFIG='" + overlay + sep + orig + "'",
	} {
		if !strings.Contains(p.Eval, want) {
			t.Errorf("eval missing %q:\n%s", want, p.Eval)
		}
	}
	if got := p.Files[overlay]; !strings.Contains(got, "current-context: billing-live") || strings.Contains(got, "contexts:") {
		t.Errorf("overlay:\n%s", got)
	}

	// Switching to a safe target clears the danger marker; a namespace override
	// is written as a context that shadows the original.
	tgt.Kube.Namespace = "other"
	p, err = Build(tgt, false, env)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Eval, "unset HOP_DANGER") {
		t.Errorf("eval should unset HOP_DANGER:\n%s", p.Eval)
	}
	if got := p.Files[overlay]; !strings.Contains(got, "namespace: other") || !strings.Contains(got, "cluster: c-live") {
		t.Errorf("overlay:\n%s", got)
	}
}

func TestKubePlanMissingContext(t *testing.T) {
	env := Env{StateDir: t.TempDir(), Getenv: func(string) string { return "" },
		LoadKube: func(...string) (*kubecfg.Config, error) { return kubeFixture(t), nil }}
	_, err := Build(config.Target{Name: "x", Type: config.TypeKube, Kube: &config.KubeSpec{Context: "nope"}}, false, env)
	if err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("err = %v", err)
	}
}
