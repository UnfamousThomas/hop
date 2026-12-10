package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/UnfamousThomas/hop/internal/action"
	"github.com/UnfamousThomas/hop/internal/builtin"
	"github.com/UnfamousThomas/hop/internal/config"
	"github.com/UnfamousThomas/hop/internal/history"
	"github.com/UnfamousThomas/hop/internal/picker"
	"github.com/UnfamousThomas/hop/internal/plugin"
)

type Streams struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

type styles struct {
	ok, warn, danger, dim, bold lipgloss.Style
}

func newStyles(w io.Writer) styles {
	r := lipgloss.NewRenderer(w)
	return styles{
		ok:     r.NewStyle().Foreground(lipgloss.Color("2")),
		warn:   r.NewStyle().Foreground(lipgloss.Color("3")),
		danger: r.NewStyle().Foreground(lipgloss.Color("1")).Bold(true),
		dim:    r.NewStyle().Foreground(lipgloss.Color("8")),
		bold:   r.NewStyle().Bold(true),
	}
}

type app struct {
	streams Streams
	getenv  func(string) string
	errSt   styles
	outSt   styles

	reg *plugin.Registry

	stdin *bufio.Reader
}

func isTTY(v any) bool {
	f, ok := v.(interface{ Fd() uintptr })
	return ok && term.IsTerminal(int(f.Fd()))
}

func (a *app) interactive() bool { return isTTY(a.streams.In) && isTTY(a.streams.Err) }

func (a *app) plugins() (*plugin.Registry, error) {
	if a.reg != nil {
		return a.reg, nil
	}
	dir, err := config.PluginDir()
	if err != nil {
		return nil, err
	}
	a.reg = plugin.NewRegistry(dir, builtin.All()...)
	return a.reg, nil
}

func (a *app) pluginColors() map[string]string {
	reg, err := a.plugins()
	if err != nil {
		return nil
	}
	colors := map[string]string{}
	for _, info := range reg.All() {
		if info.Color != "" {
			colors[info.Name] = info.Color
		}
	}
	return colors
}

func (a *app) load() (*config.Config, *history.Store, error) {
	dir, err := config.Dir()
	if err != nil {
		return nil, nil, err
	}
	reg, err := a.plugins()
	if err != nil {
		return nil, nil, err
	}
	cfg, err := config.Load(dir, reg)
	if err != nil {
		return nil, nil, err
	}
	hist, err := a.openHistory()
	if err != nil {
		return nil, nil, err
	}
	return cfg, hist, nil
}

func (a *app) openHistory() (*history.Store, error) {
	dir, err := config.StateDir()
	if err != nil {
		return nil, err
	}
	return history.Open(dir)
}

func Execute(ctx context.Context, version string, args []string, streams Streams) int {
	a := &app{
		streams: streams,
		getenv:  os.Getenv,
		errSt:   newStyles(streams.Err),
		outSt:   newStyles(streams.Out),
	}
	root := a.rootCommand(version)
	root.SetArgs(args)
	root.SetIn(streams.In)
	root.SetOut(streams.Out)
	root.SetErr(streams.Err)

	err := root.ExecuteContext(ctx)
	var exitErr *action.ExitError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, picker.ErrCancelled):
		return 130
	case errors.As(err, &exitErr):
		return exitErr.Code
	case errors.Is(err, errAmbiguous):
		fmt.Fprintln(streams.Err, a.errSt.danger.Render("error:"), err)
		return 2
	default:
		fmt.Fprintln(streams.Err, a.errSt.danger.Render("error:"), err)
		return 1
	}
}
