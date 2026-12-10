package main

import (
	"context"
	"slices"
	"testing"

	"github.com/UnfamousThomas/hop/hopplugin"
)

func TestPlan(t *testing.T) {
	target := hopplugin.Target{Name: "api", Fields: map[string]any{"container": "example-api", "context": "remote", "shell": "bash"}}
	tests := []struct {
		action string
		want   []string
	}{
		{"", []string{"docker", "--context", "remote", "exec", "-it", "example-api", "bash"}},
		{"logs", []string{"docker", "--context", "remote", "logs", "-f", "--tail", "100", "example-api"}},
	}
	for _, tc := range tests {
		p, err := dockerPlugin{}.Plan(context.Background(), hopplugin.PlanRequest{Target: target, Action: tc.action})
		if err != nil {
			t.Fatalf("%q: %v", tc.action, err)
		}
		if p.Kind != hopplugin.KindExec || !slices.Equal(p.Argv, tc.want) {
			t.Errorf("%q: argv = %q, want %q", tc.action, p.Argv, tc.want)
		}
	}
	if _, err := (dockerPlugin{}).Plan(context.Background(), hopplugin.PlanRequest{Target: target, Action: "nonsense"}); err == nil {
		t.Error("an unknown action must fail")
	}
}
