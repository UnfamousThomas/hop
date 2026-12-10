// Package config loads the hop configuration and expands it into targets.
package config

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

// StringList accepts either a YAML scalar or a sequence of scalars.
type StringList []string

func (s *StringList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		*s = StringList{n.Value}
	case yaml.SequenceNode:
		out := make(StringList, 0, len(n.Content))
		for _, c := range n.Content {
			if c.Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: expected a scalar list item", c.Line)
			}
			out = append(out, c.Value)
		}
		*s = out
	default:
		return fmt.Errorf("line %d: expected a scalar or a list of scalars", n.Line)
	}
	return nil
}

// Vars is a string map whose values may be written as any YAML scalar
// (so `n: 1` and `port: 22` do not need quotes).
type Vars map[string]string

func (v *Vars) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected a mapping", n.Line)
	}
	out := make(Vars, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		val := n.Content[i+1]
		if val.Kind != yaml.ScalarNode {
			return fmt.Errorf("line %d: value of %q must be a scalar", val.Line, n.Content[i].Value)
		}
		out[n.Content[i].Value] = val.Value
	}
	*v = out
	return nil
}

// File is one YAML document (config.yaml or a conf.d file).
type File struct {
	Aliases  map[string]StringList `yaml:"aliases"`
	Envs     StringList            `yaml:"envs"`
	Safety   Safety                `yaml:"safety"`
	Defaults Defaults              `yaml:"defaults"`
	Targets  []Spec                `yaml:"targets"`
}

// Safety controls which targets are treated as dangerous (for example live).
type Safety struct {
	// Danger lists tag selectors; a target matching any of them is dangerous.
	Danger []map[string]StringList `yaml:"danger"`
	// Confirm asks before acting on a dangerous target. Default true.
	Confirm *bool `yaml:"confirm"`
}

// Defaults are merged into every target of that type.
type Defaults struct {
	SSH SSHSpec `yaml:"ssh"`
}

// Spec is one entry under `targets:`. Without matrix and rows it describes a
// single target; otherwise it is a template expanded to many.
type Spec struct {
	Name    string                `yaml:"name,omitempty"`
	Type    string                `yaml:"type,omitempty"`
	Tags    Vars                  `yaml:"tags,omitempty"`
	Words   StringList            `yaml:"words,omitempty"`
	Danger  *bool                 `yaml:"danger,omitempty"`
	Matrix  map[string]StringList `yaml:"matrix,omitempty"`
	Rows    []Vars                `yaml:"rows,omitempty"`
	Exclude []Vars                `yaml:"exclude,omitempty"`

	Kube *KubeSpec `yaml:"kube,omitempty"`
	SSH  *SSHSpec  `yaml:"ssh,omitempty"`
	Exec *ExecSpec `yaml:"exec,omitempty"`
	URL  string    `yaml:"url,omitempty"`
}

// KubeSpec points at a context of the base kubeconfig.
type KubeSpec struct {
	Context   string `yaml:"context"`
	Namespace string `yaml:"namespace,omitempty"`
}

// SSHSpec describes an ssh connection. hop builds the ssh arguments itself.
type SSHSpec struct {
	Host         string     `yaml:"host"`
	User         string     `yaml:"user"`
	Port         string     `yaml:"port"`
	Jump         string     `yaml:"jump"` // "none" disables a jump host
	IdentityFile string     `yaml:"identity_file"`
	Options      Vars       `yaml:"options"`
	Forwards     StringList `yaml:"forwards"` // -L specs
	Command      string     `yaml:"command"`
	Tunnel       bool       `yaml:"tunnel"` // -N: only forward, no shell
}

// ExecSpec runs a local command.
type ExecSpec struct {
	Command StringList `yaml:"command"` // argv
	Shell   string     `yaml:"shell"`   // alternative: a shell command line
	Env     Vars       `yaml:"env"`
	Dir     string     `yaml:"dir"`
}

// Target types.
const (
	TypeKube = "kube"
	TypeSSH  = "ssh"
	TypeExec = "exec"
	TypeURL  = "url"
)

// Target is one resolved, concrete thing hop can act on.
type Target struct {
	Name   string
	Type   string
	Tags   map[string]string
	Words  []string
	Danger *bool
	Kube   *KubeSpec
	SSH    *SSHSpec
	Exec   *ExecSpec
	URL    string
	Source string
}
