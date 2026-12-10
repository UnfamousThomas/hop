package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/UnfamousThomas/hop/hopplugin"
)

type reg map[string]hopplugin.Info

func (r reg) Info(name string) (hopplugin.Info, error) {
	if info, ok := r[name]; ok {
		return info, nil
	}
	return hopplugin.Info{}, &unknownErr{name}
}

type unknownErr struct{ name string }

func (e *unknownErr) Error() string { return "no plugin named " + e.name }

var testReg = reg{
	"kube": {
		Name:         "kube",
		Fields:       []hopplugin.Field{{Name: "context", Required: true}, {Name: "namespace"}},
		NameField:    "context",
		Detail:       "{context}",
		SearchFields: []string{"context"},
	},
	"ssh": {
		Name: "ssh",
		Fields: []hopplugin.Field{
			{Name: "host", Required: true}, {Name: "user"}, {Name: "jump"}, {Name: "options"}, {Name: "forwards"}, {Name: "tunnel"},
		},
		NameField:    "host",
		Detail:       "{host}",
		SearchFields: []string{"host"},
	},
	"url": {Name: "url", Fields: []hopplugin.Field{{Name: "url", Required: true}}, Detail: "{url}"},
}

func build(t *testing.T, doc string) (*Config, error) {
	t.Helper()
	d, err := Parse([]byte(doc))
	if err != nil {
		return nil, err
	}
	return Build("", testReg, []string{"test.yaml"}, []Document{d})
}

