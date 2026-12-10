package shell

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallIsIdempotentAndPreservesContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", ".bashrc")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("export A=1"), 0o600); err != nil {
		t.Fatal(err)
	}

	changed, err := Install(path, Block(Bash))
	if err != nil || !changed {
		t.Fatalf("first install: changed=%v err=%v", changed, err)
	}
	got, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(got), "export A=1\n\n"+markerStart) || !strings.Contains(string(got), `hop init bash`) {
		t.Fatalf("content:\n%s", got)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode changed to %v", fi.Mode().Perm())
	}

	if changed, err := Install(path, Block(Bash)); err != nil || changed {
		t.Fatalf("second install: changed=%v err=%v", changed, err)
	}

	// A different block replaces the old one instead of adding a second.
	if _, err := Install(path, Block(Zsh)); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if strings.Count(string(got), markerStart) != 1 || !strings.Contains(string(got), "hop init zsh") {
		t.Fatalf("content:\n%s", got)
	}
}

func TestInstallCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deep", "profile.ps1")
	if changed, err := Install(path, Block(Pwsh)); err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "hop init pwsh") {
		t.Errorf("content:\n%s", got)
	}
}

func TestUninstall(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".zshrc")
	if err := os.WriteFile(path, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(path, Block(Zsh)); err != nil {
		t.Fatal(err)
	}
	if err := appendFile(path, "after\n"); err != nil {
		t.Fatal(err)
	}
	if changed, err := Uninstall(path); err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "before\nafter\n" {
		t.Errorf("content: %q", got)
	}
	if changed, _ := Uninstall(path); changed {
		t.Error("second uninstall must be a no-op")
	}
	if changed, err := Uninstall(filepath.Join(t.TempDir(), "missing")); err != nil || changed {
		t.Errorf("missing file: changed=%v err=%v", changed, err)
	}
}

func appendFile(path, s string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = f.WriteString(s)
	return err
}

func TestRCFileAndDetect(t *testing.T) {
	if p, _ := RCFile(Zsh, "/h"); p != filepath.Join("/h", ".zshrc") {
		t.Errorf("zsh rc = %s", p)
	}
	if _, err := RCFile("fish", "/h"); err == nil {
		t.Error("fish must be rejected")
	}
}
