package hopplugin

import (
	"fmt"
	"strings"
)

// Fields gives typed access to Target.Fields, whose values come from YAML or
// JSON (strings, numbers, booleans, lists and maps).
type Fields map[string]any

// String returns a scalar field as a string, or "" when missing.
func (f Fields) String(key string) string {
	switch v := f[key].(type) {
	case nil:
		return ""
	case string:
		return v
	case []any, map[string]any, []string, map[string]string:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// Strings returns a list field; a scalar counts as a one-item list.
func (f Fields) Strings(key string) []string {
	switch v := f[key].(type) {
	case nil:
		return nil
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			out = append(out, fmt.Sprint(item))
		}
		return out
	default:
		return []string{f.String(key)}
	}
}

// Map returns a mapping field with its values as strings.
func (f Fields) Map(key string) map[string]string {
	switch v := f[key].(type) {
	case map[string]string:
		return v
	case map[string]any:
		out := make(map[string]string, len(v))
		for k, item := range v {
			out[k] = fmt.Sprint(item)
		}
		return out
	}
	return nil
}

// Bool returns a boolean field; the strings "true" and "yes" count as true.
func (f Fields) Bool(key string) bool {
	switch v := f[key].(type) {
	case bool:
		return v
	case string:
		s := strings.ToLower(v)
		return s == "true" || s == "yes"
	}
	return false
}
