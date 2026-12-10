package hopplugin

import (
	"context"
	"io"
	"strconv"
	"strings"
)

const ProtocolVersion = 1

func ValidColor(c string) bool {
	if rest, ok := strings.CutPrefix(c, "#"); ok {
		if len(rest) != 6 {
			return false
		}
		_, err := strconv.ParseUint(rest, 16, 32)
		return err == nil
	}
	n, err := strconv.Atoi(c)
	return err == nil && n >= 0 && n <= 255
}

const (
	KindExec = "exec"

	KindEnv = "env"

	KindOpen = "open"
)

type Plugin interface {
	Info() Info

	Validate(ctx context.Context, req ValidateRequest) (ValidateResponse, error)

	Plan(ctx context.Context, req PlanRequest) (Plan, error)
}

type Importer interface {
	Import(ctx context.Context, req ImportRequest) (ImportResponse, error)
}

type Checker interface {
	Check(ctx context.Context, req CheckRequest) (CheckResponse, error)
}

type Commander interface {
	Command(ctx context.Context, name string, args []string, streams IO) error
}

type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

type Info struct {
	Protocol    int    `json:"protocol"`
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`

	Color string `json:"color,omitempty"`

	Fields []Field `json:"fields,omitempty"`

	NameField string `json:"name_field,omitempty"`

	Detail string `json:"detail,omitempty"`

	SearchFields []string `json:"search_fields,omitempty"`

	Env      []string      `json:"env,omitempty"`
	Actions  []ActionInfo  `json:"actions,omitempty"`
	Commands []CommandInfo `json:"commands,omitempty"`

	Import *ImportInfo `json:"import,omitempty"`

	Check bool `json:"check,omitempty"`
}

type Field struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type ActionInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`

	Default bool `json:"default,omitempty"`
}

type CommandInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type ImportInfo struct {
	Description string  `json:"description,omitempty"`
	Args        []Field `json:"args,omitempty"`
}

type Target struct {
	Name   string            `json:"name"`
	Tags   map[string]string `json:"tags,omitempty"`
	Words  []string          `json:"words,omitempty"`
	Fields map[string]any    `json:"fields,omitempty"`
}

type TargetError struct {
	Target  string `json:"target"`
	Message string `json:"message"`
}

type ValidateRequest struct {
	Targets []Target `json:"targets"`
}

type ValidateResponse struct {
	Errors []TargetError `json:"errors,omitempty"`
}

type PlanRequest struct {
	Target Target `json:"target"`

	Action string `json:"action,omitempty"`

	Args []string `json:"args,omitempty"`

	Danger bool `json:"danger,omitempty"`

	Shell string `json:"shell,omitempty"`

	StateDir string `json:"state_dir,omitempty"`

	Env map[string]string `json:"env,omitempty"`
}

type Plan struct {
	Kind string `json:"kind"`

	Argv []string          `json:"argv,omitempty"`
	Env  map[string]string `json:"env,omitempty"`
	Dir  string            `json:"dir,omitempty"`

	SetEnv   map[string]string `json:"set_env,omitempty"`
	UnsetEnv []string          `json:"unset_env,omitempty"`

	URL string `json:"url,omitempty"`

	Files map[string]string `json:"files,omitempty"`

	Summary string `json:"summary,omitempty"`
}

type ImportRequest struct {
	Args     map[string]string `json:"args,omitempty"`
	Existing []Target          `json:"existing,omitempty"`

	Envs    []string          `json:"envs,omitempty"`
	Aliases map[string]string `json:"aliases,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type ImportResponse struct {
	Targets []map[string]any `json:"targets"`
	Notes   []string         `json:"notes,omitempty"`
}

type CheckRequest struct {
	Targets []Target `json:"targets"`

	Envs []string `json:"envs,omitempty"`

	DangerEnv map[string]bool `json:"danger_env,omitempty"`

	Aliases map[string]string `json:"aliases,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

const (
	LevelWarn = "warn"
	LevelInfo = "info"
)

type Finding struct {
	Level   string `json:"level"`
	Subject string `json:"subject"`
	Message string `json:"message"`
}

type CheckResponse struct {
	Findings []Finding `json:"findings,omitempty"`
}
