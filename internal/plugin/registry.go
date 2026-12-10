// Package plugin finds, runs and manages hop plugins: the built-in ones and
// external programs named hop-<name> in the plugins directory.
package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/UnfamousThomas/hop/hopplugin"
)

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// ValidName reports whether name can be a plugin name.
func ValidName(name string) bool { return nameRe.MatchString(name) }

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// Registry knows the built-in plugins and the installed external ones.
// External plugins are only ever loaded from its directory, never from PATH.
type Registry struct {
	dir      string
	builtins map[string]hopplugin.Plugin

	mu    sync.Mutex
	cache map[string]*External
}

// NewRegistry returns a registry over dir with the given built-in plugins.
func NewRegistry(dir string, builtins ...hopplugin.Plugin) *Registry {
	r := &Registry{dir: dir, builtins: map[string]hopplugin.Plugin{}, cache: map[string]*External{}}
	for _, b := range builtins {
		r.builtins[b.Info().Name] = b
	}
	return r
}

// Dir is the directory external plugins are installed in.
func (r *Registry) Dir() string { return r.dir }

// IsBuiltin reports whether name is a built-in plugin.
func (r *Registry) IsBuiltin(name string) bool {
	_, ok := r.builtins[name]
	return ok
}

func (r *Registry) binPath(name string) string {
	return filepath.Join(r.dir, "hop-"+name+exeSuffix())
}

// Installed lists the names of installed external plugins.
func (r *Registry) Installed() []string {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, "hop-") || strings.HasSuffix(n, ".json") {
			continue
		}
		n = strings.TrimSuffix(strings.TrimPrefix(n, "hop-"), exeSuffix())
		if ValidName(n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// Builtins lists the names of the built-in plugins.
func (r *Registry) Builtins() []string {
	names := make([]string, 0, len(r.builtins))
	for n := range r.builtins {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func (r *Registry) unknown(name string) error {
	hint := "install one with `hop plugin install <name>`"
	if inst := r.Installed(); len(inst) > 0 {
		hint = "installed: " + strings.Join(inst, ", ") + "; or " + hint
	}
	return fmt.Errorf("no plugin named %q (built in: %s; %s)", name, strings.Join(r.Builtins(), ", "), hint)
}

// Get returns the plugin called name.
func (r *Registry) Get(name string) (hopplugin.Plugin, error) {
	if b, ok := r.builtins[name]; ok {
		return b, nil
	}
	if !ValidName(name) {
		return nil, r.unknown(name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.cache[name]; ok {
		return e, nil
	}
	path := r.binPath(name)
	if _, err := os.Stat(path); err != nil {
		return nil, r.unknown(name)
	}
	info, err := r.cachedInfo(name, path)
	if err != nil {
		return nil, err
	}
	e := &External{path: path, info: info}
	r.cache[name] = e
	return e, nil
}

// Info returns the description of a plugin without running it when possible.
// It satisfies config.Registry.
func (r *Registry) Info(name string) (hopplugin.Info, error) {
	p, err := r.Get(name)
	if err != nil {
		return hopplugin.Info{}, err
	}
	return p.Info(), nil
}

// All returns the descriptions of every built-in and installed plugin.
// Installed plugins that fail to describe themselves are skipped.
func (r *Registry) All() []hopplugin.Info {
	var out []hopplugin.Info
	for _, n := range r.Builtins() {
		out = append(out, r.builtins[n].Info())
	}
	for _, n := range r.Installed() {
		if r.IsBuiltin(n) {
			continue
		}
		if info, err := r.Info(n); err == nil {
			out = append(out, info)
		}
	}
	return out
}

type infoCache struct {
	ModTime int64          `json:"mod_time"`
	Size    int64          `json:"size"`
	Info    hopplugin.Info `json:"info"`
}

// cachedInfo avoids starting the plugin on every hop run: the description is
// stored next to the binary and reused while the binary is unchanged.
func (r *Registry) cachedInfo(name, path string) (hopplugin.Info, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return hopplugin.Info{}, err
	}
	cachePath := path + ".json"
	if data, err := os.ReadFile(cachePath); err == nil {
		var c infoCache
		if json.Unmarshal(data, &c) == nil && c.ModTime == fi.ModTime().UnixNano() && c.Size == fi.Size() && c.Info.Name == name {
			return c.Info, nil
		}
	}
	info, err := describe(path)
	if err != nil {
		return hopplugin.Info{}, err
	}
	if info.Name != name {
		return hopplugin.Info{}, fmt.Errorf("%s describes a plugin named %q; rename it to hop-%s", path, info.Name, info.Name)
	}
	if data, err := json.Marshal(infoCache{ModTime: fi.ModTime().UnixNano(), Size: fi.Size(), Info: info}); err == nil {
		_ = os.WriteFile(cachePath, data, 0o644)
	}
	return info, nil
}

// ErrBuiltin is returned when an operation targets a built-in plugin.
var ErrBuiltin = errors.New("is a built-in plugin")
