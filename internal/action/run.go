package action

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// ExitError reports a non-zero exit status of a command hop ran.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return fmt.Sprintf("command exited with status %d", e.Code) }

// IO are the streams a command inherits.
type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// WriteFiles writes the files a plan needs (only when their content changed).
func (p Plan) WriteFiles() error {
	for path, content := range p.Files {
		if old, err := os.ReadFile(path); err == nil && string(old) == content {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Run carries out the plan. For KindEval it only writes files; applying the
// script is the caller's job.
func Run(ctx context.Context, p Plan, streams IO) error {
	if err := p.WriteFiles(); err != nil {
		return fmt.Errorf("write files: %w", err)
	}
	switch p.Kind {
	case KindEval:
		return nil
	case KindOpen:
		return openURL(ctx, p.URL, streams)
	case KindExec:
		return runCommand(ctx, p, streams)
	}
	return fmt.Errorf("unknown plan kind %d", p.Kind)
}

func openURL(ctx context.Context, raw string, streams IO) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("refusing to open %q: not an http(s) URL", raw)
	}
	var argv []string
	switch {
	case runtime.GOOS == "darwin":
		argv = []string{"open", raw}
	case runtime.GOOS == "windows":
		argv = []string{"rundll32", "url.dll,FileProtocolHandler", raw}
	case os.Getenv("WSL_DISTRO_NAME") != "":
		if _, err := exec.LookPath("wslview"); err == nil {
			argv = []string{"wslview", raw}
		} else {
			argv = []string{"explorer.exe", raw}
		}
	default:
		argv = []string{"xdg-open", raw}
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = streams.Out, streams.Err
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) && argv[0] == "explorer.exe" {
		return nil // explorer.exe reports 1 even on success
	}
	return err
}
