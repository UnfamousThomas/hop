package builtin

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/UnfamousThomas/hop/hopplugin"
	"github.com/UnfamousThomas/hop/internal/kubecfg"
)

// Kube switches the kubectl context in the calling shell. It never edits the
// kubeconfig: it writes a small overlay file that holds only `current-context`
// and puts it first in KUBECONFIG; kubectl uses the first file that sets a value.
type Kube struct {
	// Load reads kubeconfig files; nil means kubecfg.Load.
	Load func(paths ...string) (*kubecfg.Config, error)
}

// NewKube returns the kube plugin.
func NewKube() *Kube { return &Kube{} }

func (k *Kube) load(paths ...string) (*kubecfg.Config, error) {
	if k.Load != nil {
		return k.Load(paths...)
	}
	return kubecfg.Load(paths...)
}

// Info implements hopplugin.Plugin.
func (*Kube) Info() hopplugin.Info {
	return hopplugin.Info{
		Name:        "kube",
		Description: "Switch the kubectl context in the current shell, per terminal.",
		Fields: []hopplugin.Field{
			{Name: "context", Description: "kubeconfig context to select", Required: true},
			{Name: "namespace", Description: "override the namespace of the context"},
		},
		NameField:    "context",
		Detail:       "{context}",
		SearchFields: []string{"context"},
		Env:          []string{"KUBECONFIG", "HOP_ORIG_KUBECONFIG"},
		Actions: []hopplugin.ActionInfo{
			{Name: "use", Description: "select the context in this shell", Default: true},
			{Name: "kubectl", Description: "run kubectl against the context without switching (args after --)"},
		},
		Import: &hopplugin.ImportInfo{
			Description: "Propose targets for kubeconfig contexts that have none.",
			Args:        []hopplugin.Field{{Name: "kubeconfig", Description: "kubeconfig file (default: $KUBECONFIG or ~/.kube/config)"}},
		},
		Check: true,
	}
}

// Validate implements hopplugin.Plugin.
func (*Kube) Validate(context.Context, hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	return hopplugin.ValidateResponse{}, nil
}

func kubePaths(env map[string]string) []string {
	return kubecfg.Paths(cmp.Or(env["HOP_ORIG_KUBECONFIG"], env["KUBECONFIG"]))
}

// Plan implements hopplugin.Plugin.
func (k *Kube) Plan(_ context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	f := hopplugin.Fields(req.Target.Fields)
	name, ns := f.String("context"), f.String("namespace")

	if req.Action == "kubectl" {
		argv := []string{"kubectl", "--context", name}
		if ns != "" {
			argv = append(argv, "--namespace", ns)
		}
		argv = append(argv, req.Args...)
		return hopplugin.Plan{Kind: hopplugin.KindExec, Argv: argv, Summary: "kubectl on " + name}, nil
	}

	paths := kubePaths(req.Env)
	kc, err := k.load(paths...)
	if err != nil {
		return hopplugin.Plan{}, err
	}
	ctx, ok := kc.Context(name)
	if !ok {
		return hopplugin.Plan{}, fmt.Errorf("kube context %q (target %q) is not in kubeconfig %s",
			name, req.Target.Name, strings.Join(paths, string(os.PathListSeparator)))
	}
	sep := string(os.PathListSeparator)
	origList := strings.Join(paths, sep)
	overlay := filepath.Join(req.StateDir, safeFileName(req.Target.Name)+".yaml")
	shown := ctx.Namespace
	if ns != "" {
		shown = ns
	}
	return hopplugin.Plan{
		Kind:    hopplugin.KindEnv,
		SetEnv:  map[string]string{"KUBECONFIG": overlay + sep + origList, "HOP_ORIG_KUBECONFIG": origList},
		Files:   map[string]string{overlay: kubecfg.Overlay(ctx.Name, &ctx, ns)},
		Summary: fmt.Sprintf("kube context %s (cluster %s, namespace %s)", ctx.Name, ctx.Cluster, orDash(shown)),
	}, nil
}

