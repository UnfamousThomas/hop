package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/UnfamousThomas/hop/hopplugin"
)

// FirstPartyBase is the Go package path under which hop's own plugins live;
// `hop plugin install docker` means <FirstPartyBase>/hop-docker.
const FirstPartyBase = "github.com/UnfamousThomas/hop/plugins"

// Source describes where an install comes from.
type Source struct {
	// Kind is "dir", "file" or "go".
	Kind string
	// Value is a directory, a file, or a Go package path with version.
	Value string
	// Name is the plugin name the result should have.
	Name string
}

// ResolveSource works out what an install argument means:
//   - a directory: built with `go build`
//   - a file: copied (it must be a hop plugin executable)
//   - a bare name such as "docker": the first-party plugin of that name
//   - a Go package path such as github.com/someone/hop-foo[@version]: `go install`
func ResolveSource(arg string) (Source, error) {
	if arg == "" {
		return Source{}, errors.New("nothing to install")
	}
	if fi, err := os.Stat(arg); err == nil {
		abs, err := filepath.Abs(arg)
		if err != nil {
			return Source{}, err
		}
		name := nameFromBase(filepath.Base(abs))
		if fi.IsDir() {
			return Source{Kind: "dir", Value: abs, Name: name}, nil
		}
		return Source{Kind: "file", Value: abs, Name: name}, nil
	}
	if !strings.ContainsAny(arg, "/.\\") {
		short := strings.TrimPrefix(arg, "hop-")
		return Source{Kind: "go", Value: FirstPartyBase + "/hop-" + short + "@latest", Name: short}, nil
	}
	pkg := arg
	if !strings.Contains(pkg, "@") {
		pkg += "@latest"
	}
	base, _, _ := strings.Cut(pkg, "@")
	return Source{Kind: "go", Value: pkg, Name: nameFromBase(filepath.Base(base))}, nil
}

func nameFromBase(base string) string {
	base = strings.TrimSuffix(base, exeSuffix())
	return strings.TrimPrefix(base, "hop-")
}

// Install installs the plugin described by src into the registry directory,
// verifies it answers the protocol, and returns its description.
func (r *Registry) Install(ctx context.Context, src Source, out, errw io.Writer) (hopplugin.Info, error) {
	if !ValidName(src.Name) {
		return hopplugin.Info{}, fmt.Errorf("%q is not a valid plugin name (lower-case letters, digits, - and _)", src.Name)
	}
	if r.IsBuiltin(src.Name) {
		return hopplugin.Info{}, fmt.Errorf("%q %w and cannot be replaced", src.Name, ErrBuiltin)
	}
	tmp, err := os.MkdirTemp("", "hop-plugin-")
	if err != nil {
		return hopplugin.Info{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	built, err := r.obtain(ctx, src, tmp, out, errw)
	if err != nil {
		return hopplugin.Info{}, err
	}
	// Describe the binary in the temp dir first: a broken plugin never lands in the plugins dir.
	info, err := describe(built)
	if err != nil {
		return hopplugin.Info{}, err
	}
	if info.Name != src.Name {
		return hopplugin.Info{}, fmt.Errorf("the plugin calls itself %q but was installed as %q; install it under its own name", info.Name, src.Name)
	}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		return hopplugin.Info{}, err
	}
	dest := r.binPath(src.Name)
	if err := copyExecutable(built, dest); err != nil {
		return hopplugin.Info{}, err
	}
	_ = os.Remove(dest + ".json")
	r.mu.Lock()
	delete(r.cache, src.Name)
	r.mu.Unlock()
	return info, nil
}

// obtain produces an executable for src inside tmp.
func (r *Registry) obtain(ctx context.Context, src Source, tmp string, out, errw io.Writer) (string, error) {
	switch src.Kind {
	case "file":
		return src.Value, nil
	case "dir":
		target := filepath.Join(tmp, "hop-"+src.Name+exeSuffix())
		cmd := exec.CommandContext(ctx, "go", "build", "-o", target, ".")
		cmd.Dir = src.Value
		cmd.Stdout, cmd.Stderr = out, errw
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("go build in %s: %w (is Go installed?)", src.Value, err)
		}
		return target, nil
	case "go":
		cmd := exec.CommandContext(ctx, "go", "install", src.Value)
		cmd.Env = append(os.Environ(), "GOBIN="+tmp)
		cmd.Stdout, cmd.Stderr = out, errw
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("go install %s: %w (is Go installed, and does the package exist?)", src.Value, err)
		}
		matches, _ := filepath.Glob(filepath.Join(tmp, "hop-*"))
		if len(matches) != 1 {
			return "", fmt.Errorf("go install %s produced %d programs named hop-*, want exactly one", src.Value, len(matches))
		}
		return matches[0], nil
	}
	return "", fmt.Errorf("unknown source kind %q", src.Kind)
}

func copyExecutable(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	tmp := to + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

// Remove uninstalls an external plugin.
func (r *Registry) Remove(name string) error {
	if r.IsBuiltin(name) {
		return fmt.Errorf("%q %w", name, ErrBuiltin)
	}
	if !ValidName(name) {
		return r.unknown(name)
	}
	path := r.binPath(name)
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return r.unknown(name)
		}
		return err
	}
	_ = os.Remove(path + ".json")
	r.mu.Lock()
	delete(r.cache, name)
	r.mu.Unlock()
	return nil
}
