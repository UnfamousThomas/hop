package main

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

type sshPlugin struct{}

func main() { hopplugin.Serve(sshPlugin{}) }

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func (sshPlugin) Info() hopplugin.Info {
	return hopplugin.Info{
		Name:        "ssh",
		Version:     "1.0.0",
		Color:       "2",
		Description: "Open an ssh session, or a port forward, to a host.",
		Fields: []hopplugin.Field{
			{Name: "host", Description: "host name or ssh alias", Required: true},
			{Name: "user", Description: "login name"},
			{Name: "port", Description: "ssh port"},
			{Name: "jump", Description: "jump host (-J); `none` disables one from ssh config"},
			{Name: "identity_file", Description: "private key (-i)"},
			{Name: "options", Description: "extra ssh options as a mapping (-o key=value)"},
			{Name: "forwards", Description: "local port forwards (-L) as a list: [bind:]port:host:port"},
			{Name: "remote_forwards", Description: "remote port forwards (-R) as a list: [bind:]port:host:port"},
			{Name: "dynamic_forwards", Description: "SOCKS proxies (-D) as a list: [bind:]port"},
			{Name: "command", Description: "remote command to run instead of a shell"},
			{Name: "tunnel", Description: "only forward ports, no shell (-N); keeps the connection alive and fails if a forward cannot be set up"},
		},
		NameField:    "host",
		Detail:       "{host}",
		SearchFields: []string{"host"},
		Actions: []hopplugin.ActionInfo{
			{Name: "connect", Description: "open a session (or the tunnel)", Default: true},
			{Name: "run", Description: "run the arguments after -- as a remote command"},
			{Name: "copy", Description: "scp the arguments after --; a leading ':' on a path stands for the host, e.g. -- mc :/usr/local/bin/mc"},
			{Name: "tunnel", Description: "forward the arguments after -- (a bare port means that port on localhost at both ends, or give [bind:]port:host:port); stays open until Ctrl-C"},
		},
		Import: &hopplugin.ImportInfo{
			Description: "Create targets from the Host entries of an ssh config, including port forwards (LocalForward, RemoteForward, DynamicForward) and the usual keep-alive options.",
			Args:        []hopplugin.Field{{Name: "file", Description: "ssh config file (default: ~/.ssh/config)"}},
		},
		Check: true,
	}
}

func (sshPlugin) Validate(_ context.Context, req hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	var resp hopplugin.ValidateResponse
	bad := func(target, msg string) {
		resp.Errors = append(resp.Errors, hopplugin.TargetError{Target: target, Message: msg})
	}
	for _, t := range req.Targets {
		f := hopplugin.Fields(t.Fields)
		if p := f.String("port"); p != "" && !validPort(p) {
			bad(t.Name, fmt.Sprintf("port %q is not a port number", p))
		}
		for _, key := range []string{"forwards", "remote_forwards"} {
			for _, spec := range f.Strings(key) {
				if err := checkForward(spec, 3, 4); err != nil {
					bad(t.Name, fmt.Sprintf("%s: %v (want [bind:]port:host:port)", key, err))
				}
			}
		}
		for _, spec := range f.Strings("dynamic_forwards") {
			if err := checkForward(spec, 1, 2); err != nil {
				bad(t.Name, fmt.Sprintf("dynamic_forwards: %v (want [bind:]port)", err))
			}
		}
		if f.Bool("tunnel") && len(f.Strings("forwards"))+len(f.Strings("remote_forwards"))+len(f.Strings("dynamic_forwards")) == 0 {
			bad(t.Name, "tunnel: true needs forwards, remote_forwards or dynamic_forwards")
		}
	}
	return resp, nil
}

func validPort(p string) bool {
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535
}

func normalizeForward(spec string) string {
	return strings.Join(strings.Fields(spec), ":")
}

func checkForward(spec string, minParts, maxParts int) error {
	parts := strings.Split(normalizeForward(spec), ":")
	if len(parts) < minParts || len(parts) > maxParts {
		return fmt.Errorf("%q is not a valid forward", spec)
	}
	if slices.Contains(parts, "") {
		return fmt.Errorf("%q has an empty part", spec)
	}
	if !validPort(parts[len(parts)-1]) {
		return fmt.Errorf("%q does not end in a port", spec)
	}
	return nil
}

func describeForward(spec string) string {
	parts := strings.Split(normalizeForward(spec), ":")
	switch len(parts) {
	case 4:
		return parts[0] + ":" + parts[1] + " -> " + parts[2] + ":" + parts[3]
	case 3:
		return "localhost:" + parts[0] + " -> " + parts[1] + ":" + parts[2]
	}
	return spec
}

