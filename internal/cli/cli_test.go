package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T, cfg string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOP_CONFIG_DIR", dir)
	t.Setenv("HOP_STATE_DIR", t.TempDir())
	t.Setenv("HOP_EVAL_FILE", "")
}

func hop(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = Execute(context.Background(), "test", args, Streams{In: strings.NewReader(""), Out: &out, Err: &errb})
	return code, out.String(), errb.String()
}

const cfg = `
aliases:
  live: [l]
targets:
  - type: ssh
    name: "redis-{env}-{n}"
    rows:
      - {env: dev, n: 1, _h: a.example.com}
      - {env: dev, n: 2, _h: b.example.com}
      - {env: live, n: 1, _h: c.example.com}
    ssh: {host: "{_h}", user: me}
  - {name: docs, url: "https://docs.example.com"}
`

func TestDryRunResolvesUniqueMatch(t *testing.T) {
	setup(t, cfg)
	code, out, errs := hop(t, "redis", "l", "-n")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errs)
	}
	if !strings.Contains(out, "run:     ssh me@c.example.com") {
		t.Errorf("out = %q", out)
	}
}

func TestAmbiguousWithoutTerminalExitsTwo(t *testing.T) {
	setup(t, cfg)
	code, _, errs := hop(t, "redis", "dev", "-n")
	if code != 2 || !strings.Contains(errs, "redis-dev-1") || !strings.Contains(errs, "redis-dev-2") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
	if code, _, _ := hop(t, "redis", "dev", "-n", "--first"); code != 0 {
		t.Errorf("--first should pick the best match, code %d", code)
	}
}

func TestNoMatch(t *testing.T) {
	setup(t, cfg)
	if code, _, errs := hop(t, "nothing", "here"); code != 1 || !strings.Contains(errs, "no target matches") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}

func TestListJSONAndType(t *testing.T) {
	setup(t, cfg)
	code, out, _ := hop(t, "list", "--json", "--type", "ssh", "live")
	if code != 0 || !strings.Contains(out, `"redis-live-1"`) || strings.Contains(out, "docs") {
		t.Errorf("code %d, out %s", code, out)
	}
}

func TestDangerousNeedsConfirmation(t *testing.T) {
	setup(t, cfg)
	// Without a terminal, a dangerous target is refused unless --yes is given.
	code, _, errs := hop(t, "redis", "live")
	if code != 1 || !strings.Contains(errs, "dangerous") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}

func TestInitScripts(t *testing.T) {
	setup(t, cfg)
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
	if code, _, errs := hop(t, "config", "check"); code == 0 || !strings.Contains(errs, "hop config init") {
		t.Errorf("check without config: code %d, %s", code, errs)
	}
	if code, _, errs := hop(t, "config", "init"); code != 0 {
		t.Fatalf("init: %s", errs)
	}
	if code, out, errs := hop(t, "config", "check"); code != 0 || !strings.HasPrefix(out, "ok:") {
		t.Errorf("check: code %d, %s %s", code, out, errs)
	}
	if code, _, _ := hop(t, "config", "init"); code == 0 {
		t.Error("init must not overwrite without --force")
	}
}
