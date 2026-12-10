package config

import "testing"

func TestDetail(t *testing.T) {
	tests := []struct {
		name string
		t    Target
		want string
	}{
		{"ssh shows the host", Target{Type: TypeSSH, SSH: &SSHSpec{Host: "shiraz1.example.com"}}, "shiraz1.example.com"},
		{"kube hides a context equal to the name", Target{Name: "a", Type: TypeKube, Kube: &KubeSpec{Context: "a"}}, ""},
		{"kube shows a different context", Target{Name: "a", Type: TypeKube, Kube: &KubeSpec{Context: "b"}}, "b"},
		{"exec shows the command", Target{Type: TypeExec, Exec: &ExecSpec{Command: []string{"psql", "app"}}}, "psql app"},
		{"url", Target{Type: TypeURL, URL: "https://x"}, "https://x"},
	}
	for _, tc := range tests {
		if got := tc.t.Detail(); got != tc.want {
			t.Errorf("%s: Detail() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
