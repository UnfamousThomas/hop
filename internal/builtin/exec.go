package builtin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"runtime"
	"slices"

	"github.com/UnfamousThomas/hop/hopplugin"
)

// Exec runs a local command.
type Exec struct{}

// Info implements hopplugin.Plugin.
func (Exec) Info() hopplugin.Info {
	return hopplugin.Info{
		Name:        "exec",
		Description: "Run any local command.",
		Fields: []hopplugin.Field{
			{Name: "command", Description: "program and arguments as a list"},
			{Name: "shell", Description: "alternative: a shell command line"},
			{Name: "env", Description: "extra environment variables as a mapping"},
			{Name: "dir", Description: "working directory"},
		},
		Detail:  "{command}{shell}",
		Actions: []hopplugin.ActionInfo{{Name: "run", Description: "run the command (extra args after -- are appended)", Default: true}},
	}
}

// Validate implements hopplugin.Plugin.
func (Exec) Validate(_ context.Context, req hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	var resp hopplugin.ValidateResponse
	for _, t := range req.Targets {
		f := hopplugin.Fields(t.Fields)
		if len(f.Strings("command")) == 0 && f.String("shell") == "" {
			resp.Errors = append(resp.Errors, hopplugin.TargetError{Target: t.Name, Message: "needs `command` or `shell`"})
		}
	}
	return resp, nil
}

// Plan implements hopplugin.Plugin.
func (Exec) Plan(_ context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	f := hopplugin.Fields(req.Target.Fields)
	argv := slices.Clone(f.Strings("command"))
	if len(argv) == 0 {
		shell := f.String("shell")
		if shell == "" {
			return hopplugin.Plan{}, errors.New("needs `command` or `shell`")
		}
		if runtime.GOOS == "windows" {
			argv = []string{"cmd", "/C", shell}
		} else {
			argv = []string{"sh", "-c", shell}
		}
	}
	argv = append(argv, req.Args...)
	env := f.Map("env")
	return hopplugin.Plan{
		Kind:    hopplugin.KindExec,
		Argv:    argv,
		Env:     maps.Clone(env),
		Dir:     f.String("dir"),
		Summary: "run " + argv[0],
	}, nil
}

// URL opens a web page.
type URL struct{}

// Info implements hopplugin.Plugin.
func (URL) Info() hopplugin.Info {
	return hopplugin.Info{
		Name:        "url",
		Description: "Open a web page in the browser.",
		Fields:      []hopplugin.Field{{Name: "url", Description: "http(s) address", Required: true}},
		Detail:      "{url}",
		Actions:     []hopplugin.ActionInfo{{Name: "open", Description: "open in the browser", Default: true}},
	}
}

// Validate implements hopplugin.Plugin.
func (URL) Validate(_ context.Context, req hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	var resp hopplugin.ValidateResponse
	for _, t := range req.Targets {
		raw := hopplugin.Fields(t.Fields).String("url")
		if u, err := url.Parse(raw); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			resp.Errors = append(resp.Errors, hopplugin.TargetError{Target: t.Name, Message: fmt.Sprintf("%q is not an http(s) URL", raw)})
		}
	}
	return resp, nil
}

// Plan implements hopplugin.Plugin.
func (URL) Plan(_ context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	raw := hopplugin.Fields(req.Target.Fields).String("url")
	return hopplugin.Plan{Kind: hopplugin.KindOpen, URL: raw, Summary: "open " + raw}, nil
}
