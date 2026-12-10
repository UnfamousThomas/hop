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

func ValidName(name string) bool { return nameRe.MatchString(name) }

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

type Registry struct {
	dir      string
	builtins map[string]hopplugin.Plugin

	mu    sync.Mutex
	cache map[string]*External
}

func NewRegistry(dir string, builtins ...hopplugin.Plugin) *Registry {
	r := &Registry{dir: dir, builtins: map[string]hopplugin.Plugin{}, cache: map[string]*External{}}
	for _, b := range builtins {
		r.builtins[b.Info().Name] = b
	}
	return r
}

func (r *Registry) Dir() string { return r.dir }

func (r *Registry) IsBuiltin(name string) bool {
	_, ok := r.builtins[name]
	return ok
}

func (r *Registry) binPath(name string) string {
	return filepath.Join(r.dir, "hop-"+name+exeSuffix())
}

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
	if IsOfficial(name) {
		hint = "install it with `hop plugin install " + name + "`"
	} else if inst := r.Installed(); len(inst) > 0 {
		hint = "installed: " + strings.Join(inst, ", ") + "; or " + hint
	}
	return fmt.Errorf("no plugin named %q (built in: %s; %s)", name, strings.Join(r.Builtins(), ", "), hint)
}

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

func (r *Registry) Info(name string) (hopplugin.Info, error) {
	p, err := r.Get(name)
	if err != nil {
		return hopplugin.Info{}, err
	}
	return p.Info(), nil
}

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

var ErrBuiltin = errors.New("is a built-in plugin")
