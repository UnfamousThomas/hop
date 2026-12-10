package config

import (
	"slices"
	"strings"
	"testing"
)

func mustConfig(t *testing.T, doc string) *Config {
	t.Helper()
	f, err := Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	c, err := FromFiles(f)
	if err != nil {
		t.Fatalf("FromFiles: %v", err)
	}
	return c
}

func names(c *Config) []string {
	var out []string
	for _, t := range c.Targets {
		out = append(out, t.Name)
	}
	slices.Sort(out)
	return out
}

func TestMatrixRowsAndExclude(t *testing.T) {
	c := mustConfig(t, `
targets:
  - type: kube
    name: "{site}-{app}-{env}"
    matrix:
      site: [east, west]
      env: [dev, live]
    rows:
      - {app: billing}
      - {app: orders}
    exclude:
      - {site: west, env: dev}
    kube:
      context: "{site}-{app}-{env}"
`)
	want := []string{
		"east-billing-dev", "east-billing-live", "east-orders-dev", "east-orders-live",
		"west-billing-live", "west-orders-live",
	}
	if got := names(c); !slices.Equal(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	tgt, _ := c.Find("west-orders-live")
	if tgt.Tags["site"] != "west" || tgt.Tags["env"] != "live" || tgt.Tags["app"] != "orders" {
		t.Errorf("tags = %v", tgt.Tags)
	}
	if tgt.Kube.Context != "west-orders-live" {
		t.Errorf("context = %q", tgt.Kube.Context)
	}
}

func TestRowsAcceptNumbersAndHideUnderscoreVars(t *testing.T) {
	c := mustConfig(t, `
targets:
  - name: "redis-{n}"
    rows:
      - {n: 1, _host: cabernet1.example.com}
    ssh:
      host: "${_host}"
`)
	tgt, ok := c.Find("redis-1")
	if !ok {
		t.Fatalf("targets: %v", names(c))
	}
	if tgt.SSH.Host != "cabernet1.example.com" {
		t.Errorf("host = %q", tgt.SSH.Host)
	}
	if _, leaked := tgt.Tags["_host"]; leaked {
		t.Errorf("_host must not become a tag: %v", tgt.Tags)
	}
	if tgt.Tags["n"] != "1" {
		t.Errorf("n tag = %q", tgt.Tags["n"])
	}
}

func TestSSHDefaultsMerge(t *testing.T) {
	c := mustConfig(t, `
defaults:
  ssh: {user: alice, jump: bastion, options: {StrictHostKeyChecking: accept-new}}
targets:
  - name: a
    ssh: {host: a.example.com}
  - name: b
    ssh: {host: b.example.com, user: bob, jump: none, options: {LogLevel: ERROR}}
`)
	a, _ := c.Find("a")
	if a.SSH.User != "alice" || a.SSH.Jump != "bastion" {
		t.Errorf("a = %+v", a.SSH)
	}
	b, _ := c.Find("b")
	if b.SSH.User != "bob" || b.SSH.Jump != "none" {
		t.Errorf("b = %+v", b.SSH)
	}
	if len(b.SSH.Options) != 2 {
		t.Errorf("options not merged: %v", b.SSH.Options)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name, doc, want string
	}{
		{"unknown key", "targtes: []", "field targtes not found"},
		{"unknown variable", "targets:\n  - name: x\n    ssh: {host: \"{nope}\"}", "unknown variable"},
		{"duplicate name", "targets:\n  - {name: x, url: \"http://a\"}\n  - {name: x, url: \"http://b\"}", "duplicate target name"},
		{"type without block", "targets:\n  - {name: x, type: ssh}", "needs a `ssh:` block"},
		{"alias clash", "aliases:\n  live: [l]\n  local: [l]", "alias \"l\""},
		{"no host", "targets:\n  - {name: x, ssh: {user: bob}}", "ssh.host is required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, err := Parse([]byte(tc.doc))
			if err == nil {
				_, err = FromFiles(f)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestIsDanger(t *testing.T) {
	c := mustConfig(t, `
aliases:
  live: [prod]
safety:
  danger:
    - env: live
    - {app: payments, env: [dev]}
targets:
  - {name: a, tags: {env: prod}, url: "http://a"}
  - {name: b, tags: {env: dev}, url: "http://b"}
  - {name: c, tags: {env: dev, app: payments}, url: "http://c"}
  - {name: d, tags: {env: prod}, danger: false, url: "http://d"}
`)
	want := map[string]bool{"a": true, "b": false, "c": true, "d": false}
	for name, danger := range want {
		tgt, _ := c.Find(name)
		if got := c.IsDanger(tgt); got != danger {
			t.Errorf("IsDanger(%s) = %v, want %v", name, got, danger)
		}
	}
}

func TestDefaultDanger(t *testing.T) {
	c := mustConfig(t, "targets:\n  - {name: a, tags: {env: live}, url: \"http://a\"}")
	tgt, _ := c.Find("a")
	if !c.IsDanger(tgt) {
		t.Error("env=live should be dangerous by default")
	}
}
