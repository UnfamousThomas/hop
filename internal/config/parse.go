package config

import (
	"errors"
	"fmt"

	"go.yaml.in/yaml/v3"
)

// Parse decodes one YAML document. Unknown keys inside sections are errors;
// whether a section's plugin exists is checked when the config is built.
func Parse(data []byte) (Document, error) {
	doc := Document{Aliases: map[string]StringList{}, Sections: map[string]Section{}}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return Document{}, err
	}
	if root.Kind == 0 { // empty file
		return doc, nil
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return Document{}, errors.New("the top level of the config must be a mapping")
	}
	m := root.Content[0]
	for i := 0; i+1 < len(m.Content); i += 2 {
		key, val := m.Content[i], m.Content[i+1]
		var err error
		switch key.Value {
		case "aliases":
			err = val.Decode(&doc.Aliases)
		case "envs":
			err = val.Decode(&doc.Envs)
		case "safety":
			err = val.Decode(&doc.Safety)
		default:
			var s Section
			if s, err = parseSection(key.Value, val); err == nil {
				if _, dup := doc.Sections[key.Value]; dup {
					err = fmt.Errorf("line %d: section %q appears twice", key.Line, key.Value)
				}
				doc.Sections[key.Value] = s
				doc.Order = append(doc.Order, key.Value)
			}
		}
		if err != nil {
			return Document{}, fmt.Errorf("%s: %w", key.Value, err)
		}
	}
	return doc, nil
}

func parseSection(name string, n *yaml.Node) (Section, error) {
	if n.Kind != yaml.MappingNode {
		return Section{}, fmt.Errorf("line %d: expected `defaults:` and `targets:` below it", n.Line)
	}
	var s Section
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, val := n.Content[i], n.Content[i+1]
		var err error
		switch key.Value {
		case "defaults":
			err = val.Decode(&s.Defaults)
		case "targets":
			err = val.Decode(&s.Targets)
		default:
			err = fmt.Errorf("line %d: unknown key %q in section %q (want defaults or targets; if %q is meant as a plugin name it must be a top-level section)",
				key.Line, key.Value, name, key.Value)
		}
		if err != nil {
			return Section{}, err
		}
	}
	return s, nil
}
