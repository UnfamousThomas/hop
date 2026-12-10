package doctor

import (
	"errors"
	"strings"
	"testing"

	"github.com/UnfamousThomas/hop/internal/config"
	"github.com/UnfamousThomas/hop/internal/kubecfg"
)

const kubeDoc = `
clusters:
- {name: east-dev, cluster: {server: "https://east-devmaster.example.com"}}
- {name: east-live, cluster: {server: "https://east-livemaster.example.com"}}
contexts:
- {name: billing-dev, context: {cluster: east-dev, namespace: billing-dev}}
- {name: billing-test, context: {cluster: east-dev, namespace: billing-test}}
- {name: billing-live, context: {cluster: east-live, namespace: billing-live}}
- {name: orders-dev, context: {cluster: east-live, namespace: orders-dev}}
`

func checker(t *testing.T, cfgDoc string) Checker {
	t.Helper()
	f, err := config.Parse([]byte(cfgDoc))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.FromFiles(f)
	if err != nil {
		t.Fatal(err)
	}
	kc, err := kubecfg.Parse([]byte(kubeDoc))
	if err != nil {
		t.Fatal(err)
	}
	return Checker{Cfg: cfg, Kube: kc, LookPath: func(string) (string, error) { return "", nil }}
}

func TestEnvMismatch(t *testing.T) {
	var warned []string
	for _, f := range checker(t, "targets: []").Run() {
		if f.Level == Warn {
			warned = append(warned, f.Subject)
		}
	}
	// A test namespace on a dev cluster is fine; a dev name on a live cluster is not.
	if len(warned) != 1 || warned[0] != "orders-dev" {
		t.Fatalf("warned = %v", warned)
	}
}

func TestMissingContextAndBinary(t *testing.T) {
	c := checker(t, `
targets:
  - {name: ghost, kube: {context: nope}}
  - {name: box, ssh: {host: h}}
`)
	c.LookPath = func(bin string) (string, error) {
		if bin == "ssh" {
			return "", errors.New("missing")
		}
		return "/usr/bin/" + bin, nil
	}
	var msgs []string
	for _, f := range c.Run() {
		msgs = append(msgs, f.String())
	}
	all := strings.Join(msgs, "\n")
	for _, want := range []string{`context "nope" does not exist`, "ssh: not found in PATH", "contexts have no target"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
}

func TestProposeKube(t *testing.T) {
	c := checker(t, `
targets:
  - {name: mine, kube: {context: billing-dev}}
`)
	specs := c.ProposeKube()
	if len(specs) != 3 {
		t.Fatalf("got %d specs, want 3 (billing-dev is covered)", len(specs))
	}
	first := specs[0]
	if first.Name != "billing-live" || first.Tags["env"] != "live" || first.Tags["cluster"] != "east-live" {
		t.Errorf("first = %+v", first)
	}
	body, err := MarshalSpecs(specs)
	if err != nil {
		t.Fatal(err)
	}
	// The output must load back as valid config.
	f, err := config.Parse(body)
	if err != nil {
		t.Fatalf("round trip: %v\n%s", err, body)
	}
	if _, err := config.FromFiles(f); err != nil {
		t.Fatalf("round trip: %v\n%s", err, body)
	}
}