// adHocForward turns a `tunnel` action argument into a `forwards` entry. A
// bare port is shorthand for "this port on localhost at both ends" (the
// common case of reaching a service that's only bound to the remote
// machine's own loopback); anything else must already be a full
// [bind:]port:host:port forward.
func adHocForward(spec string) (string, error) {
	if validPort(spec) {
		return spec + ":localhost:" + spec, nil
	}
	if err := checkForward(spec, 3, 4); err != nil {
		return "", err
	}
	return normalizeForward(spec), nil
}

func hasOption(opts map[string]string, name string) bool {
	for k := range opts {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

func (sshPlugin) Plan(_ context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	f := hopplugin.Fields(req.Target.Fields)
	if req.Action == "copy" {
		return planCopy(f, req)
	}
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
	if req.Action == "tunnel" {
		if len(req.Args) == 0 {
			return hopplugin.Plan{}, fmt.Errorf("the tunnel action needs a port or forward after --, e.g. hop %s --action tunnel -- 5432", req.Target.Name)
		}
		for _, a := range req.Args {
			fw, err := adHocForward(a)
			if err != nil {
				return hopplugin.Plan{}, fmt.Errorf("%q is not a port or a [bind:]port:host:port forward", a)
			}
			forwards = append(forwards, fw)
		}
	}
	for _, fw := range forwards {
		argv = append(argv, "-L", normalizeForward(fw))
	}
	remote := f.Strings("remote_forwards")
	for _, fw := range remote {
		argv = append(argv, "-R", normalizeForward(fw))
	}
	dynamic := f.Strings("dynamic_forwards")
	for _, fw := range dynamic {
		argv = append(argv, "-D", normalizeForward(fw))
	}
	forwarding := len(forwards)+len(remote)+len(dynamic) > 0
	tunnel := (f.Bool("tunnel") || req.Action == "tunnel") && req.Action != "run"
	if tunnel {
		argv = append(argv, "-N")
	}
	if forwarding && !hasOption(opts, "ExitOnForwardFailure") {
		argv = append(argv, "-o", "ExitOnForwardFailure=yes")
	}
	if tunnel && !hasOption(opts, "ServerAliveInterval") {
		argv = append(argv, "-o", "ServerAliveInterval=30")
	}
	dest := f.String("host")
	if user := f.String("user"); user != "" {
		dest = user + "@" + dest
	}
	argv = append(argv, dest)
	summary := "ssh " + dest
	if tunnel {
		var shown []string
		for _, fw := range forwards {
			shown = append(shown, describeForward(fw))
		}
		for _, fw := range remote {
			shown = append(shown, "remote "+describeForward(fw))
		}
		for _, fw := range dynamic {
			shown = append(shown, "socks "+normalizeForward(fw))
		}
		summary = "ssh tunnel via " + dest + ": " + strings.Join(shown, ", ") + " (Ctrl-C closes it)"
	}
	switch {
	case req.Action == "run":
		if len(req.Args) == 0 {
			return hopplugin.Plan{}, fmt.Errorf("the run action needs a command after --, e.g. hop %s --action run -- uptime", req.Target.Name)
		}
		argv = append(argv, req.Args...)
	case f.String("command") != "" && !tunnel:
		argv = append(argv, "-t", f.String("command"))
	}
	return hopplugin.Plan{Kind: hopplugin.KindExec, Argv: argv, Summary: summary}, nil
}

// planCopy builds an scp invocation. scp takes the same jump/identity/port/
// options fields as ssh but spells port as -P (scp's -p means "preserve
// file attributes", already taken), and has no forwards or a remote shell
// to build around, so it doesn't share ssh's argv assembly.
func planCopy(f hopplugin.Fields, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	if len(req.Args) == 0 {
		return hopplugin.Plan{}, fmt.Errorf("the copy action needs source/destination paths after --, with ':' standing for the host, e.g. hop %s --action copy -- mc :/usr/local/bin/mc", req.Target.Name)
	}
	argv := []string{"scp"}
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
		argv = append(argv, "-P", p)
	}
	opts := f.Map("options")
	for _, k := range slices.Sorted(maps.Keys(opts)) {
		argv = append(argv, "-o", k+"="+opts[k])
	}
	dest := f.String("host")
	if user := f.String("user"); user != "" {
		dest = user + "@" + dest
	}
	args := slices.Clone(req.Args)
	for i, a := range args {
		if strings.HasPrefix(a, ":") {
			args[i] = dest + a
		}
	}
	argv = append(argv, args...)
	return hopplugin.Plan{Kind: hopplugin.KindExec, Argv: argv, Summary: "scp " + strings.Join(args, " ")}, nil
}

//nolint:unparam // implements hopplugin.Checker
func (sshPlugin) Check(context.Context, hopplugin.CheckRequest) (hopplugin.CheckResponse, error) {
	if _, err := exec.LookPath("ssh"); err != nil {
		return hopplugin.CheckResponse{Findings: []hopplugin.Finding{
			{Level: hopplugin.LevelWarn, Subject: "ssh", Message: "not found in PATH, but ssh targets are configured"},
		}}, nil
	}
	return hopplugin.CheckResponse{}, nil
}

func (sshPlugin) Import(_ context.Context, req hopplugin.ImportRequest) (hopplugin.ImportResponse, error) {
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
		_, local := e["forwards"]
		_, remote := e["remote_forwards"]
		_, dynamic := e["dynamic_forwards"]
		forwarding := local || remote || dynamic
		if !have[e["name"].(string)] && (forwarding || !have[e["host"].(string)]) {
			resp.Targets = append(resp.Targets, e)
		}
	}
	return resp, nil
}

