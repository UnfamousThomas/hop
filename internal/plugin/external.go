package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/UnfamousThomas/hop/hopplugin"
)

const callTimeout = 2 * time.Minute

// baseEnv is what every plugin process gets; the rest of the environment is
// withheld unless the plugin lists it in Info.Env.
var baseEnv = []string{
	"PATH", "HOME", "USER", "LOGNAME", "LANG", "TMPDIR", "TMP", "TEMP",
	"USERPROFILE", "SYSTEMROOT", "APPDATA", "LOCALAPPDATA",
}

func pluginEnv(extra []string) []string {
	var env []string
	for _, k := range append(append([]string{}, baseEnv...), extra...) {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// External is a plugin program. Every call starts the program once.
type External struct {
	path string
	info hopplugin.Info
}

var (
	_ hopplugin.Plugin    = (*External)(nil)
	_ hopplugin.Importer  = (*External)(nil)
	_ hopplugin.Checker   = (*External)(nil)
	_ hopplugin.Commander = (*External)(nil)
)

// describe asks a plugin program for its Info and checks the protocol.
func describe(path string) (hopplugin.Info, error) {
	e := &External{path: path}
	var info hopplugin.Info
	if err := e.call(context.Background(), []string{"info"}, nil, &info); err != nil {
		return hopplugin.Info{}, err
	}
	if info.Protocol != hopplugin.ProtocolVersion {
		return hopplugin.Info{}, fmt.Errorf("%s speaks plugin protocol %d, this hop speaks %d; update the plugin or hop",
			path, info.Protocol, hopplugin.ProtocolVersion)
	}
	if !ValidName(info.Name) {
		return hopplugin.Info{}, fmt.Errorf("%s reports the invalid plugin name %q", path, info.Name)
	}
	return info, nil
}

// Info implements hopplugin.Plugin.
func (e *External) Info() hopplugin.Info { return e.info }

// Validate implements hopplugin.Plugin.
func (e *External) Validate(ctx context.Context, req hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	var resp hopplugin.ValidateResponse
	err := e.call(ctx, []string{"validate"}, req, &resp)
	return resp, err
}

// Plan implements hopplugin.Plugin.
func (e *External) Plan(ctx context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	var resp hopplugin.Plan
	err := e.call(ctx, []string{"plan"}, req, &resp)
	return resp, err
}

// Import implements hopplugin.Importer.
func (e *External) Import(ctx context.Context, req hopplugin.ImportRequest) (hopplugin.ImportResponse, error) {
	var resp hopplugin.ImportResponse
	err := e.call(ctx, []string{"import"}, req, &resp)
	return resp, err
}

// Check implements hopplugin.Checker.
func (e *External) Check(ctx context.Context, req hopplugin.CheckRequest) (hopplugin.CheckResponse, error) {
	var resp hopplugin.CheckResponse
	err := e.call(ctx, []string{"check"}, req, &resp)
	return resp, err
}

// Command implements hopplugin.Commander. The terminal is attached directly.
func (e *External) Command(ctx context.Context, name string, args []string, streams hopplugin.IO) error {
	cmd := exec.CommandContext(ctx, e.path, append([]string{"command", name}, args...)...)
	cmd.Env = pluginEnv(e.info.Env)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = streams.In, streams.Out, streams.Err
	return cmd.Run()
}

func (e *External) call(ctx context.Context, args []string, req, resp any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.path, args...)
	cmd.Env = pluginEnv(e.info.Env)
	if req != nil {
		body, err := json.Marshal(req)
		if err != nil {
			return err
		}
		cmd.Stdin = bytes.NewReader(body)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimPrefix(strings.TrimSpace(stderr.String()), "error: ")
		if msg == "" {
			msg = err.Error()
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			msg = "timed out after " + callTimeout.String()
		}
		return fmt.Errorf("plugin %s %s: %s", e.name(), args[0], msg)
	}
	if err := json.Unmarshal(stdout.Bytes(), resp); err != nil {
		return fmt.Errorf("plugin %s %s: invalid response: %w", e.name(), args[0], err)
	}
	return nil
}

func (e *External) name() string {
	if e.info.Name != "" {
		return e.info.Name
	}
	return e.path
}
