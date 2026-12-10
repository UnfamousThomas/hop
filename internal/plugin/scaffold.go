package plugin

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const scaffoldMain = `// Command hop-__NAME__ is a hop plugin.
//
// Install it with: hop plugin install .
package main

import (
	"context"
	"fmt"

	"github.com/UnfamousThomas/hop/hopplugin"
)

type plug struct{}

func (plug) Info() hopplugin.Info {
	return hopplugin.Info{
		Name:        "__NAME__",
		Version:     "0.1.0",
		Description: "Say something (a starting point for your own plugin).",
		// Fields are the keys of a target that belong to this plugin; every
		// other key (env, app, role, ...) on a target is a searchable tag.
		Fields: []hopplugin.Field{
			{Name: "message", Description: "what to say", Required: true},
		},
		NameField: "message",
		Detail:    "{message}",
		Actions: []hopplugin.ActionInfo{
			{Name: "say", Description: "print the message", Default: true},
		},
	}
}

func (plug) Validate(context.Context, hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	return hopplugin.ValidateResponse{}, nil
}

// Plan only describes what to do; hop runs it, confirms dangerous targets and
// records history.
func (plug) Plan(_ context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	msg := hopplugin.Fields(req.Target.Fields).String("message")
	return hopplugin.Plan{
		Kind:    hopplugin.KindExec,
		Argv:    []string{"echo", msg},
		Summary: fmt.Sprintf("say %q", msg),
	}, nil
}

func main() { hopplugin.Serve(plug{}) }
`

const scaffoldReadme = `# hop-__NAME__

A hop plugin. Install it from this directory with:

    hop plugin install .

then add a section to your hop config:

    __NAME__:
      targets:
        - message: hello
          env: dev

and run ` + "`hop hello`" + `.

Protocol and SDK: https://github.com/UnfamousThomas/hop/tree/main/hopplugin
`

// Scaffold creates a Go plugin skeleton in dir/hop-<name>. With initModule it
// also runs `go mod init/get/tidy` there.
func Scaffold(ctx context.Context, dir, name string, initModule bool) (string, error) {
	if !ValidName(name) {
		return "", fmt.Errorf("%q is not a valid plugin name (lower-case letters, digits, - and _)", name)
	}
	target := filepath.Join(dir, "hop-"+name)
	if _, err := os.Stat(target); err == nil {
		return "", fmt.Errorf("%s already exists", target)
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", err
	}
	files := map[string]string{"main.go": scaffoldMain, "README.md": scaffoldReadme}
	for f, content := range files {
		if err := os.WriteFile(filepath.Join(target, f), []byte(strings.ReplaceAll(content, "__NAME__", name)), 0o644); err != nil {
			return "", err
		}
	}
	if !initModule {
		return target, nil
	}
	for _, args := range [][]string{
		{"mod", "init", "example.com/hop-" + name},
		{"get", "github.com/UnfamousThomas/hop@latest"},
		{"mod", "tidy"},
	} {
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = target
		if out, err := cmd.CombinedOutput(); err != nil {
			return target, fmt.Errorf("created %s, but `go %s` failed: %w\n%s", target, strings.Join(args, " "), err, out)
		}
	}
	return target, nil
}
