package config

import "strings"

// Detail returns where the target actually goes: the host of an ssh target,
// the context of a kube target when it differs from the name, the command of
// an exec target or the URL. It is shown next to the name in lists.
func (t Target) Detail() string {
	switch t.Type {
	case TypeSSH:
		if t.SSH != nil {
			return t.SSH.Host
		}
	case TypeKube:
		if t.Kube != nil && t.Kube.Context != t.Name {
			return t.Kube.Context
		}
	case TypeExec:
		if t.Exec != nil {
			if t.Exec.Shell != "" {
				return t.Exec.Shell
			}
			return strings.Join(t.Exec.Command, " ")
		}
	case TypeURL:
		return t.URL
	}
	return ""
}
