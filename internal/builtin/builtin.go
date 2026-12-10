package builtin

import "github.com/UnfamousThomas/hop/hopplugin"

func All() []hopplugin.Plugin {
	return []hopplugin.Plugin{Exec{}, URL{}}
}
