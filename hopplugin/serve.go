package hopplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// Serve runs the plugin protocol for the current process and exits. Call it
// from main.
func Serve(p Plugin) {
	os.Exit(Main(context.Background(), p, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// Main is Serve without the exit, for tests. It returns the exit code.
func Main(ctx context.Context, p Plugin, args []string, in io.Reader, out, errw io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(errw, "this is a hop plugin; it is started by hop (try `hop plugin info`)")
		return 2
	}
	switch args[0] {
	case "info":
		info := p.Info()
		info.Protocol = ProtocolVersion
		return reply(out, errw, info, nil)
	case "validate":
		resp, err := handle(ctx, in, p.Validate)
		return reply(out, errw, resp, err)
	case "plan":
		resp, err := handle(ctx, in, p.Plan)
		return reply(out, errw, resp, err)
	case "import":
		imp, ok := p.(Importer)
		if !ok {
			return reply(out, errw, nil, errors.New("plugin does not support import"))
		}
		resp, err := handle(ctx, in, imp.Import)
		return reply(out, errw, resp, err)
	case "check":
		chk, ok := p.(Checker)
		if !ok {
			return reply(out, errw, nil, errors.New("plugin does not support check"))
		}
		resp, err := handle(ctx, in, chk.Check)
		return reply(out, errw, resp, err)
	case "command":
		cmd, ok := p.(Commander)
		if !ok || len(args) < 2 {
			return reply(out, errw, nil, errors.New("plugin does not support commands"))
		}
		if err := cmd.Command(ctx, args[1], args[2:], IO{In: in, Out: out, Err: errw}); err != nil {
			_, _ = fmt.Fprintln(errw, "error:", err)
			return 1
		}
		return 0
	}
	_, _ = fmt.Fprintf(errw, "unknown method %q\n", args[0])
	return 2
}

func handle[Req, Resp any](ctx context.Context, in io.Reader, fn func(context.Context, Req) (Resp, error)) (Resp, error) {
	var req Req
	if err := json.NewDecoder(in).Decode(&req); err != nil {
		var zero Resp
		return zero, fmt.Errorf("decode request: %w", err)
	}
	return fn(ctx, req)
}

func reply(out, errw io.Writer, resp any, err error) int {
	if err != nil {
		_, _ = fmt.Fprintln(errw, "error:", err)
		return 1
	}
	if err := json.NewEncoder(out).Encode(resp); err != nil {
		_, _ = fmt.Fprintln(errw, "error:", err)
		return 1
	}
	return 0
}
