package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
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

// StateDir returns where hop keeps history and generated kubeconfig files.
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

// Config is the merged configuration with all targets expanded.
type Config struct {
	Dir      string
	Aliases  map[string][]string
	Envs     []string
	Safety   Safety
	Defaults Defaults
	Targets  []Target

	canon map[string]string
}

// Load reads <dir>/config.yaml and every <dir>/conf.d/*.yaml.
func Load(dir string) (*Config, error) {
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

	var parsed []File
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		pf, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		parsed = append(parsed, pf)
	}
	return build(dir, files, parsed)
}

// Parse decodes one YAML document strictly (unknown keys are errors).
func Parse(data []byte) (File, error) {
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return File{}, err
	}
	return f, nil
}

// FromFiles builds a Config from already parsed documents (used by tests).
func FromFiles(files ...File) (*Config, error) {
	names := make([]string, len(files))
	for i := range names {
		names[i] = fmt.Sprintf("file %d", i+1)
	}
	return build("", names, files)
}

func build(dir string, names []string, files []File) (*Config, error) {
	c := &Config{Dir: dir, Aliases: map[string][]string{}}
	for i, f := range files {
		for k, v := range f.Aliases {
			c.Aliases[k] = append(c.Aliases[k], v...)
		}
		if len(f.Envs) > 0 {
			c.Envs = f.Envs
		}
		if len(f.Safety.Danger) > 0 {
			c.Safety.Danger = f.Safety.Danger
		}
		if f.Safety.Confirm != nil {
			c.Safety.Confirm = f.Safety.Confirm
		}
		if i == 0 {
			c.Defaults = f.Defaults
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

	seen := map[string]string{}
	for i, f := range files {
		for j, spec := range f.Targets {
			src := fmt.Sprintf("%s, targets[%d]", names[i], j)
			ts, err := spec.Expand(c.Defaults, src)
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

// ConfirmDanger reports whether dangerous targets need confirmation.
func (c *Config) ConfirmDanger() bool {
	return c.Safety.Confirm == nil || *c.Safety.Confirm
}

// IsDanger reports whether acting on t needs extra care.
func (c *Config) IsDanger(t Target) bool {
	if t.Danger != nil {
		return *t.Danger
	}
	for _, sel := range c.Safety.Danger {
		if len(sel) == 0 {
			continue
		}
		all := true
		for tag, want := range sel {
			have := c.Canon(t.Tags[tag])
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

// Find returns the target with exactly this name.
func (c *Config) Find(name string) (Target, bool) {
	for _, t := range c.Targets {
		if t.Name == name {
			return t, true
		}
	}
	return Target{}, false
}
