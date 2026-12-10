// Command hop-docker is a first-party hop plugin: open a shell in, or follow
// the logs of, docker containers.
//
//	hop plugin install docker
//
//	docker:
//	  targets:
//	    - container: example-api
//	      env: dev
//	      context: remote-dev   # optional docker context
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/UnfamousThomas/hop/hopplugin"
)

type dockerPlugin struct{}

func (dockerPlugin) Info() hopplugin.Info {
	return hopplugin.Info{
		Name:        "docker",
		Version:     "0.1.0",
		Description: "Open a shell in, or follow the logs of, a docker container.",
		Fields: []hopplugin.Field{
			{Name: "container", Description: "container name or id", Required: true},
			{Name: "context", Description: "docker context to use"},
			{Name: "shell", Description: "shell to start (default sh)"},
		},
		NameField:    "container",
		Detail:       "{container}",
		SearchFields: []string{"container"},
		Env:          []string{"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG"},
		Actions: []hopplugin.ActionInfo{
			{Name: "exec", Description: "open a shell in the container", Default: true},
			{Name: "logs", Description: "follow the last 100 log lines"},
		},
		Commands: []hopplugin.CommandInfo{
			{Name: "dps", Description: "list running containers"},
		},
		Import: &hopplugin.ImportInfo{
			Description: "Create targets from the containers docker knows about.",
			Args:        []hopplugin.Field{{Name: "context", Description: "docker context to list"}},
		},
		Check: true,
	}
}

func (dockerPlugin) Validate(context.Context, hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	return hopplugin.ValidateResponse{}, nil
}

func (dockerPlugin) Plan(_ context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	f := hopplugin.Fields(req.Target.Fields)
	argv := []string{"docker"}
	if c := f.String("context"); c != "" {
		argv = append(argv, "--context", c)
	}
	container := f.String("container")
	switch req.Action {
	case "", "exec":
		sh := f.String("shell")
		if sh == "" {
			sh = "sh"
		}
		argv = append(argv, "exec", "-it", container, sh)
	case "logs":
		argv = append(argv, "logs", "-f", "--tail", "100", container)
	default:
		return hopplugin.Plan{}, fmt.Errorf("unknown action %q", req.Action)
	}
	return hopplugin.Plan{Kind: hopplugin.KindExec, Argv: argv, Summary: "docker " + container}, nil
}

func (dockerPlugin) Import(ctx context.Context, req hopplugin.ImportRequest) (hopplugin.ImportResponse, error) {
	args := []string{}
	if c := req.Args["context"]; c != "" {
		args = append(args, "--context", c)
	}
	args = append(args, "ps", "-a", "--format", "{{.Names}}")
	out, err := exec.CommandContext(ctx, "docker", args...).Output()
	if err != nil {
		return hopplugin.ImportResponse{}, fmt.Errorf("docker ps: %w", err)
	}
	have := map[string]bool{}
	for _, t := range req.Existing {
		have[hopplugin.Fields(t.Fields).String("container")] = true
	}
	var resp hopplugin.ImportResponse
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		name := strings.TrimSpace(sc.Text())
		if name == "" || have[name] {
			continue
		}
		entry := map[string]any{"container": name}
		if c := req.Args["context"]; c != "" {
			entry["context"] = c
		}
		resp.Targets = append(resp.Targets, entry)
	}
	return resp, sc.Err()
}

//nolint:unparam // implements hopplugin.Checker
func (dockerPlugin) Check(context.Context, hopplugin.CheckRequest) (hopplugin.CheckResponse, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return hopplugin.CheckResponse{Findings: []hopplugin.Finding{
			{Level: hopplugin.LevelWarn, Subject: "docker", Message: "not found in PATH, but docker targets are configured"},
		}}, nil
	}
	return hopplugin.CheckResponse{}, nil
}

func (dockerPlugin) Command(ctx context.Context, name string, args []string, io hopplugin.IO) error {
	if name != "dps" {
		return errors.New("unknown command " + name)
	}
	cmd := exec.CommandContext(ctx, "docker", append([]string{"ps"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = io.In, io.Out, io.Err
	return cmd.Run()
}

func main() { hopplugin.Serve(dockerPlugin{}) }
