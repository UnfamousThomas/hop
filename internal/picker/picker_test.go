package picker

import (
	"io"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/UnfamousThomas/hop/internal/config"
)

func testModel() model {
	all := []config.Target{
		{Name: "alpha-live", Type: config.TypeKube, Tags: map[string]string{"env": "live"}},
		{Name: "alpha-dev", Type: config.TypeKube, Tags: map[string]string{"env": "dev"}},
		{Name: "beta-dev", Type: config.TypeSSH},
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
