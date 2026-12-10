//go:build !unix

package action

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

func runCommand(ctx context.Context, p Plan, streams IO) error {
	cmd := exec.CommandContext(ctx, p.Argv[0], p.Argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = streams.In, streams.Out, streams.Err
	cmd.Dir = p.Dir
	cmd.Env = append(os.Environ(), p.Env...)
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return &ExitError{Code: ee.ExitCode()}
	}
	return err
}
