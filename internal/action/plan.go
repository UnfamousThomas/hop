// Package action turns a plugin's Plan into something hop can do: it checks the
// plan, renders shell changes, writes files, and runs commands.
package action

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/UnfamousThomas/hop/hopplugin"
	"github.com/UnfamousThomas/hop/internal/config"
	"github.com/UnfamousThomas/hop/internal/shell"
)

// Kind says how a Plan is carried out.
type Kind int

const (
	// KindExec runs Argv, replacing the hop process where the OS allows it.
	KindExec Kind = iota
	// KindEval hands Eval to the calling shell wrapper.
	KindEval
	// KindOpen opens URL in the browser.
	KindOpen
)

// Plan is a checked plan ready to run. Preparing one has no side effects.
type Plan struct {
	Kind    Kind
	Argv    []string
	Env     []string // extra KEY=VALUE entries for KindExec
	Dir     string
	Eval    string // shell script for KindEval
	URL     string
	Files   map[string]string // files to write before acting (absolute path -> content)
	Summary string            // one line for the user
	Plugin  string
}

// Request describes what to do with a target.
type Request struct {
	Target config.Target
	Action string
	Args   []string
	Danger bool
	// Shell is the calling shell (bash, zsh or pwsh).
	Shell string
	// StateDir is hop's state directory; each plugin gets a subdirectory.
	StateDir string
	Getenv   func(string) string
}

var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// coreEnv are variables only hop itself may set in the calling shell.
var coreEnv = map[string]bool{
	"HOP_TARGET": true, "HOP_DANGER": true, "HOP_SHELL": true, "HOP_EVAL_FILE": true,
	"HOP_CONFIG_DIR": true, "HOP_STATE_DIR": true, "HOP_PLUGIN_DIR": true,
	"PATH": true, "LD_PRELOAD": true, "LD_LIBRARY_PATH": true, "DYLD_INSERT_LIBRARIES": true,
	"HOME": true, "SHELL": true, "IFS": true, "PROMPT_COMMAND": true, "BASH_ENV": true, "ENV": true,
}

// PluginStateDir is the directory a plugin may write files in.
func PluginStateDir(stateDir, plugin string) string {
	return filepath.Join(stateDir, plugin)
}

// DefaultAction returns the action used when none is requested.
func DefaultAction(info hopplugin.Info) string {
	for _, a := range info.Actions {
		if a.Default {
			return a.Name
		}
	}
	if len(info.Actions) > 0 {
		return info.Actions[0].Name
	}
	return ""
}

// Prepare asks the plugin what to do for req and checks the answer. A plugin
// can only describe an action: it cannot change the environment of the shell
// beyond plain variables, write outside its state directory, or hide what it runs.
func Prepare(ctx context.Context, p hopplugin.Plugin, req Request) (Plan, error) {
	info := p.Info()
	action := req.Action
	if action == "" {
		action = DefaultAction(info)
	} else if len(info.Actions) > 0 && !slices.ContainsFunc(info.Actions, func(a hopplugin.ActionInfo) bool { return a.Name == action }) {
		names := make([]string, 0, len(info.Actions))
		for _, a := range info.Actions {
			names = append(names, a.Name)
		}
		return Plan{}, fmt.Errorf("the %s plugin has no action %q (actions: %s)", info.Name, action, strings.Join(names, ", "))
	}

	state := PluginStateDir(req.StateDir, info.Name)
	env := map[string]string{}
	if req.Getenv != nil {
		for _, k := range info.Env {
			if v := req.Getenv(k); v != "" {
				env[k] = v
			}
		}
	}
	raw, err := p.Plan(ctx, hopplugin.PlanRequest{
		Target: req.Target.ToPlugin(), Action: action, Args: req.Args,
		Danger: req.Danger, Shell: req.Shell, StateDir: state, Env: env,
	})
	if err != nil {
		return Plan{}, err
	}
	return check(raw, info.Name, state, req)
}

func check(raw hopplugin.Plan, plugin, state string, req Request) (Plan, error) {
	out := Plan{Summary: raw.Summary, Plugin: plugin, Dir: raw.Dir}
	if out.Summary == "" {
		out.Summary = plugin + " " + req.Target.Name
	}
	for path, content := range raw.Files {
		clean := filepath.Clean(path)
		rel, err := filepath.Rel(state, clean)
		if !filepath.IsAbs(clean) || err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return Plan{}, fmt.Errorf("plugin %s wants to write %q, outside its state directory %s", plugin, path, state)
		}
		if out.Files == nil {
			out.Files = map[string]string{}
		}
		out.Files[clean] = content
	}

	switch raw.Kind {
	case hopplugin.KindExec:
		if len(raw.Argv) == 0 || raw.Argv[0] == "" {
			return Plan{}, fmt.Errorf("plugin %s returned an exec plan without a command", plugin)
		}
		out.Kind, out.Argv = KindExec, slices.Clone(raw.Argv)
		for _, k := range slices.Sorted(maps.Keys(raw.Env)) {
			if !envNameRe.MatchString(k) {
				return Plan{}, fmt.Errorf("plugin %s returned an invalid environment variable name %q", plugin, k)
			}
			out.Env = append(out.Env, k+"="+raw.Env[k])
		}
	case hopplugin.KindOpen:
		u, err := url.Parse(raw.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return Plan{}, fmt.Errorf("plugin %s asked to open %q; only http(s) URLs are allowed", plugin, raw.URL)
		}
		out.Kind, out.URL = KindOpen, raw.URL
	case hopplugin.KindEnv:
		set := map[string]string{}
		for k, v := range raw.SetEnv {
			if err := checkEnvName(plugin, k); err != nil {
				return Plan{}, err
			}
			set[k] = v
		}
		unset := slices.Clone(raw.UnsetEnv)
		for _, k := range unset {
			if err := checkEnvName(plugin, k); err != nil {
				return Plan{}, err
			}
		}
		// hop itself marks the active target, for prompts and `hop -`.
		set["HOP_TARGET"] = req.Target.Name
		if req.Danger {
			set["HOP_DANGER"] = "1"
		} else {
			unset = append(unset, "HOP_DANGER")
		}
		out.Kind, out.Eval = KindEval, shell.Exports(req.Shell, set, unset)
	default:
		return Plan{}, fmt.Errorf("plugin %s returned an unknown plan kind %q", plugin, raw.Kind)
	}
	return out, nil
}

func checkEnvName(plugin, name string) error {
	if !envNameRe.MatchString(name) {
		return fmt.Errorf("plugin %s returned an invalid environment variable name %q", plugin, name)
	}
	if coreEnv[name] {
		return fmt.Errorf("plugin %s may not set %s in your shell", plugin, name)
	}
	return nil
}

// Display renders argv as a copy-pasteable command line.
func Display(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		if a == "" || strings.ContainsAny(a, " \t\"'$&|;<>(){}*?[]#~\\") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		parts[i] = a
	}
	return strings.Join(parts, " ")
}
