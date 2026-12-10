//go:build unix

package action

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// runCommand replaces the hop process, so the command owns the terminal and
// receives signals directly.
func runCommand(_ context.Context, p Plan, _ IO) error {
	path, err := exec.LookPath(p.Argv[0])
	if err != nil {
		return err
	}
	if p.Dir != "" {
		if err := os.Chdir(p.Dir); err != nil {
			return err
		}
	}
	if err := syscall.Exec(path, p.Argv, append(os.Environ(), p.Env...)); err != nil {
		return fmt.Errorf("exec %s: %w", p.Argv[0], err)
	}
	return nil
}
