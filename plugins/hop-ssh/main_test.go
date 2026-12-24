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
			nil, []string{"ssh", "-L", "1:a:2", "-N", "-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=30", "h"}},
		{"tunnel with every kind of forward", map[string]any{
			"host": "h", "tunnel": true, "forwards": []any{"127.0.0.1:15350 db.example.com:1535"},
			"remote_forwards": []any{"9000:localhost:9000"}, "dynamic_forwards": []any{"1080"},
		}, "", nil, []string{
			"ssh", "-L", "127.0.0.1:15350:db.example.com:1535", "-R", "9000:localhost:9000", "-D", "1080",
			"-N", "-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=30", "h",
		}},
		{"tunnel options win over defaults", map[string]any{
			"host": "h", "tunnel": true, "forwards": []any{"1:a:2"},
			"options": map[string]any{"serveraliveinterval": "5", "ExitOnForwardFailure": "no"},
		}, "", nil, []string{"ssh", "-o", "ExitOnForwardFailure=no", "-o", "serveraliveinterval=5", "-L", "1:a:2", "-N", "h"}},
		{"forward with a shell fails loudly but stays interactive", map[string]any{"host": "h", "forwards": []any{"1:a:2"}}, "",
			nil, []string{"ssh", "-L", "1:a:2", "-o", "ExitOnForwardFailure=yes", "h"}},
		{"remote command", map[string]any{"host": "h", "command": "sudo -i"}, "", nil, []string{"ssh", "h", "-t", "sudo -i"}},
		{"run action", map[string]any{"host": "h", "user": "u"}, "run", []string{"uptime", "-p"}, []string{"ssh", "u@h", "uptime", "-p"}},
		{"copy action", map[string]any{"host": "h", "user": "u"}, "copy", []string{"mc", ":/usr/local/bin/mc"}, []string{"scp", "mc", "u@h:/usr/local/bin/mc"}},
		{"copy action both directions", map[string]any{"host": "h"}, "copy", []string{":/etc/hosts", "."}, []string{"scp", "h:/etc/hosts", "."}},
		{"copy action with jump, identity and port", map[string]any{
			"host": "h", "port": 2222, "jump": "jumphost", "identity_file": "/k",
		}, "copy", []string{":/a", "/b"}, []string{"scp", "-J", "jumphost", "-i", "/k", "-P", "2222", "h:/a", "/b"}},
		{"tunnel action, bare port", map[string]any{"host": "h"}, "tunnel", []string{"5432"},
			[]string{"ssh", "-L", "5432:localhost:5432", "-N", "-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=30", "h"}},
		{"tunnel action, full forward and a config one", map[string]any{"host": "h", "forwards": []any{"1:a:2"}}, "tunnel", []string{"127.0.0.1:15350:db:1535"},
			[]string{"ssh", "-L", "1:a:2", "-L", "127.0.0.1:15350:db:1535", "-N", "-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=30", "h"}},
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
	if _, err := (sshPlugin{}).Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", map[string]any{"host": "h"}), Action: "copy"}); err == nil {
		t.Error("copy without paths must fail")
	}
	if _, err := (sshPlugin{}).Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", map[string]any{"host": "h"}), Action: "tunnel"}); err == nil {
		t.Error("tunnel without a port or forward must fail")
	}
	if _, err := (sshPlugin{}).Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", map[string]any{"host": "h"}), Action: "tunnel", Args: []string{"not-a-port"}}); err == nil {
		t.Error("tunnel with a bad forward must fail")
	}
}

func TestValidateForwards(t *testing.T) {
	resp, _ := sshPlugin{}.Validate(context.Background(), hopplugin.ValidateRequest{Targets: []hopplugin.Target{
		target("ok", map[string]any{"host": "h", "tunnel": true, "forwards": []any{"127.0.0.1:15350:db:1535", "15351 db:1535"}, "dynamic_forwards": []any{"1080"}}),
		target("short", map[string]any{"host": "h", "forwards": []any{"db:1535"}}),
		target("noport", map[string]any{"host": "h", "forwards": []any{"1:db:x"}}),
		target("socks", map[string]any{"host": "h", "dynamic_forwards": []any{"a:b:1"}}),
		target("empty tunnel", map[string]any{"host": "h", "tunnel": true}),
	}})
	var bad []string
	for _, e := range resp.Errors {
		bad = append(bad, e.Target)
	}
	if want := []string{"short", "noport", "socks", "empty tunnel"}; !slices.Equal(bad, want) {
		t.Errorf("invalid targets = %v, want %v (%+v)", bad, want, resp.Errors)
	}
}

func TestImportTunnelHosts(t *testing.T) {
	cfgFile := filepath.Join(t.TempDir(), "config")
	err := os.WriteFile(cfgFile, []byte(`
Host ybershell ybershell.example.com
    HostName ybershell.example.com
    ProxyJump none

Host db-tunnel
    HostName ybershell.example.com
    ProxyJump none
    User alice
    LocalForward 127.0.0.1:15350 db.example.com:1535
    LocalForward 127.0.0.1:15351 db2.example.com:1535
    ExitOnForwardFailure yes
    ServerAliveInterval 30

Host socks
    HostName ybershell.example.com
    DynamicForward 1080
    SessionType none
    ServerAliveInterval 10

Host shell-with-forward
    HostName h.example.com
    RemoteForward 9000 localhost:9000
`), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	imp, err := sshPlugin{}.Import(context.Background(), hopplugin.ImportRequest{
		Args:     map[string]string{"file": cfgFile},
		Existing: []hopplugin.Target{target("ybershell", map[string]any{"host": "ybershell.example.com"})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Targets) != 3 {
		t.Fatalf("targets = %v (the jump host exists, tunnels to the same host do not collide)", imp.Targets)
	}
	tun := imp.Targets[0]
	if tun["name"] != "db-tunnel" || tun["host"] != "ybershell.example.com" || tun["jump"] != "none" || tun["tunnel"] != true ||
		!slices.Equal(tun["forwards"].([]string), []string{"127.0.0.1:15350:db.example.com:1535", "127.0.0.1:15351:db2.example.com:1535"}) {
		t.Errorf("db-tunnel = %v", tun)
	}
	if _, has := tun["options"]; has {
		t.Errorf("options equal to the plugin defaults are not written: %v", tun["options"])
	}
	socks := imp.Targets[1]
	if socks["tunnel"] != true || !slices.Equal(socks["dynamic_forwards"].([]string), []string{"1080"}) ||
		socks["options"].(map[string]string)["ServerAliveInterval"] != "10" {
		t.Errorf("socks = %v", socks)
	}
	if shell := imp.Targets[2]; shell["tunnel"] != nil || !slices.Equal(shell["remote_forwards"].([]string), []string{"9000:localhost:9000"}) {
		t.Errorf("shell-with-forward keeps its shell: %v", shell)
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
