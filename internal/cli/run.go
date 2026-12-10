package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/UnfamousThomas/hop/internal/action"
	"github.com/UnfamousThomas/hop/internal/config"
	"github.com/UnfamousThomas/hop/internal/history"
	"github.com/UnfamousThomas/hop/internal/match"
	"github.com/UnfamousThomas/hop/internal/picker"
	"github.com/UnfamousThomas/hop/internal/shell"
)

var errAmbiguous = errors.New("ambiguous")

type runOpts struct {
	typ    string
	action string
	args   []string // everything after --
	pick   bool
	first  bool
	dryRun bool
	yes    bool
}

func (a *app) validType(typ string) error {
	if typ == "" {
		return nil
	}
	reg, err := a.plugins()
	if err != nil {
		return err
	}
	if _, err := reg.Info(typ); err != nil {
		return fmt.Errorf("--type: %w", err)
	}
	return nil
}

func filterType(targets []config.Target, typ string) []config.Target {
	if typ == "" {
		return targets
	}
	return slices.DeleteFunc(slices.Clone(targets), func(t config.Target) bool { return t.Type != typ })
}

// run resolves the words to one target and acts on it.
func (a *app) run(ctx context.Context, words []string, o runOpts) error {
	if err := a.validType(o.typ); err != nil {
		return err
	}
	cfg, hist, err := a.load()
	if err != nil {
		return err
	}
	if len(words) == 1 && words[0] == "-" {
		return a.goBack(ctx, cfg, hist, o)
	}
	t, err := a.resolve(cfg, hist, words, o)
	if err != nil {
		return err
	}
	return a.act(ctx, cfg, hist, t, o)
}

func (a *app) resolve(cfg *config.Config, hist *history.Store, words []string, o runOpts) (config.Target, error) {
	targets := filterType(cfg.Targets, o.typ)
	if len(targets) == 0 {
		return config.Target{}, errors.New("no targets configured (see `hop config init` and `hop import kube`)")
	}
	m := match.New(cfg.Canon)
	rank := hist.Rank()
	res := m.Filter(targets, words, rank)

	choose := func() (config.Target, error) {
		if !a.interactive() {
			return config.Target{}, fmt.Errorf("%w: %d targets match %q; add words or use a terminal\n%s",
				errAmbiguous, len(res), strings.Join(words, " "), describeMatches(res))
		}
		return picker.Pick(picker.Options{
			Query: strings.Join(words, " "),
			Search: func(q string) []config.Target {
				var out []config.Target
				for _, r := range m.Filter(targets, strings.Fields(q), rank) {
					out = append(out, r.Target)
				}
				return out
			},
			Danger: cfg.IsDanger,
			In:     a.streams.In,
			Out:    a.streams.Err,
		})
	}

	switch {
	case o.pick || len(words) == 0:
		if len(words) == 0 {
			res = nil
			for _, t := range targets {
				res = append(res, match.Result{Target: t})
			}
		}
		return choose()
	case len(res) == 0:
		return config.Target{}, fmt.Errorf("no target matches %q (try `hop list`)", strings.Join(words, " "))
	case len(res) == 1 || o.first:
		return res[0].Target, nil
	case res[0].Score > res[1].Score:
		// One target is clearly the best match (e.g. the word is in its name).
		return res[0].Target, nil
	}
	if len(words) == 1 {
		for _, r := range res {
			if r.Target.Name == words[0] {
				return r.Target, nil
			}
		}
	}
	return choose()
}

func describeMatches(res []match.Result) string {
	var b strings.Builder
	for i, r := range res {
		if i == 10 {
			fmt.Fprintf(&b, "  … %d more\n", len(res)-i)
			break
		}
		fmt.Fprintf(&b, "  %-5s %s  %s\n", r.Target.Type, r.Target.Name, r.Target.Detail())
	}
	return strings.TrimRight(b.String(), "\n")
}

