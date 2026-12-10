package kubecfg

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadMergesFirstFileWins(t *testing.T) {
	first := write(t, "a", "current-context: x\ncontexts:\n- {name: x, context: {cluster: c1, namespace: one}}\n")
	second := write(t, "b", `
current-context: y
clusters:
- {name: c1, cluster: {server: "https://c1"}}
contexts:
- {name: x, context: {cluster: c2, namespace: two}}
- {name: y, context: {cluster: c1}}
`)
	c, err := Load(first, filepath.Join(t.TempDir(), "missing"), second)
	if err != nil {
		t.Fatal(err)
	}
	if c.CurrentContext != "x" {
		t.Errorf("current = %q", c.CurrentContext)
	}
	x, _ := c.Context("x")
	if x.Namespace != "one" {
		t.Errorf("x = %+v (first file must win)", x)
	}
	if got := len(c.Contexts); got != 2 {
		t.Errorf("contexts = %d", got)
	}
	if c.Clusters["c1"].Server != "https://c1" {
		t.Errorf("clusters = %v", c.Clusters)
	}
}

func TestLoadNoFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected error")
	}
}

func TestPaths(t *testing.T) {
	sep := string(os.PathListSeparator)
	if got := Paths("/a" + sep + sep + "/b"); !slices.Equal(got, []string{"/a", "/b"}) {
		t.Errorf("Paths = %v", got)
	}
	if got := Paths(""); len(got) != 1 || !strings.HasSuffix(got[0], filepath.Join(".kube", "config")) {
		t.Errorf("default Paths = %v", got)
	}
}

func TestOverlayQuotesAwkwardNames(t *testing.T) {
	out := Overlay("a: b", &Context{Cluster: "c", User: "u"}, "ns")
	if !strings.Contains(out, `current-context: 'a: b'`) && !strings.Contains(out, `current-context: "a: b"`) {
		t.Errorf("overlay:\n%s", out)
	}
}
