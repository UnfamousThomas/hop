package config

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/UnfamousThomas/hop/hopplugin"
)

var varRe = regexp.MustCompile(`\$?\{(\w+)\}`)

// Keys of a target entry that belong to hop itself, not to the plugin.
const (
	keyName    = "name"
	keyWords   = "words"
	keyDanger  = "danger"
	keyMatrix  = "matrix"
	keyRows    = "rows"
	keyExclude = "exclude"
)

type renderer struct {
	vars map[string]string
	err  error
}

func (r *renderer) sub(s string) string {
	return varRe.ReplaceAllStringFunc(s, func(m string) string {
		name := varRe.FindStringSubmatch(m)[1]
		v, ok := r.vars[name]
		if !ok {
			if r.err == nil {
				r.err = fmt.Errorf("unknown variable {%s} in %q", name, s)
			}
			return m
		}
		return v
	})
}

// value renders templates inside any YAML value.
func (r *renderer) value(v any) any {
	switch x := v.(type) {
	case string:
		return r.sub(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = r.value(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = r.value(item)
		}
		return out
	}
	return v
}

func scalar(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool, int, int64, uint64, float64:
		return fmt.Sprint(x), true
	}
	return "", false
}

func toStrings(v any) ([]string, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			s, ok := scalar(item)
			if !ok {
				return nil, fmt.Errorf("expected a list of plain values, got %v", item)
			}
			out = append(out, s)
		}
		return out, nil
	default:
		s, ok := scalar(x)
		if !ok {
			return nil, fmt.Errorf("expected a value or a list of values, got %v", v)
		}
		return []string{s}, nil
	}
}

func toVarsList(v any, what string) ([]map[string]string, error) {
	if v == nil {
		return nil, nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a list of mappings", what)
	}
	out := make([]map[string]string, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s must be a list of mappings", what)
		}
		row := make(map[string]string, len(m))
		for k, val := range m {
			s, ok := scalar(val)
			if !ok {
				return nil, fmt.Errorf("%s: value of %q must be a plain value", what, k)
			}
			row[k] = s
		}
		out = append(out, row)
	}
	return out, nil
}

func toMatrix(v any) (map[string][]string, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("matrix must be a mapping of lists")
	}
	out := make(map[string][]string, len(m))
	for k, val := range m {
		list, err := toStrings(val)
		if err != nil {
			return nil, fmt.Errorf("matrix %q: %w", k, err)
		}
		out[k] = list
	}
	return out, nil
}

func cartesian(matrix map[string][]string) []map[string]string {
	combos := []map[string]string{{}}
	for _, k := range slices.Sorted(maps.Keys(matrix)) {
		var next []map[string]string
		for _, c := range combos {
			for _, v := range matrix[k] {
				n := maps.Clone(c)
				n[k] = v
				next = append(next, n)
			}
		}
		combos = next
	}
	return combos
}