func (a *app) act(ctx context.Context, cfg *config.Config, hist *history.Store, t config.Target, o runOpts) error {
	danger := cfg.IsDanger(t)
	reg, err := a.plugins()
	if err != nil {
		return err
	}
	p, err := reg.Get(t.Type)
	if err != nil {
		return err
	}
	state, err := config.StateDir()
	if err != nil {
		return err
	}
	plan, err := action.Prepare(ctx, p, action.Request{
		Target: t, Action: o.action, Args: o.args, Danger: danger,
		Shell: shell.Detect(), StateDir: state, Getenv: a.getenv,
	})
	if err != nil {
		return err
	}
	if o.dryRun {
		a.printDryRun(t, plan)
		return nil
	}
	if danger && cfg.ConfirmDanger() && !o.yes {
		if err := a.confirm(t); err != nil {
			return err
		}
	}
	if err := hist.Record(t.Name, t.Type); err != nil {
		fmt.Fprintln(a.streams.Err, a.errSt.warn.Render("warning:"), "could not save history:", err)
	}
	label := a.errSt.bold.Render(t.Name)
	if danger {
		label = a.errSt.danger.Render(t.Name + " [dangerous]")
	}
	via := t.Type
	if !reg.IsBuiltin(t.Type) {
		via += " (external plugin)"
	}
	fmt.Fprintf(a.streams.Err, "%s %s %s\n", label, a.errSt.dim.Render("-> "+plan.Summary), a.errSt.dim.Render("["+via+"]"))

	if err := action.Run(ctx, plan, action.IO{In: a.streams.In, Out: a.streams.Out, Err: a.streams.Err}); err != nil {
		return err
	}
	if plan.Kind == action.KindEval {
		return a.emitEval(plan.Eval)
	}
	return nil
}

func (a *app) printDryRun(t config.Target, p action.Plan) {
	out := a.streams.Out
	fmt.Fprintf(out, "target:  %s (%s)\n", t.Name, t.Type)
	switch p.Kind {
	case action.KindExec:
		fmt.Fprintf(out, "run:     %s\n", action.Display(p.Argv))
	case action.KindOpen:
		fmt.Fprintf(out, "open:    %s\n", p.URL)
	case action.KindEval:
		fmt.Fprintf(out, "shell:\n%s", indent(p.Eval))
		for path, content := range p.Files {
			fmt.Fprintf(out, "file:    %s\n%s", path, indent(content))
		}
	}
}

func indent(s string) string {
	var b strings.Builder
	for line := range strings.SplitSeq(strings.TrimRight(s, "\n"), "\n") {
		b.WriteString("  " + line + "\n")
	}
	return b.String()
}

func (a *app) confirm(t config.Target) error {
	if !isTTY(a.streams.In) {
		return fmt.Errorf("%s is dangerous; refusing without a terminal (use --yes)", t.Name)
	}
	fmt.Fprintf(a.streams.Err, "%s %s\nContinue? [y/N] ",
		a.errSt.danger.Render("DANGEROUS TARGET:"), t.Name)
	line, _ := bufio.NewReader(a.streams.In).ReadString('\n')
	if ans := strings.ToLower(strings.TrimSpace(line)); ans != "y" && ans != "yes" {
		return picker.ErrCancelled
	}
	return nil
}

// emitEval hands a script to the shell wrapper (HOP_EVAL_FILE) or, when hop is
// used without it, prints it if stdout is being captured.
func (a *app) emitEval(script string) error {
	if path := a.getenv("HOP_EVAL_FILE"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(script); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	}
	if !isTTY(a.streams.Out) {
		_, err := fmt.Fprint(a.streams.Out, script)
		return err
	}
	fmt.Fprintln(a.streams.Err, a.errSt.warn.Render("shell integration is not active in this shell; nothing changed."))
	fmt.Fprintln(a.streams.Err, a.errSt.dim.Render(a.integrationHint()))
	return errors.New("cannot change the shell without integration")
}

// integrationHint explains how to get the shell integration working: reload
// the startup file when hop is already set up there, otherwise run `hop setup`.
func (a *app) integrationHint() string {
	sh := shell.DetectLogin(a.getenv)
	if home, err := os.UserHomeDir(); err == nil {
		if path, err := shell.RCFile(sh, home); err == nil && shell.Installed(path) {
			return fmt.Sprintf("hop is set up in %s but this shell has not loaded it: run `%s` or open a new terminal", path, reloadHint(sh, path))
		}
	}
	return `run "hop setup" once to add it to your shell startup file, then restart the shell`
}

func (a *app) goBack(ctx context.Context, cfg *config.Config, hist *history.Store, o runOpts) error {
	// The target active in this shell (set by plugins that change the shell).
	current := ""
	if active, ok := cfg.Find(a.getenv("HOP_TARGET")); ok && (o.typ == "" || active.Type == o.typ) {
		current = active.Name
	}
	e, ok := hist.Previous(o.typ, current)
	if !ok {
		return errors.New("no previous target in history")
	}
	t, ok := cfg.Find(e.Target)
	if !ok {
		return fmt.Errorf("previous target %q is no longer in the config", e.Target)
	}
	return a.act(ctx, cfg, hist, t, o)
}
