package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(testConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOP_CONFIG_DIR", dir)
	t.Setenv("HOP_STATE_DIR", t.TempDir())
	plugins := t.TempDir()
	installBuiltPlugins(t, plugins)
	t.Setenv("HOP_PLUGIN_DIR", plugins)
	t.Setenv("HOP_EVAL_FILE", "")
	return dir
}

func hop(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = Execute(context.Background(), "test", args, Streams{In: strings.NewReader(""), Out: &out, Err: &errb})
	return code, out.String(), errb.String()
}

const testConfig = `
aliases:
  live: [l]
ssh:
  defaults:
    user: me
  targets:
    - name: "redis-{env}-{n}"
      host: "{_h}"
      rows:
        - {env: dev, n: 1, _h: a.example.com}
        - {env: dev, n: 2, _h: b.example.com}
        - {env: live, n: 1, _h: c.example.com}
url:
  targets:
    - name: docs
      url: https://docs.example.com
`

func TestDryRunResolvesUniqueMatch(t *testing.T) {
	setup(t)
	code, out, errs := hop(t, "redis", "l", "-n")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errs)
	}
	if !strings.Contains(out, "run:     ssh me@c.example.com") {
		t.Errorf("out = %q", out)
	}
}

func TestActionAndArgsAfterDashes(t *testing.T) {
	setup(t)
	code, out, errs := hop(t, "redis", "l", "-n", "-a", "run", "--", "uptime", "-p")
	if code != 0 || !strings.Contains(out, "run:     ssh me@c.example.com uptime -p") {
		t.Errorf("code %d, out %q, err %q", code, out, errs)
	}
	code, _, errs = hop(t, "redis", "l", "-n", "-a", "dance")
	if code != 1 || !strings.Contains(errs, `has no action "dance"`) || !strings.Contains(errs, "connect, run") {
		t.Errorf("unknown action: code %d, %q", code, errs)
	}
}

func TestAmbiguousWithoutTerminalExitsTwo(t *testing.T) {
	setup(t)
	code, _, errs := hop(t, "redis", "dev", "-n")
	if code != 2 || !strings.Contains(errs, "redis-dev-1") || !strings.Contains(errs, "a.example.com") || !strings.Contains(errs, "redis-dev-2") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
	if code, _, _ := hop(t, "redis", "dev", "-n", "--first"); code != 0 {
		t.Errorf("--first should pick the best match, code %d", code)
	}
}

func TestNoMatch(t *testing.T) {
	setup(t)
	if code, _, errs := hop(t, "nothing", "here"); code != 1 || !strings.Contains(errs, "no target matches") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}

func TestListJSONAndType(t *testing.T) {
	setup(t)
	code, out, _ := hop(t, "list", "--json", "--type", "ssh", "live")
	if code != 0 || !strings.Contains(out, `"redis-live-1"`) || !strings.Contains(out, `"detail": "c.example.com"`) || strings.Contains(out, "docs") {
		t.Errorf("code %d, out %s", code, out)
	}
	if code, _, errs := hop(t, "list", "--type", "nope"); code != 1 || !strings.Contains(errs, `no plugin named "nope"`) {
		t.Errorf("unknown type: code %d, %q", code, errs)
	}
}

func TestDangerousNeedsConfirmation(t *testing.T) {
	setup(t)

	code, _, errs := hop(t, "redis", "live")
	if code != 1 || !strings.Contains(errs, "dangerous") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}

func TestInitScripts(t *testing.T) {
	setup(t)
	for _, sh := range []string{"bash", "zsh", "pwsh"} {
		code, out, errs := hop(t, "init", sh)
		if code != 0 || !strings.Contains(out, "HOP_EVAL_FILE") {
			t.Errorf("init %s: code %d, %s", sh, code, errs)
		}
	}
	if code, _, _ := hop(t, "init", "fish"); code == 0 {
		t.Error("fish is not supported")
	}
}

func TestConfigInitAndCheck(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOP_CONFIG_DIR", dir)
	t.Setenv("HOP_STATE_DIR", t.TempDir())
	t.Setenv("HOP_PLUGIN_DIR", t.TempDir())
	if code, _, errs := hop(t, "config", "check"); code == 0 || !strings.Contains(errs, "hop config init") {
		t.Errorf("check without config: code %d, %s", code, errs)
	}
	if code, _, errs := hop(t, "config", "init"); code != 0 || !strings.Contains(errs, "hop plugin install kube ssh") {
		t.Fatalf("init without plugins should say how to get them: code %d, %s", code, errs)
	}
	if code, out, errs := hop(t, "config", "check"); code != 0 || strings.Contains(out, "kube") {
		t.Fatalf("init without plugins must only write built-in sections: code %d, %s %s", code, out, errs)
	}

	plugins := t.TempDir()
	installBuiltPlugins(t, plugins)
	t.Setenv("HOP_PLUGIN_DIR", plugins)
	if code, _, errs := hop(t, "config", "init", "--force"); code != 0 {
		t.Fatalf("init: %s", errs)
	}

	code, out, errs := hop(t, "config", "check")
	if code != 0 || !strings.HasPrefix(out, "ok:") || !strings.Contains(out, "kube 10") || !strings.Contains(out, "ssh 7") {
		t.Errorf("check: code %d, %s %s", code, out, errs)
	}
	if code, _, _ := hop(t, "config", "init"); code == 0 {
		t.Error("init must not overwrite without --force")
	}
}

