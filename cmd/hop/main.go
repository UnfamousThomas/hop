// Command hop jumps to kubectl contexts, ssh hosts and other tools by words.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/UnfamousThomas/hop/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Execute(ctx, version, os.Args[1:], cli.Streams{In: os.Stdin, Out: os.Stdout, Err: os.Stderr})
	stop()
	os.Exit(code)
}
