package cli

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

var builtPlugins string

var firstPartyUnderTest = []string{"kube", "ssh"}

func TestMain(m *testing.M) {
	flag.Parse()
	os.Exit(runWithPlugins(m))
}

func runWithPlugins(m *testing.M) int {
	if testing.Short() {
		return m.Run()
	}
	if _, err := exec.LookPath("go"); err != nil {
		return m.Run()
	}
	dir, err := os.MkdirTemp("", "hop-cli-plugins-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for _, name := range firstPartyUnderTest {
		out, err := exec.Command("go", "build", "-o", filepath.Join(dir, binaryName(name)),
			filepath.Join("..", "..", "plugins", "hop-"+name)).CombinedOutput()
		if err != nil {
			fmt.Fprintf(os.Stderr, "building plugin %s: %v\n%s", name, err, out)
			return 1
		}
	}
	builtPlugins = dir
	return m.Run()
}

func binaryName(plugin string) string {
	name := "hop-" + plugin
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func installBuiltPlugins(t *testing.T, dir string) {
	t.Helper()
	if builtPlugins == "" {
		t.Skip("first-party plugins are not built (-short, or Go is not installed)")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range firstPartyUnderTest {
		data, err := os.ReadFile(filepath.Join(builtPlugins, binaryName(name)))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, binaryName(name)), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}