func TestUnknownPluginSectionIsExplained(t *testing.T) {
	dir := setup(t)
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("docker:\n  targets:\n    - container: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errs := hop(t, "list")
	if code != 1 || !strings.Contains(errs, `section "docker"`) || !strings.Contains(errs, "hop plugin install") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}

func TestPluginListAndInfo(t *testing.T) {
	setup(t)
	code, out, _ := hop(t, "plugin", "list")
	for _, want := range []string{"kube", "ssh", "exec", "url", "built-in"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("list missing %q (code %d):\n%s", want, code, out)
		}
	}
	code, out, _ = hop(t, "plugin", "info", "ssh")
	for _, want := range []string{"host:", "(required)", "Actions", "connect", "run", "hop import ssh"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("info missing %q (code %d):\n%s", want, code, out)
		}
	}
	if code, _, errs := hop(t, "plugin", "info", "nope"); code != 1 || !strings.Contains(errs, `no plugin named "nope"`) {
		t.Errorf("info nope: code %d, %q", code, errs)
	}
	if code, _, errs := hop(t, "plugin", "remove", "exec"); code != 1 || !strings.Contains(errs, "built-in") {
		t.Errorf("remove built-in: code %d, %q", code, errs)
	}
}

func TestPluginAvailableListsFirstPartyPlugins(t *testing.T) {
	setup(t)
	code, out, _ := hop(t, "plugin", "available")
	if code != 0 {
		t.Fatalf("code %d", code)
	}
	for _, want := range []string{"kube       installed", "ssh        installed", "docker     available"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if _, list, errs := hop(t, "plugin", "list"); strings.Contains(list+errs, "not installed") {
		t.Errorf("plugin list must not advertise plugins:\n%s%s", list, errs)
	}
}

func TestPluginInstallNeedsConfirmation(t *testing.T) {
	setup(t)
	code, _, errs := hop(t, "plugin", "install", "docker")
	if code != 130 || !strings.Contains(errs, "run with your privileges") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}

func TestImportSSHWritesConfigThatLoads(t *testing.T) {
	dir := setup(t)
	sshConfig := filepath.Join(t.TempDir(), "ssh_config")
	if err := os.WriteFile(sshConfig, []byte("Host web1\n    HostName web1.example.com\n    User alice\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := hop(t, "import", "ssh", "--arg", "file="+sshConfig, "--dry-run")
	if code != 0 || !strings.Contains(out, "ssh:") || !strings.Contains(out, "host: web1.example.com") {
		t.Fatalf("dry run: code %d, out %q, err %q", code, out, errs)
	}
	if code, _, errs := hop(t, "import", "ssh", "--arg", "file="+sshConfig); code != 1 || !strings.Contains(errs, "--yes") {
		t.Errorf("without a terminal and --yes: code %d, %q", code, errs)
	}
	if code, _, errs := hop(t, "import", "ssh", "--arg", "file="+sshConfig, "--yes"); code != 0 {
		t.Fatalf("import: %s", errs)
	}
	if _, err := os.Stat(filepath.Join(dir, "conf.d", "ssh-import.yaml")); err != nil {
		t.Fatal(err)
	}
	code, out, errs = hop(t, "web1", "-n")
	if code != 0 || !strings.Contains(out, "ssh alice@web1.example.com") {
		t.Errorf("imported target does not work: code %d, %q %q", code, out, errs)
	}

	if _, _, errs := hop(t, "import", "ssh", "--arg", "file="+sshConfig, "--yes"); !strings.Contains(errs, "nothing new") {
		t.Errorf("second import: %q", errs)
	}
}

func TestDoctorRunsPluginChecks(t *testing.T) {
	dir := setup(t)
	cfg := "kube:\n  targets:\n    - context: ghost\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	kubeconfig := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(kubeconfig, []byte("contexts:\n- {name: real, context: {cluster: c}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", kubeconfig)
	code, out, _ := hop(t, "doctor")
	if code != 1 || !strings.Contains(out, `kube context "ghost" does not exist`) {
		t.Errorf("code %d, out %q", code, out)
	}
}
