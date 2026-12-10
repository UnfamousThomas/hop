// Package hopplugin is the SDK and wire protocol for hop plugins.
//
// A plugin teaches hop one kind of target (ssh hosts, kubectl contexts, docker
// containers, ...). Plugins are programs named hop-<name> in hop's plugins
// directory. hop starts them once per request, writes a JSON request to stdin
// and reads a JSON response from stdout:
//
//	hop-foo info                 -> Info
//	hop-foo validate  < ValidateRequest -> ValidateResponse
//	hop-foo plan      < PlanRequest     -> Plan
//	hop-foo import    < ImportRequest   -> ImportResponse   (optional)
//	hop-foo check     < CheckRequest    -> CheckResponse    (optional)
//	hop-foo command <name> [args...]    (optional, terminal attached)
//
// A failing request exits non-zero and explains itself on stderr. hop itself
// decides what is dangerous, asks for confirmation, records history and changes
// the shell: a plugin only describes what to do (see Plan).
//
// The built-in kube, ssh, exec and url types implement the same Go interface,
// so a Go plugin is a main package that calls Serve:
//
//	func main() { hopplugin.Serve(myPlugin{}) }
package hopplugin

import (
	"context"
	"io"
)

// ProtocolVersion is bumped when the wire format changes incompatibly.
const ProtocolVersion = 1

// Plan kinds.
const (
	// KindExec runs Argv (replacing hop where the OS allows it).
	KindExec = "exec"
	// KindEnv changes environment variables of the calling shell.
	KindEnv = "env"
	// KindOpen opens URL in the browser.
	KindOpen = "open"
)

// Plugin is implemented by every target type.
type Plugin interface {
	// Info describes the plugin; hop caches it, so it must be cheap and static.
	Info() Info
	// Validate checks targets that passed hop's own checks (required fields).
	Validate(ctx context.Context, req ValidateRequest) (ValidateResponse, error)
	// Plan says what to do for one target. It must have no side effects.
	Plan(ctx context.Context, req PlanRequest) (Plan, error)
}

// Importer is implemented by plugins that can discover targets (Info.Import).
type Importer interface {
	Import(ctx context.Context, req ImportRequest) (ImportResponse, error)
}

// Checker is implemented by plugins that add `hop doctor` checks (Info.Check).
type Checker interface {
	Check(ctx context.Context, req CheckRequest) (CheckResponse, error)
}

// Commander is implemented by plugins that add commands (Info.Commands).
type Commander interface {
	Command(ctx context.Context, name string, args []string, streams IO) error
}

