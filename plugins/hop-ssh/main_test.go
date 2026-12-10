package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/UnfamousThomas/hop/hopplugin"
)

func target(name string, fields map[string]any) hopplugin.Target {
	return hopplugin.Target{Name: name, Fields: fields}
}

func TestPlan(t *testing.T) {
	tests := []struct {
		name   string
		fields map[string]any
		action string
		args   []string
		want   []string
	}{
		{"minimal", map[string]any{"host": "h"}, "", nil, []string{"ssh", "h"}},
		{"full", map[string]any{
			"host": "h", "user": "u", "port": 2222, "jump": "jumphost", "identity_file": "/k",
			"options": map[string]any{"B": "2", "A": "1"},
		}, "", nil, []string{"ssh", "-J", "jumphost", "-i", "/k", "-p", "2222", "-o", "A=1", "-o", "B=2", "u@h"}},
		{"no jump", map[string]any{"host": "h", "jump": "none"}, "", nil, []string{"ssh", "-o", "ProxyJump=none", "h"}},
		{"tunnel", map[string]any{"host": "h", "tunnel": true, "forwards": []any{"1:a:2"}}, "",
			nil, []string{"ssh", "-L", "1:a:2", "-N", "-o", "ExitOnForwardFailure=yes", "h"}},
		{"remote command", map[string]any{"host": "h", "command": "sudo -i"}, "", nil, []string{"ssh", "h", "-t", "sudo -i"}},
		{"run action", map[string]any{"host": "h", "user": "u"}, "run", []string{"uptime", "-p"}, []string{"ssh", "u@h", "uptime", "-p"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := sshPlugin{}.Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", tc.fields), Action: tc.action, Args: tc.args})
			if err != nil {
				t.Fatal(err)
			}
			if p.Kind != hopplugin.KindExec || !slices.Equal(p.Argv, tc.want) {
				t.Errorf("argv = %q, want %q", p.Argv, tc.want)
			}
		})
	}
	if _, err := (sshPlugin{}).Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", map[string]any{"host": "h"}), Action: "run"}); err == nil {
		t.Error("run without a command must fail")
	}
}

func TestValidateAndImport(t *testing.T) {
	resp, _ := sshPlugin{}.Validate(context.Background(), hopplugin.ValidateRequest{Targets: []hopplugin.Target{
		target("ok", map[string]any{"host": "h", "port": 22}),
		target("bad", map[string]any{"host": "h", "port": "ssh"}),
	}})
	if len(resp.Errors) != 1 || resp.Errors[0].Target != "bad" {
		t.Errorf("errors = %+v", resp.Errors)
	}

	cfgFile := filepath.Join(t.TempDir(), "config")
	err := os.WriteFile(cfgFile, []byte(`
Host *
    User nobody

Host web1 web1.alias
    HostName web1.example.com
    User alice
    Port 2200
    ProxyJump jumphost

Host db1
    IdentityFile ~/.ssh/db

Host known
    HostName known.example.com
`), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	imp, err := sshPlugin{}.Import(context.Background(), hopplugin.ImportRequest{
		Args:     map[string]string{"file": cfgFile},
		Existing: []hopplugin.Target{target("known", map[string]any{"host": "known.example.com"})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Targets) != 2 {
		t.Fatalf("targets = %v", imp.Targets)
	}
	web := imp.Targets[0]
	if web["name"] != "web1" || web["host"] != "web1.example.com" || web["user"] != "alice" || web["port"] != "2200" || web["jump"] != "jumphost" {
		t.Errorf("web1 = %v", web)
	}
	if db := imp.Targets[1]; db["host"] != "db1" || db["identity_file"] != "~/.ssh/db" {
		t.Errorf("db1 = %v", db)
	}
}