var importedOptions = map[string]string{
	"serveraliveinterval":   "ServerAliveInterval",
	"serveralivecountmax":   "ServerAliveCountMax",
	"exitonforwardfailure":  "ExitOnForwardFailure",
	"stricthostkeychecking": "StrictHostKeyChecking",
	"userknownhostsfile":    "UserKnownHostsFile",
	"forwardagent":          "ForwardAgent",
	"compression":           "Compression",
	"loglevel":              "LogLevel",
	"connecttimeout":        "ConnectTimeout",
	"identitiesonly":        "IdentitiesOnly",
}

func appendValue(entry map[string]any, key, val string) {
	list, _ := entry[key].([]string)
	entry[key] = append(list, val)
}

func finishEntry(cur map[string]any, aliases []string, sessionNone bool) map[string]any {
	name := cur["name"].(string)
	if _, ok := cur["host"]; !ok {
		cur["host"] = name
	}
	if len(aliases) > 1 {
		cur["words"] = aliases[1:]
	}
	_, local := cur["forwards"]
	_, remote := cur["remote_forwards"]
	_, dynamic := cur["dynamic_forwards"]
	forwarding := local || remote || dynamic
	tunnel := forwarding && (sessionNone || strings.Contains(strings.ToLower(name), "tunnel"))
	if tunnel {
		cur["tunnel"] = true
	}
	if opts, ok := cur["options"].(map[string]string); ok {
		if forwarding && strings.EqualFold(opts["ExitOnForwardFailure"], "yes") {
			delete(opts, "ExitOnForwardFailure")
		}
		if tunnel && opts["ServerAliveInterval"] == "30" {
			delete(opts, "ServerAliveInterval")
		}
		if len(opts) == 0 {
			delete(cur, "options")
		}
	}
	return cur
}

func parseSSHConfig(r io.Reader) ([]map[string]any, error) {
	var out []map[string]any
	var cur map[string]any
	var aliases []string
	sessionNone := false
	flush := func() {
		if cur != nil {
			out = append(out, finishEntry(cur, aliases, sessionNone))
			cur, aliases, sessionNone = nil, nil, false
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
		lower := strings.ToLower(key)
		if lower == "host" {
			flush()
			for _, a := range strings.Fields(val) {
				if !strings.ContainsAny(a, "*?!") {
					aliases = append(aliases, a)
				}
			}
			if len(aliases) > 0 {
				cur = map[string]any{"name": aliases[0]}
			}
			continue
		}
		if cur == nil {
			continue
		}
		switch lower {
		case "hostname":
			cur["host"] = val
		case "user":
			cur["user"] = val
		case "port":
			cur["port"] = val
		case "identityfile":
			cur["identity_file"] = val
		case "proxyjump":
			cur["jump"] = val
		case "localforward":
			appendValue(cur, "forwards", normalizeForward(val))
		case "remoteforward":
			appendValue(cur, "remote_forwards", normalizeForward(val))
		case "dynamicforward":
			appendValue(cur, "dynamic_forwards", normalizeForward(val))
		case "sessiontype":
			sessionNone = strings.EqualFold(val, "none")
		default:
			if canonical, ok := importedOptions[lower]; ok {
				opts, _ := cur["options"].(map[string]string)
				if opts == nil {
					opts = map[string]string{}
					cur["options"] = opts
				}
				opts[canonical] = val
			}
		}
	}
	flush()
	return out, sc.Err()
}