func excluded(ex []map[string]string, vars map[string]string) bool {
	for _, e := range ex {
		all := len(e) > 0
		for k, v := range e {
			if vars[k] != v {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// deepMerge returns base overlaid with over; mappings merge, other values are replaced.
func deepMerge(base, over map[string]any) map[string]any {
	out := maps.Clone(base)
	if out == nil {
		out = map[string]any{}
	}
	for k, v := range over {
		if om, ok := v.(map[string]any); ok {
			if bm, ok := out[k].(map[string]any); ok {
				out[k] = deepMerge(bm, om)
				continue
			}
		}
		out[k] = v
	}
	return out
}

// expandEntry turns one entry of a section into concrete targets.
func expandEntry(entry, defaults map[string]any, info hopplugin.Info, source string) ([]Target, error) {
	raw := maps.Clone(entry)
	take := func(k string) any { v := raw[k]; delete(raw, k); return v }
	nameV, wordsV, dangerV := take(keyName), take(keyWords), take(keyDanger)
	matrixV, rowsV, excludeV := take(keyMatrix), take(keyRows), take(keyExclude)

	matrix, err := toMatrix(matrixV)
	if err != nil {
		return nil, err
	}
	rows, err := toVarsList(rowsV, "rows")
	if err != nil {
		return nil, err
	}
	exclude, err := toVarsList(excludeV, "exclude")
	if err != nil {
		return nil, err
	}
	var danger *bool
	if dangerV != nil {
		b, ok := dangerV.(bool)
		if !ok {
			return nil, fmt.Errorf("danger must be true or false")
		}
		danger = &b
	}
	if len(rows) == 0 {
		rows = []map[string]string{{}}
	}

	var out []Target
	for _, row := range rows {
		for _, combo := range cartesian(matrix) {
			vars := maps.Clone(row)
			maps.Copy(vars, combo)
			if excluded(exclude, vars) {
				continue
			}
			t, err := renderTarget(raw, defaults, nameV, wordsV, vars, info)
			if err != nil {
				return nil, err
			}
			t.Danger = danger
			t.Source = source
			out = append(out, t)
		}
	}
	return out, nil
}

func renderTarget(raw, defaults map[string]any, nameV, wordsV any, vars map[string]string, info hopplugin.Info) (Target, error) {
	r := &renderer{vars: maps.Clone(vars)}
	nameTmpl, _ := nameV.(string)
	name := r.sub(nameTmpl)
	if name != "" {
		r.vars["name"] = name
	}
	merged := deepMerge(r.value(defaults).(map[string]any), r.value(raw).(map[string]any))
	if name == "" && info.NameField != "" {
		if s, ok := scalar(merged[info.NameField]); ok {
			name = s
		}
	}
	if name == "" {
		return Target{}, fmt.Errorf("a %s target needs a `name`", info.Name)
	}
	if r.err != nil {
		return Target{}, fmt.Errorf("target %q: %w", name, r.err)
	}

	known := make(map[string]hopplugin.Field, len(info.Fields))
	for _, f := range info.Fields {
		known[f.Name] = f
	}
	t := Target{Name: name, Type: info.Name, Tags: map[string]string{}, Fields: map[string]any{}}
	for _, k := range slices.Sorted(maps.Keys(merged)) {
		v := merged[k]
		if v == nil {
			continue
		}
		if _, ok := known[k]; ok {
			t.Fields[k] = v
			continue
		}
		s, ok := scalar(v)
		if !ok {
			return Target{}, fmt.Errorf("target %q: %q is not a field of the %s plugin and tags must be single values (fields: %s)",
				name, k, info.Name, fieldNames(info))
		}
		t.Tags[k] = s
	}
	for k, v := range vars {
		if strings.HasPrefix(k, "_") || k == "name" {
			continue
		}
		if _, ok := t.Tags[k]; !ok {
			t.Tags[k] = v
		}
	}
	for _, f := range info.Fields {
		if f.Required && isEmpty(t.Fields[f.Name]) {
			return Target{}, fmt.Errorf("target %q: the %s plugin needs `%s`", name, info.Name, f.Name)
		}
	}

	words, err := toStrings(wordsV)
	if err != nil {
		return Target{}, fmt.Errorf("target %q: words: %w", name, err)
	}
	for _, w := range words {
		t.Words = append(t.Words, r.sub(w))
	}
	for _, f := range info.SearchFields {
		vals, _ := toStrings(t.Fields[f])
		t.Words = append(t.Words, vals...)
	}
	if r.err != nil {
		return Target{}, fmt.Errorf("target %q: %w", name, r.err)
	}
	t.detail = renderDetail(info.Detail, t.Fields)
	return t, nil
}

func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	}
	return false
}

func fieldNames(info hopplugin.Info) string {
	names := make([]string, 0, len(info.Fields))
	for _, f := range info.Fields {
		names = append(names, f.Name)
	}
	return strings.Join(names, ", ")
}

func renderDetail(tmpl string, fields map[string]any) string {
	if tmpl == "" {
		return ""
	}
	return varRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		name := varRe.FindStringSubmatch(m)[1]
		list, _ := toStrings(fields[name])
		return strings.Join(list, " ")
	})
}
