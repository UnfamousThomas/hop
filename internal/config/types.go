// Package config loads the hop configuration and expands it into targets.
package config

import (
	"fmt"

	"go.yaml.in/yaml/v3"

	"github.com/UnfamousThomas/hop/hopplugin"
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

// Safety controls which targets are treated as dangerous (for example live).
type Safety struct {
	// Danger lists tag selectors; a target matching any of them is dangerous.
	Danger []map[string]StringList `yaml:"danger"`
	// Confirm asks before acting on a dangerous target. Default true.
	Confirm *bool `yaml:"confirm"`
}

// Section is the part of the config that belongs to one plugin:
//
//	ssh:
//	  defaults: {user: alice}
//	  targets: [...]
type Section struct {
	Defaults map[string]any
	Targets  []map[string]any
}

// Document is one parsed YAML file.
type Document struct {
	Aliases  map[string]StringList
	Envs     StringList
	Safety   Safety
	Sections map[string]Section
	// Order lists the section names in file order.
	Order []string
}

// Target is one resolved, concrete thing hop can act on.
type Target struct {
	Name string
	// Type is the name of the plugin that handles the target.
	Type   string
	Tags   map[string]string
	Words  []string
	Danger *bool
	// Fields are the plugin's own settings (host, context, ...).
	Fields map[string]any
	Source string

	detail string
}

// Detail is where the target actually goes (a host, a context, a URL), or ""
// when that is just the name.
func (t Target) Detail() string {
	if t.detail == t.Name {
		return ""
	}
	return t.detail
}

// ToPlugin converts the target to the form plugins receive.
func (t Target) ToPlugin() hopplugin.Target {
	return hopplugin.Target{Name: t.Name, Tags: t.Tags, Words: t.Words, Fields: t.Fields}
}
