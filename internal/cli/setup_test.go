package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupTellsThisShellToReloadWhenAlreadyInstalled(t *testing.T) {
	setup(t)
	rc := filepath.Join(t.TempDir(), ".bashrc")
	if code, _, errs := hop(t, "setup", "--shell", "bash", "--file", rc); code != 0 || !strings.Contains(errs, "added the hop integration") {
		t.Fatalf("first setup: code %d, %q", code, errs)
	}
	// Run without the wrapper function (HOP_EVAL_FILE is empty): the shell predates the setup.
	code, _, errs := hop(t, "setup", "--shell", "bash", "--file", rc)
	if code != 0 || !strings.Contains(errs, "already set up") || !strings.Contains(errs, "source "+rc) {
		t.Errorf("second setup: code %d, %q", code, errs)
	}
	// Through the wrapper (HOP_EVAL_FILE set) there is nothing to reload.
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
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("# >>> hop shell integration >>>\nx\n# <<< hop shell integration <<<\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := a.integrationHint(); !strings.Contains(got, "source ") || !strings.Contains(got, "new terminal") {
		t.Errorf("installed: %q", got)
	}
}
