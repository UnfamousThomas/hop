// Package builtin implements hop's own target types (kube, ssh, exec, url)
// through the same hopplugin interface external plugins use.
package builtin

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/UnfamousThomas/hop/hopplugin"
)

// All returns the built-in plugins.
func All() []hopplugin.Plugin {
	return []hopplugin.Plugin{NewKube(), SSH{}, Exec{}, URL{}}
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func safeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return '_'
	}, s)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
