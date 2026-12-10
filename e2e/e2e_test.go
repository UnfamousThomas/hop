package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const config = `
ssh:
  defaults:
    user: me
  targets:
    - name: "db-{group}-{n}"
      host: "{item}"
      env: "{group}"
      role: db
      items:
        live:
          - l1.example.com
          - l2.example.com
        dev:
          - d1.example.com
kube:
  targets:
    - context: billing-dev
      env: dev
`

const kubeconfig = `
apiVersion: v1
kind: Config
clusters:
- name: east-dev
  cluster: {server: "https://east-dev.example.com"}
contexts:
- name: billing-dev
  context: {cluster: east-dev, namespace: billing}
current-context: billing-dev
`

type env struct {
	t    *testing.T
	bin  string
	vars []string
}

func (e *env) run(args ...string) (string, string, error) {
	e.t.Helper()
	cmd := exec.Command(e.bin, args...)
	cmd.Env = e.vars
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

func (e *env) mustRun(args ...string) string {
	e.t.Helper()
	out, errs, err := e.run(args...)
	if err != nil {
		e.t.Fatalf("hop %s: %v\nstdout: %s\nstderr: %s", strings.Join(args, " "), err, out, errs)
	}
	return out + errs
}

func build(t *testing.T, root, pkg, out string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = root
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s: %v\n%s", pkg, err, b)
	}
}

func setup(t *testing.T) *env {
	t.Helper()
	if testing.Short() {
		t.Skip("builds hop and its plugins")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "hop"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(binDir, name)
	build(t, root, "./cmd/hop", bin)

	cfgDir := filepath.Join(tmp, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	kc := filepath.Join(tmp, "kubeconfig")
	for path, content := range map[string]string{filepath.Join(cfgDir, "config.yaml"): config, kc: kubeconfig} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	vars := []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + tmp, "USERPROFILE=" + tmp,
		"HOP_CONFIG_DIR=" + cfgDir,
		"HOP_STATE_DIR=" + filepath.Join(tmp, "state"),
		"HOP_PLUGIN_DIR=" + filepath.Join(tmp, "plugins"),
		"KUBECONFIG=" + kc,
	}
	for _, k := range []string{"SYSTEMROOT", "TMPDIR", "TEMP", "TMP", "GOFLAGS", "LOCALAPPDATA", "APPDATA"} {
		if v, ok := os.LookupEnv(k); ok {
			vars = append(vars, k+"="+v)
		}
	}
	for _, k := range []string{"GOPATH", "GOMODCACHE", "GOCACHE"} {
		out, err := exec.Command("go", "env", k).Output()
		if err != nil {
			t.Fatal(err)
		}
		vars = append(vars, k+"="+strings.TrimSpace(string(out)))
	}
	e := &env{t: t, bin: bin, vars: vars}
	e.mustRun("plugin", "install", "--yes",
		filepath.Join(root, "plugins", "hop-kube"), filepath.Join(root, "plugins", "hop-ssh"))
	return e
}

func TestInstalledPluginsServeTheConfig(t *testing.T) {
	e := setup(t)

	list := e.mustRun("list", "--json", "--type", "ssh")
	for _, want := range []string{`"db-live-1"`, `"db-live-2"`, `"db-dev-1"`, `"env": "live"`} {
		if !strings.Contains(list, want) {
			t.Errorf("list is missing %s:\n%s", want, list)
		}
	}

	if out := e.mustRun("db", "live", "2", "-n"); !strings.Contains(out, "ssh me@l2.example.com") {
		t.Errorf("dry run of an ssh target:\n%s", out)
	}
	if out := e.mustRun("billing-dev", "-n"); !strings.Contains(out, "KUBECONFIG") || !strings.Contains(out, "HOP_TARGET") {
		t.Errorf("dry run of a kube target:\n%s", out)
	}
	if out := e.mustRun("plugin", "list"); !strings.Contains(out, "kube") || !strings.Contains(out, "ssh") {
		t.Errorf("plugin list:\n%s", out)
	}
	e.mustRun("doctor")
}

func TestDangerousTargetNeedsConfirmation(t *testing.T) {
	e := setup(t)
	if out, errs, err := e.run("db", "live", "1"); err == nil {
		t.Errorf("a live target must not run unconfirmed without a terminal:\n%s%s", out, errs)
	} else if !strings.Contains(errs, "dangerous") {
		t.Errorf("stderr should explain why: %s", errs)
	}
}

func TestShellFunctionSwitchesKubeContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash wrapper")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	e := setup(t)
	cmd := exec.Command("bash", "-c", `eval "$(hop init bash)"; hop billing-dev >/dev/null 2>&1; echo "target=$HOP_TARGET"; echo "kubeconfig=$KUBECONFIG"`)
	cmd.Env = e.vars
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "target=billing-dev") || !strings.Contains(string(out), "billing-dev.yaml") {
		t.Errorf("the shell function did not apply the plan:\n%s", out)
	}
}
