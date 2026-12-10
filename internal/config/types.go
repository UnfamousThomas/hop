package config

import (
	"fmt"

	"go.yaml.in/yaml/v3"

	"github.com/UnfamousThomas/hop/hopplugin"
)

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

type Safety struct {
	Danger []map[string]StringList `yaml:"danger"`

	Confirm *bool `yaml:"confirm"`
}

type Section struct {
	Defaults map[string]any
	Targets  []map[string]any
}

type Document struct {
	Aliases  map[string]StringList
	Envs     StringList
	Safety   Safety
	Sections map[string]Section

	Order []string
}

type Target struct {
	Name string

	Type   string
	Tags   map[string]string
	Words  []string
	Danger *bool

	Fields map[string]any
	Source string

	detail string
}

func (t Target) Detail() string {
	if t.detail == t.Name {
		return ""
	}
	return t.detail
}

func (t Target) ToPlugin() hopplugin.Target {
	return hopplugin.Target{Name: t.Name, Tags: t.Tags, Words: t.Words, Fields: t.Fields}
}