// Import implements hopplugin.Importer.
func (k *Kube) Import(_ context.Context, req hopplugin.ImportRequest) (hopplugin.ImportResponse, error) {
	var paths []string
	if p := req.Args["kubeconfig"]; p != "" {
		paths = []string{p}
	} else {
		paths = kubePaths(req.Env)
	}
	kc, err := k.load(paths...)
	if err != nil {
		return hopplugin.ImportResponse{}, err
	}
	covered := map[string]bool{}
	for _, t := range req.Existing {
		covered[hopplugin.Fields(t.Fields).String("context")] = true
	}
	var resp hopplugin.ImportResponse
	detect := envChecker{envs: req.Envs, aliases: req.Aliases}
	for _, ctx := range kc.Contexts {
		if covered[ctx.Name] {
			continue
		}
		entry := map[string]any{"context": ctx.Name}
		if ctx.Cluster != "" {
			entry["cluster"] = ctx.Cluster
		}
		if ctx.Namespace != "" {
			entry["ns"] = ctx.Namespace
		}
		if envs := detect.envsIn(ctx.Name); len(envs) == 1 {
			entry["env"] = envs[0]
		}
		resp.Targets = append(resp.Targets, entry)
	}
	slices.SortFunc(resp.Targets, func(a, b map[string]any) int {
		return strings.Compare(a["context"].(string), b["context"].(string))
	})
	return resp, nil
}

// Check implements hopplugin.Checker.
func (k *Kube) Check(_ context.Context, req hopplugin.CheckRequest) (hopplugin.CheckResponse, error) {
	kc, err := k.load(kubePaths(req.Env)...)
	if err != nil {
		return hopplugin.CheckResponse{Findings: []hopplugin.Finding{
			{Level: hopplugin.LevelInfo, Subject: "kubeconfig", Message: "not checked: " + err.Error()},
		}}, nil
	}
	c := envChecker{envs: req.Envs, aliases: req.Aliases, danger: req.DangerEnv}
	var out []hopplugin.Finding
	covered := map[string]bool{}
	for _, t := range req.Targets {
		name := hopplugin.Fields(t.Fields).String("context")
		covered[name] = true
		if _, ok := kc.Context(name); !ok {
			out = append(out, hopplugin.Finding{Level: hopplugin.LevelWarn, Subject: t.Name,
				Message: fmt.Sprintf("kube context %q does not exist in the kubeconfig", name)})
		}
	}
	uncovered := 0
	for _, ctx := range kc.Contexts {
		if msg, bad := c.mismatch(kc, ctx); bad {
			out = append(out, hopplugin.Finding{Level: hopplugin.LevelWarn, Subject: ctx.Name, Message: msg})
		}
		if !covered[ctx.Name] {
			uncovered++
		}
	}
	if uncovered > 0 {
		out = append(out, hopplugin.Finding{Level: hopplugin.LevelInfo, Subject: "kubeconfig",
			Message: fmt.Sprintf("%d contexts have no target (run `hop import kube`)", uncovered)})
	}
	return hopplugin.CheckResponse{Findings: out}, nil
}

type envChecker struct {
	envs    []string
	aliases map[string]string
	danger  map[string]bool
}

func (c envChecker) canon(w string) string {
	if v, ok := c.aliases[w]; ok {
		return v
	}
	return w
}

// envsIn returns the canonical environments mentioned in the texts. A word
// counts when it is an environment name or "<env>master" (as in cluster host
// names such as "livemaster").
func (c envChecker) envsIn(texts ...string) []string {
	var found []string
	for _, text := range texts {
		for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			for _, env := range c.envs {
				ce := c.canon(env)
				if c.canon(w) == ce || w == ce+"master" {
					if !slices.Contains(found, ce) {
						found = append(found, ce)
					}
				}
			}
		}
	}
	slices.Sort(found)
	return found
}

func (c envChecker) dangerous(envs []string) bool {
	return slices.ContainsFunc(envs, func(e string) bool { return c.danger[e] || c.danger[c.canon(e)] })
}

// mismatch flags contexts whose name, cluster, namespace and server disagree
// on whether they are dangerous (a "-dev" name on a live cluster). A test
// namespace on a dev cluster is fine.
func (c envChecker) mismatch(kc *kubecfg.Config, ctx kubecfg.Context) (string, bool) {
	server := kc.Clusters[ctx.Cluster].Server
	parts := map[string][]string{
		"name":      c.envsIn(ctx.Name),
		"cluster":   c.envsIn(ctx.Cluster, server),
		"namespace": c.envsIn(ctx.Namespace),
	}
	var danger, safe bool
	for _, envs := range parts {
		if len(envs) == 0 {
			continue
		}
		if c.dangerous(envs) {
			danger = true
		} else {
			safe = true
		}
	}
	if !danger || !safe {
		return "", false
	}
	var desc []string
	for _, k := range []string{"name", "cluster", "namespace"} {
		if len(parts[k]) > 0 {
			desc = append(desc, fmt.Sprintf("%s=%s", k, strings.Join(parts[k], "+")))
		}
	}
	return "environment is inconsistent: " + strings.Join(desc, ", "), true
}