func mustBuild(t *testing.T, doc string) *Config {
	t.Helper()
	c, err := build(t, doc)
	if err != nil {
		t.Fatalf("Build: %v", err)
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
	c := mustBuild(t, `
kube:
  targets:
    - name: "{site}-{app}-{env}"
      context: "{site}-{app}-{env}"
      matrix:
        site: [east, west]
        env: [dev, live]
      rows:
        - {app: billing}
        - {app: orders}
      exclude:
        - {site: west, env: dev}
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
	if tgt.Fields["context"] != "west-orders-live" || tgt.Type != "kube" {
		t.Errorf("target = %+v", tgt)
	}
	if got := c.Plugins; !slices.Equal(got, []string{"kube"}) {
		t.Errorf("plugins = %v", got)
	}
}

func TestItemsAreNumberedAndGrouped(t *testing.T) {
	c := mustBuild(t, `
ssh:
  targets:
    - host: "{item}"
      items:
        - a.example.com
        - b.example.com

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
`)
	want := []string{"a.example.com", "b.example.com", "db-dev-1", "db-live-1", "db-live-2"}
	if got := names(c); !slices.Equal(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	tgt, _ := c.Find("db-live-2")
	if tgt.Fields["host"] != "l2.example.com" || tgt.Tags["env"] != "live" || tgt.Tags["n"] != "2" || tgt.Tags["role"] != "db" {
		t.Errorf("target = %+v", tgt)
	}
	for _, k := range []string{"item", "group"} {
		if _, leaked := tgt.Tags[k]; leaked {
			t.Errorf("%s must not become a tag: %v", k, tgt.Tags)
		}
	}
}

func TestItemsCombineWithRowsAndErrors(t *testing.T) {
	c := mustBuild(t, `
ssh:
  targets:
    - name: "{site}-{n}"
      host: "{item}.{site}.example.com"
      rows:
        - {site: east}
        - {site: west, n: 9}
      items: [a]
`)
	if got := names(c); !slices.Equal(got, []string{"east-1", "west-9"}) {
		t.Errorf("names = %v (a row's own n wins)", got)
	}
	for name, doc := range map[string]string{
		"items not a list":  "ssh:\n  targets:\n    - {host: h, items: nope}",
		"group not a list":  "ssh:\n  targets:\n    - {host: h, items: {live: nope}}",
		"item not a scalar": "ssh:\n  targets:\n    - {host: h, items: [[a]]}",
	} {
		if _, err := build(t, doc); err == nil || !strings.Contains(err.Error(), "items") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestFreeKeysAreTagsAndFieldsStayFields(t *testing.T) {
	c := mustBuild(t, `
ssh:
  targets:
    - name: "redis-{n}"
      host: "{_host}"
      env: dev
      app: example-api
      words: [cache]
      rows:
        - {n: 1, _host: cabernet1.example.com}
`)
	tgt, ok := c.Find("redis-1")
	if !ok {
		t.Fatalf("targets: %v", names(c))
	}
	if tgt.Fields["host"] != "cabernet1.example.com" {
		t.Errorf("host field = %v", tgt.Fields["host"])
	}
	if tgt.Tags["env"] != "dev" || tgt.Tags["app"] != "example-api" || tgt.Tags["n"] != "1" {
		t.Errorf("tags = %v", tgt.Tags)
	}
	if _, leaked := tgt.Tags["_host"]; leaked {
		t.Errorf("_host must not become a tag: %v", tgt.Tags)
	}
	if _, leaked := tgt.Tags["host"]; leaked {
		t.Errorf("host is a field, not a tag: %v", tgt.Tags)
	}

	if !slices.Contains(tgt.Words, "cache") || !slices.Contains(tgt.Words, "cabernet1.example.com") {
		t.Errorf("words = %v", tgt.Words)
	}
	if tgt.Detail() != "cabernet1.example.com" {
		t.Errorf("detail = %q", tgt.Detail())
	}
}

func TestNameDefaultsToNameFieldAndDetailHidesDuplicates(t *testing.T) {
	c := mustBuild(t, `
kube:
  targets:
    - context: billing-live
`)
	tgt, ok := c.Find("billing-live")
	if !ok || tgt.Detail() != "" {
		t.Fatalf("target = %+v (ok=%v)", tgt, ok)
	}
}

func TestDefaultsMergeIncludingMaps(t *testing.T) {
	c := mustBuild(t, `
ssh:
  defaults:
    user: alice
    jump: jumphost.example.com
    env: dev
    options: {StrictHostKeyChecking: accept-new}
  targets:
    - host: a.example.com
    - host: b.example.com
      user: bob
      jump: none
      env: live
      options: {LogLevel: ERROR}
`)
	a, _ := c.Find("a.example.com")
	if a.Fields["user"] != "alice" || a.Fields["jump"] != "jumphost.example.com" || a.Tags["env"] != "dev" {
		t.Errorf("a = %+v", a)
	}
	b, _ := c.Find("b.example.com")
	if b.Fields["user"] != "bob" || b.Fields["jump"] != "none" || b.Tags["env"] != "live" {
		t.Errorf("b = %+v", b)
	}
	if opts, _ := b.Fields["options"].(map[string]any); len(opts) != 2 {
		t.Errorf("options not merged: %v", b.Fields["options"])
	}
}

func TestDefaultsAcrossDocuments(t *testing.T) {
	main, _ := Parse([]byte("ssh:\n  defaults: {user: alice}\n"))
	extra, _ := Parse([]byte("ssh:\n  targets:\n    - host: a.example.com\n"))
	c, err := Build("", testReg, []string{"config.yaml", "conf.d/x.yaml"}, []Document{main, extra})
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := c.Find("a.example.com"); a.Fields["user"] != "alice" {
		t.Errorf("defaults from the main config must apply to conf.d: %+v", a)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name, doc, want string
	}{
		{"unknown plugin", "docker:\n  targets: []", "no plugin named docker"},
		{"unknown key in section", "ssh:\n  target: []", `unknown key "target" in section "ssh"`},
		{"unknown variable", "ssh:\n  targets:\n    - host: \"{nope}\"", "unknown variable"},
		{"duplicate name", "url:\n  targets:\n    - {name: x, url: \"http://a\"}\n    - {name: x, url: \"http://b\"}", "duplicate target name"},
		{"missing required field", "ssh:\n  targets:\n    - {name: x, user: bob}", "needs `host`"},
		{"list as tag", "ssh:\n  targets:\n    - {host: h, hosts: [a, b]}", "not a field of the ssh plugin"},
		{"no name", "url:\n  targets:\n    - {url: \"http://a\"}", "needs a `name`"},
		{"section twice", "ssh:\n  targets: []\nssh:\n  targets: []", "appears twice"},
		{"top level list", "- a\n- b", "must be a mapping"},
		{"danger not bool", "url:\n  targets:\n    - {name: x, url: \"http://a\", danger: maybe}", "danger must be true or false"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := build(t, tc.doc)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestAliasClash(t *testing.T) {
	d, err := Parse([]byte("aliases:\n  live: [l]\n  local: [l]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build("", testReg, []string{"x"}, []Document{d}); err == nil || !strings.Contains(err.Error(), `alias "l"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestIsDanger(t *testing.T) {
	c := mustBuild(t, `
aliases:
  live: [prod]
safety:
  danger:
    - env: live
    - {app: payments, env: [dev]}
url:
  targets:
    - {name: a, url: "http://a", env: prod}
    - {name: b, url: "http://b", env: dev}
    - {name: c, url: "http://c", env: dev, app: payments}
    - {name: d, url: "http://d", env: prod, danger: false}
    - {name: e, url: "http://e", danger: true}
`)
	want := map[string]bool{"a": true, "b": false, "c": true, "d": false, "e": true}
	for name, danger := range want {
		tgt, _ := c.Find(name)
		if got := c.IsDanger(tgt); got != danger {
			t.Errorf("IsDanger(%s) = %v, want %v", name, got, danger)
		}
	}
	if de := c.DangerEnv(); !de["live"] || de["dev"] {
		t.Errorf("DangerEnv = %v", de)
	}
}

func TestDefaultDanger(t *testing.T) {
	c := mustBuild(t, "url:\n  targets:\n    - {name: a, url: \"http://a\", env: live}\n")
	tgt, _ := c.Find("a")
	if !c.IsDanger(tgt) {
		t.Error("env=live should be dangerous by default")
	}
}

func TestStarterConfigIsValid(t *testing.T) {
	reg := reg{
		"kube": testReg["kube"], "ssh": testReg["ssh"], "url": testReg["url"],
		"exec": {Name: "exec", Fields: []hopplugin.Field{{Name: "command"}, {Name: "shell"}}},
	}
	d, err := Parse([]byte(Starter([]string{"kube", "ssh", "exec", "url"})))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Build("", reg, []string{"starter"}, []Document{d})
	if err != nil {
		t.Fatalf("starter config does not load: %v", err)
	}
	if len(c.Targets) < 10 {
		t.Errorf("starter produced only %d targets", len(c.Targets))
	}
	for _, tgt := range c.Targets {
		for _, forbidden := range []string{"telia", "estpak"} {
			if strings.Contains(strings.ToLower(tgt.Name), forbidden) {
				t.Errorf("starter config must stay generic: %s", tgt.Name)
			}
		}
	}
}
