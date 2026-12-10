// Package action turns a target into something to do: a command to run, a
// script for the calling shell to source, or a URL to open.
package action

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/UnfamousThomas/hop/internal/config"
	"github.com/UnfamousThomas/hop/internal/kubecfg"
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

// Plan is a fully resolved action. Building one has no side effects.
type Plan struct {
	Kind    Kind
	Argv    []string
	Env     []string // extra KEY=VALUE entries for KindExec
	Dir     string
	Eval    string
	URL     string
	Files   map[string]string // files to write before acting (path -> content)
	Summary string            // one line for the user
}

// Env is everything Build needs from the outside world.
type Env struct {
	Shell    string
	StateDir string
	Getenv   func(string) string
	// LoadKube reads kubeconfig files; defaults to kubecfg.Load.
	LoadKube func(paths ...string) (*kubecfg.Config, error)
}

func (e Env) getenv(k string) string {
	if e.Getenv == nil {
		return os.Getenv(k)
	}
	return e.Getenv(k)
}

// Build resolves target t. danger marks it for the shell prompt.
func Build(t config.Target, danger bool, e Env) (Plan, error) {
	switch t.Type {
	case config.TypeKube:
		return kubePlan(t, danger, e)
	case config.TypeSSH:
		return sshPlan(t)
	case config.TypeExec:
		return execPlan(t)
	case config.TypeURL:
		return Plan{Kind: KindOpen, URL: t.URL, Summary: "open " + t.URL}, nil
	}
	return Plan{}, fmt.Errorf("target %q has unknown type %q", t.Name, t.Type)
}

func kubePlan(t config.Target, danger bool, e Env) (Plan, error) {
	load := e.LoadKube
	if load == nil {
		load = kubecfg.Load
	}
	orig := e.getenv("HOP_ORIG_KUBECONFIG")
	if orig == "" {
		orig = e.getenv("KUBECONFIG")
	}
	paths := kubecfg.Paths(orig)
	kc, err := load(paths...)
	if err != nil {
		return Plan{}, err
	}
	ctx, ok := kc.Context(t.Kube.Context)
	if !ok {
		return Plan{}, fmt.Errorf("kube context %q (target %q) is not in kubeconfig %s",
			t.Kube.Context, t.Name, strings.Join(paths, string(os.PathListSeparator)))
	}
	overlayPath := filepath.Join(e.StateDir, "kube", safeFileName(t.Name)+".yaml")
	origList := strings.Join(paths, string(os.PathListSeparator))

	set := map[string]string{
		"KUBECONFIG":          overlayPath + string(os.PathListSeparator) + origList,
		"HOP_ORIG_KUBECONFIG": origList,
		"HOP_TARGET":          t.Name,
	}
	var unset []string
	if danger {
		set["HOP_DANGER"] = "1"
	} else {
		unset = append(unset, "HOP_DANGER")
	}
	ns := ctx.Namespace
	if t.Kube.Namespace != "" {
		ns = t.Kube.Namespace
	}
	return Plan{
		Kind:    KindEval,
		Eval:    shell.Exports(e.Shell, set, unset),
		Files:   map[string]string{overlayPath: kubecfg.Overlay(ctx.Name, &ctx, t.Kube.Namespace)},
		Summary: fmt.Sprintf("kube context %s (cluster %s, namespace %s)", ctx.Name, ctx.Cluster, orDash(ns)),
	}, nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func sshPlan(t config.Target) (Plan, error) {
	s := t.SSH
	argv := []string{"ssh"}
	switch s.Jump {
	case "":
	case "none":
		argv = append(argv, "-o", "ProxyJump=none")
	default:
		argv = append(argv, "-J", s.Jump)
	}
	if s.IdentityFile != "" {
		argv = append(argv, "-i", expandHome(s.IdentityFile))
	}
	if s.Port != "" {
		argv = append(argv, "-p", s.Port)
	}
	for _, k := range slices.Sorted(maps.Keys(s.Options)) {
		argv = append(argv, "-o", k+"="+s.Options[k])
	}
	for _, f := range s.Forwards {
		argv = append(argv, "-L", f)
	}
	if s.Tunnel {
		argv = append(argv, "-N")
		if len(s.Forwards) > 0 {
			argv = append(argv, "-o", "ExitOnForwardFailure=yes")
		}
	}
	dest := s.Host
	if s.User != "" {
		dest = s.User + "@" + s.Host
	}
	argv = append(argv, dest)
	if s.Command != "" && !s.Tunnel {
		argv = append(argv, "-t", s.Command)
	}
	return Plan{Kind: KindExec, Argv: argv, Summary: "ssh " + dest}, nil
}

func execPlan(t config.Target) (Plan, error) {
	x := t.Exec
	argv := slices.Clone(x.Command)
	if len(argv) == 0 {
		if runtime.GOOS == "windows" {
			argv = []string{"cmd", "/C", x.Shell}
		} else {
			argv = []string{"sh", "-c", x.Shell}
		}
	}
	var env []string
	for _, k := range slices.Sorted(maps.Keys(x.Env)) {
		env = append(env, k+"="+x.Env[k])
	}
	return Plan{Kind: KindExec, Argv: argv, Env: env, Dir: x.Dir, Summary: "run " + Display(argv)}, nil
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

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func safeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return '_'
	}, s)
}
