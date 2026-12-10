package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/UnfamousThomas/hop/internal/shell"
)

func TestSetupTellsThisShellToReloadWhenAlreadyInstalled(t *testing.T) {
	setup(t)
	rc := filepath.Join(t.TempDir(), ".bashrc")
	if code, _, errs := hop(t, "setup", "--shell", "bash", "--file", rc); code != 0 || !strings.Contains(errs, "added the hop integration") {
		t.Fatalf("first setup: code %d, %q", code, errs)
	}

	code, _, errs := hop(t, "setup", "--shell", "bash", "--file", rc)
	if code != 0 || !strings.Contains(errs, "already set up") || !strings.Contains(errs, "source "+rc) {
		t.Errorf("second setup: code %d, %q", code, errs)
	}

	t.Setenv("HOP_EVAL_FILE", filepath.Join(t.TempDir(), "eval"))
	if _, _, errs := hop(t, "setup", "--shell", "bash", "--file", rc); strings.Contains(errs, "has not loaded") {
		t.Errorf("wrapper active, but told to reload: %q", errs)
	}
}

func TestIntegrationHintDependsOnTheStartupFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SHELL", "/bin/bash")
	a := &app{getenv: os.Getenv}

	if got := a.integrationHint(); !strings.Contains(got, "hop setup") {
		t.Errorf("not installed: %q", got)
	}
	rc, err := shell.RCFile(shell.DetectLogin(os.Getenv), home)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(rc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rc, []byte("# >>> hop shell integration >>>\nx\n# <<< hop shell integration <<<\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := a.integrationHint(); !strings.Contains(got, reloadHint(shell.DetectLogin(os.Getenv), rc)) || !strings.Contains(got, "new terminal") {
		t.Errorf("installed: %q", got)
	}
}

func TestSetupOffersPluginsAndInstallsTheOnesYouName(t *testing.T) {
	setup(t)
	t.Setenv("HOP_PLUGIN_DIR", t.TempDir())
	rc := filepath.Join(t.TempDir(), ".bashrc")

	code, _, errs := hop(t, "setup", "--shell", "bash", "--file", rc)
	if code != 0 || !strings.Contains(errs, "hop plugin install kube ssh") {
		t.Fatalf("without a terminal setup only says how to get plugins: code %d, %q", code, errs)
	}
	if code, _, errs := hop(t, "setup", "--shell", "bash", "--file", rc, "--no-plugins"); code != 0 || strings.Contains(errs, "hop plugin install") {
		t.Errorf("--no-plugins: code %d, %q", code, errs)
	}

	kube := filepath.Join("..", "..", "plugins", "hop-kube")
	code, _, errs = hop(t, "setup", "--shell", "bash", "--file", rc, "--plugins", kube)
	if code != 0 || !strings.Contains(errs, "installed kube") {
		t.Fatalf("--plugins: code %d, %q", code, errs)
	}
	if code, out, _ := hop(t, "plugin", "list"); code != 0 || !strings.Contains(out, "kube") || !strings.Contains(out, "external") {
		t.Errorf("plugin list after setup: %q", out)
	}
}
