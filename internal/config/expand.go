package config

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

var varRe = regexp.MustCompile(`\$?\{(\w+)\}`)

type renderer struct {
	vars Vars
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

func (r *renderer) subList(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = r.sub(s)
	}
	return out
}

func (r *renderer) subVars(in Vars) Vars {
	if in == nil {
		return nil
	}
	out := make(Vars, len(in))
	for k, v := range in {
		out[k] = r.sub(v)
	}
	return out
}

func cartesian(matrix map[string]StringList) []Vars {
	combos := []Vars{{}}
	keys := slices.Sorted(maps.Keys(matrix))
	for _, k := range keys {
		var next []Vars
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

func excluded(ex []Vars, vars Vars) bool {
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

// Expand turns a spec into concrete targets.
func (s Spec) Expand(def Defaults, source string) ([]Target, error) {
	rows := s.Rows
	if len(rows) == 0 {
		rows = []Vars{{}}
	}
	var out []Target
	for _, row := range rows {
		for _, combo := range cartesian(s.Matrix) {
			vars := Vars{}
			maps.Copy(vars, row)
			maps.Copy(vars, combo)
			if excluded(s.Exclude, vars) {
				continue
			}
			t, err := s.render(vars, def, source)
			if err != nil {
				return nil, err
			}
			out = append(out, t)
		}
	}
	return out, nil
}

func (s Spec) inferType() (string, error) {
	typ := s.Type
	if typ == "" {
		switch {
		case s.Kube != nil:
			typ = TypeKube
		case s.SSH != nil:
			typ = TypeSSH
		case s.Exec != nil:
			typ = TypeExec
		case s.URL != "":
			typ = TypeURL
		default:
			return "", fmt.Errorf("cannot infer type: set `type` or one of kube/ssh/exec/url")
		}
	}
	ok := map[string]bool{
		TypeKube: s.Kube != nil,
		TypeSSH:  s.SSH != nil,
		TypeExec: s.Exec != nil,
		TypeURL:  s.URL != "",
	}
	have, known := ok[typ]
	if !known {
		return "", fmt.Errorf("unknown type %q (want kube, ssh, exec or url)", typ)
	}
	if !have {
		return "", fmt.Errorf("type %q needs a `%s:` block", typ, typ)
	}
	return typ, nil
}

func (s Spec) render(vars Vars, def Defaults, source string) (Target, error) {
	typ, err := s.inferType()
	if err != nil {
		return Target{}, err
	}
	r := &renderer{vars: vars}
	t := Target{Type: typ, Danger: s.Danger, Source: source, Tags: map[string]string{}}

	t.Name = r.sub(s.Name)
	if t.Name == "" {
		switch typ {
		case TypeKube:
			t.Name = r.sub(s.Kube.Context)
		case TypeSSH:
			t.Name = r.sub(s.SSH.Host)
		}
	}
	if t.Name == "" {
		return Target{}, fmt.Errorf("a %s target needs a `name`", typ)
	}
	if _, ok := vars["name"]; !ok {
		vars["name"] = t.Name
	}

	for k, v := range s.Tags {
		t.Tags[k] = r.sub(v)
	}
	for k, v := range vars {
		if strings.HasPrefix(k, "_") || k == "name" {
			continue
		}
		if _, ok := t.Tags[k]; !ok {
			t.Tags[k] = v
		}
	}
	t.Words = r.subList(s.Words)

	switch typ {
	case TypeKube:
		t.Kube = &KubeSpec{Context: r.sub(s.Kube.Context), Namespace: r.sub(s.Kube.Namespace)}
		if t.Kube.Context == "" {
			t.Kube.Context = t.Name
		}
	case TypeSSH:
		m := mergeSSH(def.SSH, *s.SSH)
		t.SSH = &SSHSpec{
			Host:         r.sub(m.Host),
			User:         r.sub(m.User),
			Port:         r.sub(m.Port),
			Jump:         r.sub(m.Jump),
			IdentityFile: r.sub(m.IdentityFile),
			Options:      r.subVars(m.Options),
			Forwards:     r.subList(m.Forwards),
			Command:      r.sub(m.Command),
			Tunnel:       m.Tunnel,
		}
		if t.SSH.Host == "" {
			return Target{}, fmt.Errorf("target %q: ssh.host is required", t.Name)
		}
	case TypeExec:
		t.Exec = &ExecSpec{
			Command: r.subList(s.Exec.Command),
			Shell:   r.sub(s.Exec.Shell),
			Env:     r.subVars(s.Exec.Env),
			Dir:     r.sub(s.Exec.Dir),
		}
		if len(t.Exec.Command) == 0 && t.Exec.Shell == "" {
			return Target{}, fmt.Errorf("target %q: exec needs `command` or `shell`", t.Name)
		}
	case TypeURL:
		t.URL = r.sub(s.URL)
	}
	if r.err != nil {
		return Target{}, fmt.Errorf("target %q: %w", t.Name, r.err)
	}
	return t, nil
}

func mergeSSH(def, own SSHSpec) SSHSpec {
	out := own
	if out.User == "" {
		out.User = def.User
	}
	if out.Port == "" {
		out.Port = def.Port
	}
	if out.Jump == "" {
		out.Jump = def.Jump
	}
	if out.IdentityFile == "" {
		out.IdentityFile = def.IdentityFile
	}
	if len(def.Options) > 0 {
		opts := Vars{}
		maps.Copy(opts, def.Options)
		maps.Copy(opts, own.Options)
		out.Options = opts
	}
	return out
}
