// Package doctor inspects a configuration and a kubeconfig for mistakes, and
// proposes targets for kubeconfig contexts that have none yet.
package doctor

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/UnfamousThomas/hop/internal/config"
	"github.com/UnfamousThomas/hop/internal/kubecfg"
)

// Level is the severity of a Finding.
type Level string

// Severities.
const (
	Warn Level = "warn"
	Info Level = "info"
)

// Finding is one thing worth the user's attention.
type Finding struct {
	Level   Level
	Subject string
	Message string
}

func (f Finding) String() string {
	return fmt.Sprintf("%-4s %s: %s", f.Level, f.Subject, f.Message)
}

// Checker holds what the checks need. LookPath may be nil (exec.LookPath).
type Checker struct {
	Cfg      *config.Config
	Kube     *kubecfg.Config // may be nil when there is no kubeconfig
	LookPath func(string) (string, error)
}

// envsIn returns the canonical environments mentioned in the texts. A word
// counts when it is an environment name or "<env>master" (as in cluster host
// names such as "livemaster").
func (c Checker) envsIn(texts ...string) []string {
	var found []string
	for _, text := range texts {
		for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			for _, env := range c.Cfg.Envs {
				ce := c.Cfg.Canon(env)
				if c.Cfg.Canon(w) == ce || w == ce+"master" {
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

// Run executes all checks.
func (c Checker) Run() []Finding {
	look := c.LookPath
	if look == nil {
		look = exec.LookPath
	}
	var out []Finding
	types := map[string]bool{}
	for _, t := range c.Cfg.Targets {
		types[t.Type] = true
	}
	for _, typ := range []string{config.TypeKube, config.TypeSSH} {
		bin := map[string]string{config.TypeKube: "kubectl", config.TypeSSH: "ssh"}[typ]
		if types[typ] {
			if _, err := look(bin); err != nil {
				out = append(out, Finding{Warn, bin, "not found in PATH, but " + typ + " targets are configured"})
			}
		}
	}

	covered := map[string]bool{}
	for _, t := range c.Cfg.Targets {
		if t.Type != config.TypeKube {
			continue
		}
		covered[t.Kube.Context] = true
		if c.Kube == nil {
			continue
		}
		if _, ok := c.Kube.Context(t.Kube.Context); !ok {
			out = append(out, Finding{Warn, t.Name, fmt.Sprintf("kube context %q does not exist in the kubeconfig", t.Kube.Context)})
		}
	}

	if c.Kube != nil {
		uncovered := 0
		for _, ctx := range c.Kube.Contexts {
			if f, ok := c.envMismatch(ctx); ok {
				out = append(out, f)
			}
			if !covered[ctx.Name] {
				uncovered++
			}
		}
		if uncovered > 0 {
			out = append(out, Finding{Info, "kubeconfig", fmt.Sprintf("%d contexts have no target (run `hop import kube`)", uncovered)})
		}
	}
	return out
}

// dangerous reports whether any of the environments is dangerous under the safety rules.
func (c Checker) dangerous(envs []string) bool {
	return slices.ContainsFunc(envs, func(e string) bool {
		return c.Cfg.IsDanger(config.Target{Tags: map[string]string{"env": e}})
	})
}

// envMismatch flags contexts whose name, cluster, namespace and server disagree
// on whether they are dangerous (for example a "-dev" name on a live cluster).
// A test namespace on a dev cluster is fine; a dev name on a live cluster is not.
func (c Checker) envMismatch(ctx kubecfg.Context) (Finding, bool) {
	server := c.Kube.Clusters[ctx.Cluster].Server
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
	if !(danger && safe) {
		return Finding{}, false
	}
	var desc []string
	for _, k := range []string{"name", "cluster", "namespace"} {
		if len(parts[k]) > 0 {
			desc = append(desc, fmt.Sprintf("%s=%s", k, strings.Join(parts[k], "+")))
		}
	}
	return Finding{Warn, ctx.Name, "environment is inconsistent: " + strings.Join(desc, ", ")}, true
}

// ProposeKube returns specs for kubeconfig contexts that no target covers yet.
func (c Checker) ProposeKube() []config.Spec {
	covered := map[string]bool{}
	for _, t := range c.Cfg.Targets {
		if t.Type == config.TypeKube {
			covered[t.Kube.Context] = true
		}
	}
	var specs []config.Spec
	for _, ctx := range c.Kube.Contexts {
		if covered[ctx.Name] {
			continue
		}
		tags := config.Vars{}
		if ctx.Cluster != "" {
			tags["cluster"] = ctx.Cluster
		}
		if ctx.Namespace != "" {
			tags["namespace"] = ctx.Namespace
		}
		if envs := c.envsIn(ctx.Name); len(envs) == 1 {
			tags["env"] = envs[0]
		}
		specs = append(specs, config.Spec{
			Name: ctx.Name,
			Type: config.TypeKube,
			Tags: tags,
			Kube: &config.KubeSpec{Context: ctx.Name},
		})
	}
	slices.SortFunc(specs, func(a, b config.Spec) int { return strings.Compare(a.Name, b.Name) })
	return specs
}

// MarshalSpecs renders specs as a conf.d document.
func MarshalSpecs(specs []config.Spec) ([]byte, error) {
	doc := struct {
		Targets []config.Spec `yaml:"targets"`
	}{specs}
	body, err := yaml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	header := "# Generated by `hop import kube`. Edit freely; hop never rewrites this file.\n"
	return append([]byte(header), body...), nil
}