// IO are the terminal streams of a Commander.
type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// Info describes a plugin.
type Info struct {
	Protocol    int    `json:"protocol"`
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`

	// Fields are the keys of a target that belong to the plugin. Every other
	// key of a target (env, app, role, ...) is a searchable tag.
	Fields []Field `json:"fields,omitempty"`
	// NameField is the field used as the target name when `name` is omitted.
	NameField string `json:"name_field,omitempty"`
	// Detail is a template over fields ("{host}") shown next to the name.
	Detail string `json:"detail,omitempty"`
	// SearchFields are fields whose values are searchable words.
	SearchFields []string `json:"search_fields,omitempty"`
	// Env lists the environment variables hop passes to the plugin (in
	// PlanRequest.Env and as process environment). Nothing else is passed.
	Env      []string      `json:"env,omitempty"`
	Actions  []ActionInfo  `json:"actions,omitempty"`
	Commands []CommandInfo `json:"commands,omitempty"`
	// Import is set when the plugin implements Importer.
	Import *ImportInfo `json:"import,omitempty"`
	// Check is set when the plugin implements Checker.
	Check bool `json:"check,omitempty"`
}

// Field documents one target field.
type Field struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// ActionInfo is something `hop <words> --action <name>` can do.
type ActionInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Default marks the action used when none is given. Without any default,
	// the first action is the default.
	Default bool `json:"default,omitempty"`
}

// CommandInfo is a command `hop <name>` (or `hop plugin run <plugin> <name>`).
type CommandInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ImportInfo describes `hop import <plugin>`.
type ImportInfo struct {
	Description string  `json:"description,omitempty"`
	Args        []Field `json:"args,omitempty"` // --arg name=value
}

// Target is a resolved target as plugins see it.
type Target struct {
	Name   string            `json:"name"`
	Tags   map[string]string `json:"tags,omitempty"`
	Words  []string          `json:"words,omitempty"`
	Fields map[string]any    `json:"fields,omitempty"`
}

// TargetError is a problem with one target.
type TargetError struct {
	Target  string `json:"target"`
	Message string `json:"message"`
}

// ValidateRequest asks to validate targets of one plugin.
type ValidateRequest struct {
	Targets []Target `json:"targets"`
}

// ValidateResponse lists problems; empty means valid.
type ValidateResponse struct {
	Errors []TargetError `json:"errors,omitempty"`
}

// PlanRequest asks what to do for one target.
type PlanRequest struct {
	Target Target `json:"target"`
	// Action is the requested action (one of Info.Actions, or empty for the default).
	Action string `json:"action,omitempty"`
	// Args are the extra arguments after `--` on the command line.
	Args []string `json:"args,omitempty"`
	// Danger tells the plugin hop considers the target dangerous (informational).
	Danger bool `json:"danger,omitempty"`
	// Shell is the calling shell: bash, zsh or pwsh.
	Shell string `json:"shell,omitempty"`
	// StateDir is a directory the plugin may write files to (see Plan.Files).
	StateDir string `json:"state_dir,omitempty"`
	// Env holds the variables the plugin asked for in Info.Env.
	Env map[string]string `json:"env,omitempty"`
}

// Plan is what a plugin wants done.
type Plan struct {
	Kind string `json:"kind"`

	// KindExec.
	Argv []string          `json:"argv,omitempty"`
	Env  map[string]string `json:"env,omitempty"` // extra environment of the command
	Dir  string            `json:"dir,omitempty"`

	// KindEnv: variables set or unset in the calling shell.
	SetEnv   map[string]string `json:"set_env,omitempty"`
	UnsetEnv []string          `json:"unset_env,omitempty"`

	// KindOpen: an http(s) URL.
	URL string `json:"url,omitempty"`

	// Files are written before acting. Paths must be inside PlanRequest.StateDir.
	Files map[string]string `json:"files,omitempty"`

	// Summary is one line shown to the user.
	Summary string `json:"summary,omitempty"`
}

// ImportRequest asks a plugin to discover targets.
type ImportRequest struct {
	Args     map[string]string `json:"args,omitempty"`
	Existing []Target          `json:"existing,omitempty"` // targets already configured
	// Envs is the environment vocabulary (dev, test, live...) and Aliases maps
	// every alias to its canonical word; use them to tag imported targets.
	Envs    []string          `json:"envs,omitempty"`
	Aliases map[string]string `json:"aliases,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// ImportResponse returns entries in the form they take in the config file:
// `name` and plugin fields plus any tags as plain keys.
type ImportResponse struct {
	Targets []map[string]any `json:"targets"`
	Notes   []string         `json:"notes,omitempty"`
}

// CheckRequest asks a plugin to lint its targets.
type CheckRequest struct {
	Targets []Target `json:"targets"`
	// Envs is the environment vocabulary (dev, test, live...).
	Envs []string `json:"envs,omitempty"`
	// DangerEnv says which of Envs hop treats as dangerous.
	DangerEnv map[string]bool `json:"danger_env,omitempty"`
	// Aliases maps every alias to its canonical word.
	Aliases map[string]string `json:"aliases,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// Finding levels.
const (
	LevelWarn = "warn"
	LevelInfo = "info"
)

// Finding is one thing worth the user's attention.
type Finding struct {
	Level   string `json:"level"`
	Subject string `json:"subject"`
	Message string `json:"message"`
}

// CheckResponse lists findings.
type CheckResponse struct {
	Findings []Finding `json:"findings,omitempty"`
}
