package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/UnfamousThomas/hop/hopplugin"
)

// Dir returns the configuration directory ($HOP_CONFIG_DIR or the user config dir).
func Dir() (string, error) {
	if d := os.Getenv("HOP_CONFIG_DIR"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "hop"), nil
}

// PluginDir returns where installed plugins live ($HOP_PLUGIN_DIR or <config dir>/plugins).
func PluginDir() (string, error) {
	if d := os.Getenv("HOP_PLUGIN_DIR"); d != "" {
		return d, nil
	}
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "plugins"), nil
}

// StateDir returns where hop keeps history and plugin state files.
func StateDir() (string, error) {
	if d := os.Getenv("HOP_STATE_DIR"); d != "" {
		return d, nil
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "hop"), nil
	}
	if runtime.GOOS == "windows" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(base, "hop"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "hop"), nil
}

// ErrNotFound is returned by Load when config.yaml does not exist.
var ErrNotFound = errors.New("no hop config found")

var defaultEnvs = []string{"dev", "test", "stage", "live"}

// Registry tells the config which plugins exist and what they accept.
type Registry interface {
	Info(name string) (hopplugin.Info, error)
}

// Config is the merged configuration with all targets expanded.
type Config struct {
	Dir     string
	Aliases map[string][]string
	Envs    []string
	Safety  Safety
	Targets []Target
	// Plugins are the plugins used by at least one section, in first-use order.
	Plugins []string

	canon map[string]string
}

// Load reads <dir>/config.yaml and every <dir>/conf.d/*.yaml.
func Load(dir string, reg Registry) (*Config, error) {
	main := filepath.Join(dir, "config.yaml")
	if _, err := os.Stat(main); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w at %s (run `hop config init`)", ErrNotFound, main)
		}
		return nil, err
	}
	files := []string{main}
	extra, err := filepath.Glob(filepath.Join(dir, "conf.d", "*.y*ml"))
	if err != nil {
		return nil, err
	}
	slices.Sort(extra)
	files = append(files, extra...)

	docs := make([]Document, 0, len(files))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		doc, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		docs = append(docs, doc)
	}
	return Build(dir, reg, files, docs)
}

// Build merges parsed documents and expands their targets. names label the
// documents in error messages.
func Build(dir string, reg Registry, names []string, docs []Document) (*Config, error) {
	c := &Config{Dir: dir, Aliases: map[string][]string{}}
	defaults := map[string]map[string]any{}
	for _, d := range docs {
		for k, v := range d.Aliases {
			c.Aliases[k] = append(c.Aliases[k], v...)
		}
		if len(d.Envs) > 0 {
			c.Envs = d.Envs
		}
		if len(d.Safety.Danger) > 0 {
			c.Safety.Danger = d.Safety.Danger
		}
		if d.Safety.Confirm != nil {
			c.Safety.Confirm = d.Safety.Confirm
		}
		for name, s := range d.Sections {
			defaults[name] = deepMerge(defaults[name], s.Defaults)
		}
	}
	if len(c.Envs) == 0 {
		c.Envs = defaultEnvs
	}
	if len(c.Safety.Danger) == 0 {
		c.Safety.Danger = []map[string]StringList{{"env": {"live", "prod", "production"}}}
	}
	canon, err := buildCanon(c.Aliases)
	if err != nil {
		return nil, err
	}
	c.canon = canon

	infos := map[string]hopplugin.Info{}
	seen := map[string]string{}
	for i, d := range docs {
		for _, name := range d.Order {
			info, ok := infos[name]
			if !ok {
				if info, err = reg.Info(name); err != nil {
					return nil, fmt.Errorf("%s: section %q: %w", names[i], name, err)
				}
				infos[name] = info
				c.Plugins = append(c.Plugins, name)
			}
			for j, entry := range d.Sections[name].Targets {
				src := fmt.Sprintf("%s, %s.targets[%d]", names[i], name, j)
				ts, err := expandEntry(entry, defaults[name], info, src)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", src, err)
				}
				for _, t := range ts {
					if prev, dup := seen[t.Name]; dup {
						return nil, fmt.Errorf("duplicate target name %q (%s and %s)", t.Name, prev, src)
					}
					seen[t.Name] = src
					c.Targets = append(c.Targets, t)
				}
			}
		}
	}
	return c, nil
}

func buildCanon(aliases map[string][]string) (map[string]string, error) {
	canon := map[string]string{}
	keys := slices.Sorted(maps.Keys(aliases))
	for _, k := range keys {
		ck := strings.ToLower(k)
		canon[ck] = ck
	}
	for _, k := range keys {
		ck := strings.ToLower(k)
		for _, a := range aliases[k] {
			a = strings.ToLower(a)
			if prev, ok := canon[a]; ok && prev != ck {
				return nil, fmt.Errorf("alias %q is used for both %q and %q", a, prev, ck)
			}
			canon[a] = ck
		}
	}
	return canon, nil
}

// Canon maps a word to its canonical form through the aliases (lower-cased).
func (c *Config) Canon(w string) string {
	w = strings.ToLower(w)
	if v, ok := c.canon[w]; ok {
		return v
	}
	return w
}

// AliasMap returns every alias with its canonical word.
func (c *Config) AliasMap() map[string]string { return maps.Clone(c.canon) }

// ConfirmDanger reports whether dangerous targets need confirmation.
func (c *Config) ConfirmDanger() bool {
	return c.Safety.Confirm == nil || *c.Safety.Confirm
}

// IsDanger reports whether acting on t needs extra care.
func (c *Config) IsDanger(t Target) bool {
	if t.Danger != nil {
		return *t.Danger
	}
	return c.dangerTags(t.Tags)
}

func (c *Config) dangerTags(tags map[string]string) bool {
	for _, sel := range c.Safety.Danger {
		if len(sel) == 0 {
			continue
		}
		all := true
		for tag, want := range sel {
			have := c.Canon(tags[tag])
			hit := false
			for _, w := range want {
				if c.Canon(w) == have && have != "" {
					hit = true
					break
				}
			}
			if !hit {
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

// DangerEnv says, for each known environment, whether it is dangerous.
func (c *Config) DangerEnv() map[string]bool {
	out := make(map[string]bool, len(c.Envs))
	for _, e := range c.Envs {
		out[e] = c.dangerTags(map[string]string{"env": e})
	}
	return out
}

// Find returns the target with exactly this name.
func (c *Config) Find(name string) (Target, bool) {
	for _, t := range c.Targets {
		if t.Name == name {
			return t, true
		}
	}
	return Target{}, false
}
