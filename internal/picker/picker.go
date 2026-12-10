// Package picker is the interactive fuzzy target chooser.
package picker

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/UnfamousThomas/hop/internal/config"
)

// ErrCancelled is returned when the user leaves the picker without choosing.
var ErrCancelled = errors.New("cancelled")

// Options configure Pick.
type Options struct {
	// Query is the initial filter text.
	Query string
	// Search returns the targets for a query, best first.
	Search func(query string) []config.Target
	// Danger reports whether a target should be highlighted as dangerous.
	Danger func(config.Target) bool
	// In and Out are the terminal streams (Out should be stderr).
	In  io.Reader
	Out io.Writer
}

// Pick shows the picker and returns the chosen target.
func Pick(opts Options) (config.Target, error) {
	m := newModel(opts)
	final, err := tea.NewProgram(m, tea.WithInput(opts.In), tea.WithOutput(opts.Out)).Run()
	if err != nil {
		return config.Target{}, err
	}
	fm, ok := final.(model)
	if !ok || fm.chosen == nil {
		return config.Target{}, ErrCancelled
	}
	return *fm.chosen, nil
}

const maxRows = 12

type styles struct {
	prompt, query, cursor, name, detail, dim, danger, help lipgloss.Style
	kind                                                   func(plugin string) lipgloss.Style
}

// kindColors gives each plugin a stable color; the built-in ones get fixed ones.
var kindColors = map[string]string{"kube": "4", "ssh": "2", "exec": "3", "url": "5"}

func newStyles(out io.Writer) styles {
	r := lipgloss.NewRenderer(out)
	return styles{
		prompt: r.NewStyle().Foreground(lipgloss.Color("6")).Bold(true),
		query:  r.NewStyle().Bold(true),
		cursor: r.NewStyle().Foreground(lipgloss.Color("6")).Bold(true),
		name:   r.NewStyle(),
		detail: r.NewStyle().Foreground(lipgloss.Color("6")),
		dim:    r.NewStyle().Foreground(lipgloss.Color("8")),
		danger: r.NewStyle().Foreground(lipgloss.Color("1")).Bold(true),
		help:   r.NewStyle().Foreground(lipgloss.Color("8")).Italic(true),
		kind: func(plugin string) lipgloss.Style {
			color, ok := kindColors[plugin]
			if !ok {
				sum := 0
				for _, c := range plugin {
					sum += int(c)
				}
				color = []string{"1", "2", "3", "4", "5", "6"}[sum%6]
			}
			return r.NewStyle().Foreground(lipgloss.Color(color))
		},
	}
}

type model struct {
	opts    Options
	st      styles
	query   string
	results []config.Target
	cursor  int
	chosen  *config.Target
	done    bool
}

func newModel(opts Options) model {
	m := model{opts: opts, st: newStyles(opts.Out), query: opts.Query}
	m.refilter()
	return m
}

func (m *model) refilter() {
	m.results = m.opts.Search(m.query)
	m.cursor = min(m.cursor, max(len(m.results)-1, 0))
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch key.Type {
	case tea.KeyCtrlC, tea.KeyEsc:
		m.done = true
		return m, tea.Quit
	case tea.KeyEnter:
		if len(m.results) > 0 {
			t := m.results[m.cursor]
			m.chosen = &t
		}
		m.done = true
		return m, tea.Quit
	case tea.KeyUp, tea.KeyCtrlP:
		m.cursor = max(m.cursor-1, 0)
	case tea.KeyDown, tea.KeyCtrlN, tea.KeyTab:
		m.cursor = min(m.cursor+1, max(len(m.results)-1, 0))
	case tea.KeyBackspace:
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
			m.refilter()
		}
	case tea.KeyCtrlU:
		m.query = ""
		m.refilter()
	case tea.KeySpace:
		m.query += " "
		m.refilter()
	case tea.KeyRunes:
		m.query += string(key.Runes)
		m.refilter()
	}
	return m, nil
}

func (m model) View() string {
	if m.done {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s%s\n", m.st.prompt.Render("hop>"), m.st.query.Render(m.query), m.st.cursor.Render("▏"))

	start := 0
	if m.cursor >= maxRows {
		start = m.cursor - maxRows + 1
	}
	end := min(start+maxRows, len(m.results))
	nameW, detailW, kindW := 0, 0, 0
	for _, t := range m.results[start:end] {
		nameW = max(nameW, lipgloss.Width(t.Name)+3) // room for the danger mark
		detailW = max(detailW, lipgloss.Width(t.Detail()))
		kindW = max(kindW, lipgloss.Width(t.Type))
	}
	for i := start; i < end; i++ {
		t := m.results[i]
		marker := "  "
		if i == m.cursor {
			marker = m.st.cursor.Render("▸ ")
		}
		label := t.Name
		style := m.st.name
		if m.opts.Danger != nil && m.opts.Danger(t) {
			label += " ⚠"
			style = m.st.danger
		}
		name := style.Render(label + strings.Repeat(" ", nameW-lipgloss.Width(label)))
		detail := m.st.detail.Render(t.Detail() + strings.Repeat(" ", detailW-lipgloss.Width(t.Detail())))
		kind := m.st.kind(t.Type).Render(t.Type + strings.Repeat(" ", kindW-lipgloss.Width(t.Type)))
		fmt.Fprintf(&b, "%s%s %s %s  %s\n", marker, kind, name, detail, m.st.dim.Render(tagSummary(t)))
	}
	switch {
	case len(m.results) == 0:
		b.WriteString(m.st.dim.Render("  no match") + "\n")
	case len(m.results) > end:
		b.WriteString(m.st.dim.Render(fmt.Sprintf("  … %d more", len(m.results)-end)) + "\n")
	}
	b.WriteString(m.st.help.Render("enter select · esc cancel · ↑↓ move"))
	return b.String()
}

func tagSummary(t config.Target) string {
	parts := make([]string, 0, len(t.Tags))
	for _, k := range slices.Sorted(maps.Keys(t.Tags)) {
		parts = append(parts, k+"="+t.Tags[k])
	}
	return strings.Join(parts, " ")
}
