package builtin

import (
	"context"
	"slices"
	"testing"

	"github.com/UnfamousThomas/hop/hopplugin"
)

func target(name string, fields map[string]any) hopplugin.Target {
	return hopplugin.Target{Name: name, Fields: fields}
}

func TestExecPlan(t *testing.T) {
	p, err := Exec{}.Plan(context.Background(), hopplugin.PlanRequest{
		Target: target("x", map[string]any{"command": []any{"psql", "-h"}, "env": map[string]any{"PGUSER": "u"}, "dir": "/tmp"}),
		Args:   []string{"my host"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Argv, []string{"psql", "-h", "my host"}) || p.Env["PGUSER"] != "u" || p.Dir != "/tmp" {
		t.Errorf("plan = %+v", p)
	}
	resp, _ := Exec{}.Validate(context.Background(), hopplugin.ValidateRequest{Targets: []hopplugin.Target{target("empty", nil)}})
	if len(resp.Errors) != 1 {
		t.Errorf("a target without command or shell must be invalid: %+v", resp)
	}
}

func TestURL(t *testing.T) {
	p, err := URL{}.Plan(context.Background(), hopplugin.PlanRequest{Target: target("x", map[string]any{"url": "https://example.com"})})
	if err != nil || p.Kind != hopplugin.KindOpen || p.URL != "https://example.com" {
		t.Fatalf("plan = %+v, err %v", p, err)
	}
	resp, _ := URL{}.Validate(context.Background(), hopplugin.ValidateRequest{Targets: []hopplugin.Target{
		target("file", map[string]any{"url": "file:///etc/passwd"}),
		target("ok", map[string]any{"url": "http://example.com"}),
	}})
	if len(resp.Errors) != 1 || resp.Errors[0].Target != "file" {
		t.Errorf("errors = %+v", resp.Errors)
	}
}
