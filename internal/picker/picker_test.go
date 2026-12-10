package picker

import (
	"io"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/UnfamousThomas/hop/internal/config"
)

func testModel() model {
	all := []config.Target{
		{Name: "alpha-live", Type: "kube", Tags: map[string]string{"env": "live"}},
		{Name: "alpha-dev", Type: "kube", Tags: map[string]string{"env": "dev"}},
		{Name: "beta-dev", Type: "ssh"},
	}
	return newModel(Options{
		Out: io.Discard,
		Search: func(q string) []config.Target {
			var out []config.Target
			for _, t := range all {
				if strings.Contains(t.Name, strings.TrimSpace(q)) {
					out = append(out, t)
				}
			}
			return out
		},
		Danger: func(t config.Target) bool { return t.Tags["env"] == "live" },
	})
}

func press(m model, msgs ...tea.KeyMsg) model {
	for _, k := range msgs {
		next, _ := m.Update(k)
		m = next.(model)
	}
	return m
}

func runes(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func TestTypingFiltersAndEnterChooses(t *testing.T) {
	m := press(testModel(), runes("dev"), tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEnter})
	if m.chosen == nil || m.chosen.Name != "beta-dev" {
		t.Fatalf("chosen = %+v", m.chosen)
	}
}

func TestBackspaceAndCancel(t *testing.T) {
	m := press(testModel(), runes("zzz"))
	if len(m.results) != 0 {
		t.Fatalf("results = %v", m.results)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlU}, tea.KeyMsg{Type: tea.KeyEsc})
	if m.chosen != nil || !m.done {
		t.Fatalf("esc must cancel: %+v", m)
	}
}

func TestViewMarksDanger(t *testing.T) {
	v := testModel().View()
	if !strings.Contains(v, "alpha-live") || !strings.Contains(v, "⚠") {
		t.Errorf("view:\n%s", v)
	}
}

func TestKindColor(t *testing.T) {
	declared := map[string]string{"docker": "#00aaff", "bad": "red", "kube": "13"}
	tests := []struct{ plugin, want string }{
		{"docker", "#00aaff"},
		{"kube", "13"},
		{"ssh", "2"},
		{"bad", KindColor("bad", nil)},
		{"newplugin", KindColor("newplugin", nil)},
	}
	for _, tc := range tests {
		if got := KindColor(tc.plugin, declared); got != tc.want {
			t.Errorf("KindColor(%q) = %q, want %q", tc.plugin, got, tc.want)
		}
	}
	if got := KindColor("newplugin", nil); !slices.Contains([]string{"1", "2", "3", "4", "5", "6"}, got) {
		t.Errorf("the fallback colour must be one of the six basic ANSI colours, got %q", got)
	}
}
