package builtin

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/UnfamousThomas/hop/hopplugin"
)

// SSH connects to hosts. hop builds the ssh arguments itself, so jump hosts,
// keys and options can come from the config instead of ~/.ssh/config.
type SSH struct{}

// Info implements hopplugin.Plugin.
func (SSH) Info() hopplugin.Info {
	return hopplugin.Info{
		Name:        "ssh",
		Description: "Open an ssh session, or a port forward, to a host.",
		Fields: []hopplugin.Field{
			{Name: "host", Description: "host name or ssh alias", Required: true},
			{Name: "user", Description: "login name"},
			{Name: "port", Description: "ssh port"},
			{Name: "jump", Description: "jump host (-J); `none` disables one from ssh config"},
			{Name: "identity_file", Description: "private key (-i)"},
			{Name: "options", Description: "extra ssh options as a mapping (-o key=value)"},
			{Name: "forwards", Description: "port forwards as a list of -L specs"},
			{Name: "command", Description: "remote command to run instead of a shell"},
			{Name: "tunnel", Description: "only forward ports, no shell (-N)"},
		},
		NameField:    "host",
		Detail:       "{host}",
		SearchFields: []string{"host"},
		Actions: []hopplugin.ActionInfo{
			{Name: "connect", Description: "open a session (or the tunnel)", Default: true},
			{Name: "run", Description: "run the arguments after -- as a remote command"},
		},
		Import: &hopplugin.ImportInfo{
			Description: "Create targets from the Host entries of an ssh config.",
			Args:        []hopplugin.Field{{Name: "file", Description: "ssh config file (default: ~/.ssh/config)"}},
		},
		Check: true,
	}
}

// Validate implements hopplugin.Plugin.
func (SSH) Validate(_ context.Context, req hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	var resp hopplugin.ValidateResponse
	for _, t := range req.Targets {
		if p := hopplugin.Fields(t.Fields).String("port"); p != "" {
			if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
				resp.Errors = append(resp.Errors, hopplugin.TargetError{Target: t.Name, Message: fmt.Sprintf("port %q is not a port number", p)})
			}
		}
	}
	return resp, nil
}

// Plan implements hopplugin.Plugin.
func (SSH) Plan(_ context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	f := hopplugin.Fields(req.Target.Fields)
	argv := []string{"ssh"}
	switch jump := f.String("jump"); jump {
	case "":
	case "none":
		argv = append(argv, "-o", "ProxyJump=none")
	default:
		argv = append(argv, "-J", jump)
	}
	if id := f.String("identity_file"); id != "" {
		argv = append(argv, "-i", expandHome(id))
	}
	if p := f.String("port"); p != "" {
		argv = append(argv, "-p", p)
	}
	opts := f.Map("options")
	for _, k := range slices.Sorted(maps.Keys(opts)) {
		argv = append(argv, "-o", k+"="+opts[k])
	}
	forwards := f.Strings("forwards")
	for _, fw := range forwards {
		argv = append(argv, "-L", fw)
	}
	tunnel := f.Bool("tunnel")
	if tunnel && req.Action != "run" {
		argv = append(argv, "-N")
		if len(forwards) > 0 {
			argv = append(argv, "-o", "ExitOnForwardFailure=yes")
		}
	}
	dest := f.String("host")
	if user := f.String("user"); user != "" {
		dest = user + "@" + dest
	}
	argv = append(argv, dest)
	switch {
	case req.Action == "run":
		if len(req.Args) == 0 {
			return hopplugin.Plan{}, fmt.Errorf("the run action needs a command after --, e.g. hop %s --action run -- uptime", req.Target.Name)
		}
		argv = append(argv, req.Args...)
	case f.String("command") != "" && !tunnel:
		argv = append(argv, "-t", f.String("command"))
	}
	return hopplugin.Plan{Kind: hopplugin.KindExec, Argv: argv, Summary: "ssh " + dest}, nil
}

// Check implements hopplugin.Checker.
func (SSH) Check(context.Context, hopplugin.CheckRequest) (hopplugin.CheckResponse, error) {
	if _, err := exec.LookPath("ssh"); err != nil {
		return hopplugin.CheckResponse{Findings: []hopplugin.Finding{
			{Level: hopplugin.LevelWarn, Subject: "ssh", Message: "not found in PATH, but ssh targets are configured"},
		}}, nil
	}
	return hopplugin.CheckResponse{}, nil
}

// Import implements hopplugin.Importer.
func (SSH) Import(_ context.Context, req hopplugin.ImportRequest) (hopplugin.ImportResponse, error) {
	path := req.Args["file"]
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return hopplugin.ImportResponse{}, err
		}
		path = filepath.Join(home, ".ssh", "config")
	}
	f, err := os.Open(path)
	if err != nil {
		return hopplugin.ImportResponse{}, err
	}
	defer func() { _ = f.Close() }()
	entries, err := parseSSHConfig(f)
	if err != nil {
		return hopplugin.ImportResponse{}, err
	}
	have := map[string]bool{}
	for _, t := range req.Existing {
		have[t.Name] = true
		have[hopplugin.Fields(t.Fields).String("host")] = true
	}
	var resp hopplugin.ImportResponse
	for _, e := range entries {
		if !have[e["name"].(string)] && !have[e["host"].(string)] {
			resp.Targets = append(resp.Targets, e)
		}
	}
	return resp, nil
}

// parseSSHConfig reads Host blocks without wildcards.
func parseSSHConfig(r io.Reader) ([]map[string]any, error) {
	var out []map[string]any
	var cur map[string]any
	flush := func() {
		if cur != nil {
			if _, ok := cur["host"]; !ok {
				cur["host"] = cur["name"]
			}
			out = append(out, cur)
			cur = nil
		}
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, " ")
		if !ok {
			key, val, ok = strings.Cut(line, "=")
		}
		if !ok {
			continue
		}
		val = strings.Trim(strings.TrimSpace(val), `"`)
		switch strings.ToLower(key) {
		case "host":
			flush()
			alias := strings.Fields(val)
			if len(alias) > 0 && !strings.ContainsAny(alias[0], "*?!") {
				cur = map[string]any{"name": alias[0]}
			}
		case "hostname":
			if cur != nil {
				cur["host"] = val
			}
		case "user":
			if cur != nil {
				cur["user"] = val
			}
		case "port":
			if cur != nil {
				cur["port"] = val
			}
		case "identityfile":
			if cur != nil {
				cur["identity_file"] = val
			}
		case "proxyjump":
			if cur != nil {
				cur["jump"] = val
			}
		}
	}
	flush()
	return out, sc.Err()
}
