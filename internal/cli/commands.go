package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/UnfamousThomas/hop/internal/config"
	"github.com/UnfamousThomas/hop/internal/match"
	"github.com/UnfamousThomas/hop/internal/shell"
)

const rootLong = `hop jumps to the right kubectl context, ssh host or tool from a few words.

  hop api east live      switch kubectl to the example-api on east, live
  hop ssh redis dev      ssh to a matching host (a picker opens if several match)
  hop api live -a kubectl -- get pods
                         run another action of the target's plugin
  hop -                  go back to the previous target
  hop                    open the picker

Words match in any order, through the aliases in your config. Unclear matches
open a picker. Every kind of target (kube, ssh, ...) is a plugin: see
` + "`hop plugin list`" + `. Targets and aliases live in ` + "`hop config path`" + `.`

func addRunFlags(f *pflag.FlagSet, o *runOpts) {
	f.StringVarP(&o.typ, "type", "t", "", "only consider targets of this plugin (kube, ssh, ...)")
	f.StringVarP(&o.action, "action", "a", "", "what to do with the target (default: the plugin's default action)")
	f.BoolVarP(&o.pick, "pick", "p", false, "always open the picker")
	f.BoolVarP(&o.first, "first", "1", false, "take the best match instead of asking")
	f.BoolVarP(&o.dryRun, "dry-run", "n", false, "show what would happen without doing it")
	f.BoolVarP(&o.yes, "yes", "y", false, "do not ask for confirmation on dangerous targets")
}

func (a *app) runE(o *runOpts) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		words := args
		if i := cmd.ArgsLenAtDash(); i >= 0 {
			words, o.args = args[:i], args[i:]
		}
		return a.run(cmd.Context(), words, *o)
	}
}

func (a *app) rootCommand(version string) *cobra.Command {
	var o runOpts
	root := &cobra.Command{
		Use:                   "hop [words...] [-- args...]",
		Short:                 "Jump to kubectl contexts, ssh hosts and more by describing them",
		Long:                  rootLong,
		Version:               version,
		Args:                  cobra.ArbitraryArgs,
		SilenceUsage:          true,
		SilenceErrors:         true,
		DisableFlagsInUseLine: true,
		CompletionOptions:     cobra.CompletionOptions{HiddenDefaultCmd: true},
		RunE:                  a.runE(&o),
		ValidArgsFunction:     a.completeWords,
	}
	addRunFlags(root.Flags(), &o)
	_ = root.RegisterFlagCompletionFunc("type", a.completePlugins)

	root.AddCommand(
		a.goCommand(),
		a.listCommand(),
		a.recentCommand(),
		a.initCommand(),
		a.setupCommand(),
		a.promptCommand(),
		a.configCommand(),
		a.importCommand(),
		a.doctorCommand(),
		a.pluginCommand(),
	)
	a.addPluginCommands(root)
	return root
}

func (a *app) completePlugins(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	reg, err := a.plugins()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var names []string
	for _, info := range reg.All() {
		names = append(names, info.Name)
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

func (a *app) completeWords(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	cfg, _, err := a.load()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	typ, _ := cmd.Flags().GetString("type")
	m := match.New(cfg.Canon)
	var out []string
	for _, s := range m.Suggest(filterType(cfg.Targets, typ), args) {
		if strings.HasPrefix(s, strings.ToLower(toComplete)) {
			out = append(out, s)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func (a *app) goCommand() *cobra.Command {
	var o runOpts
	c := &cobra.Command{
		Use:               "go [words...] [-- args...]",
		Short:             "Same as `hop [words...]`; use it when a word clashes with a command name",
		Args:              cobra.ArbitraryArgs,
		RunE:              a.runE(&o),
		ValidArgsFunction: a.completeWords,
	}
	addRunFlags(c.Flags(), &o)
	return c
}

type listEntry struct {
	Name   string            `json:"name"`
	Type   string            `json:"type"`
	Detail string            `json:"detail,omitempty"`
	Tags   map[string]string `json:"tags"`
	Words  []string          `json:"words,omitempty"`
	Danger bool              `json:"danger"`
}

func (a *app) listCommand() *cobra.Command {
	var typ string
	var asJSON bool
	c := &cobra.Command{
		Use:     "list [words...]",
		Aliases: []string{"ls"},
		Short:   "List targets, optionally filtered by words",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.validType(typ); err != nil {
				return err
			}
			cfg, hist, err := a.load()
			if err != nil {
				return err
			}
			res := match.New(cfg.Canon).Filter(filterType(cfg.Targets, typ), args, hist.Rank())
			if len(args) == 0 {
				slices.SortStableFunc(res, func(x, y match.Result) int {
					return strings.Compare(x.Target.Type+x.Target.Name, y.Target.Type+y.Target.Name)
				})
			}
			if asJSON {
				entries := make([]listEntry, 0, len(res))
				for _, r := range res {
					entries = append(entries, listEntry{
						Name: r.Target.Name, Type: r.Target.Type, Detail: r.Target.Detail(), Tags: r.Target.Tags,
						Words: r.Target.Words, Danger: cfg.IsDanger(r.Target),
					})
				}
				enc := json.NewEncoder(a.streams.Out)
				enc.SetIndent("", "  ")
				return enc.Encode(entries)
			}
			a.printTable(cfg, res)
			return nil
		},
		ValidArgsFunction: a.completeWords,
	}
	c.Flags().StringVarP(&typ, "type", "t", "", "only list targets of this plugin")
	c.Flags().BoolVar(&asJSON, "json", false, "machine-readable output")
	return c
}

func (a *app) printTable(cfg *config.Config, res []match.Result) {
	typeW, nameW, detailW := 0, 0, 0
	for _, r := range res {
		typeW = max(typeW, len(r.Target.Type))
		nameW = max(nameW, len(r.Target.Name))
		detailW = max(detailW, len(r.Target.Detail()))
	}
	for _, r := range res {
		t := r.Target
		tags := make([]string, 0, len(t.Tags))
		for k, v := range t.Tags {
			tags = append(tags, k+"="+v)
		}
		slices.Sort(tags)
		name := fmt.Sprintf("%-*s", nameW, t.Name)
		if cfg.IsDanger(t) {
			name = a.outSt.danger.Render(name)
		}
		fmt.Fprintf(a.streams.Out, "%-*s %s  %-*s  %s\n", typeW, t.Type, name, detailW, t.Detail(), a.outSt.dim.Render(strings.Join(tags, " ")))
	}
	fmt.Fprintln(a.streams.Err, a.errSt.dim.Render(fmt.Sprintf("%d targets", len(res))))
}

func (a *app) recentCommand() *cobra.Command {
	var typ string
	c := &cobra.Command{
		Use:   "recent",
		Short: "Show recently used targets",
		RunE: func(cmd *cobra.Command, _ []string) error {
			hist, err := a.openHistory()
			if err != nil {
				return err
			}
			for _, e := range hist.Recent(typ) {
				fmt.Fprintf(a.streams.Out, "%-8s %-40s %3dx  %s\n", e.Type, e.Target, e.Count, e.Last.Local().Format("2006-01-02 15:04"))
			}
			return nil
		},
	}
	c.Flags().StringVarP(&typ, "type", "t", "", "only this plugin")
	return c
}

func (a *app) initCommand() *cobra.Command {
	return &cobra.Command{
		Use:       "init <bash|zsh|pwsh>",
		Short:     "Print the shell integration (wrapper function and completion)",
		Long:      "Print the shell integration. Add `eval \"$(hop init bash)\"` (or zsh) to your rc file,\nor `hop init pwsh | Out-String | Invoke-Expression` to your PowerShell profile.\nMost people just run `hop setup`.",
		Args:      cobra.ExactArgs(1),
		ValidArgs: []string{shell.Bash, shell.Zsh, shell.Pwsh},
		RunE: func(cmd *cobra.Command, args []string) error {
			sh := args[0]
			if !shell.Valid(sh) {
				return fmt.Errorf("unsupported shell %q (want bash, zsh or pwsh)", sh)
			}
			var comp bytes.Buffer
			var err error
			switch sh {
			case shell.Bash:
				err = cmd.Root().GenBashCompletionV2(&comp, true)
			case shell.Zsh:
				err = cmd.Root().GenZshCompletion(&comp)
			case shell.Pwsh:
				err = cmd.Root().GenPowerShellCompletionWithDesc(&comp)
			}
			if err != nil {
				return err
			}
			script, err := shell.Init(sh, comp.String())
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(a.streams.Out, script)
			return err
		},
	}
}

func (a *app) promptCommand() *cobra.Command {
	var color bool
	c := &cobra.Command{
		Use:   "prompt",
		Short: "Print the active target for your shell prompt (empty when none)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			name := a.getenv("HOP_TARGET")
			if name == "" {
				return nil
			}
			if a.getenv("HOP_DANGER") != "" {
				name += "!"
				if color {
					name = "\x1b[1;31m" + name + "\x1b[0m"
				}
			}
			fmt.Fprint(a.streams.Out, name)
			return nil
		},
	}
	c.Flags().BoolVar(&color, "color", false, "color dangerous targets red (ANSI)")
	return c
}

func (a *app) configCommand() *cobra.Command {
	c := &cobra.Command{Use: "config", Short: "Manage the configuration"}

	c.AddCommand(&cobra.Command{
		Use:   "path",
		Short: "Print the configuration directory",
		RunE: func(*cobra.Command, []string) error {
			dir, err := config.Dir()
			if err != nil {
				return err
			}
			fmt.Fprintln(a.streams.Out, dir)
			return nil
		},
	})

	var force, empty bool
	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Write a starter config.yaml",
		RunE: func(*cobra.Command, []string) error {
			dir, err := config.Dir()
			if err != nil {
				return err
			}
			path := filepath.Join(dir, "config.yaml")
			if _, err := os.Stat(path); err == nil && !force {
				return fmt.Errorf("%s already exists (use --force to overwrite)", path)
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			reg, err := a.plugins()
			if err != nil {
				return err
			}
			var have []string
			for _, info := range reg.All() {
				have = append(have, info.Name)
			}
			content := config.Starter(have)
			if empty {
				content = "aliases: {}\n"
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				return err
			}
			fmt.Fprintln(a.streams.Err, "wrote", path)
			if missing := a.missingOfficials(reg, true); len(missing) > 0 && !empty {
				fmt.Fprintf(a.streams.Err, "no %s plugin yet: `hop plugin install %s`, then `hop config init --force` adds their examples\n",
					strings.Join(missing, "/"), strings.Join(missing, " "))
			}
			return nil
		},
	}
	initCmd.Flags().BoolVar(&force, "force", false, "overwrite an existing file")
	initCmd.Flags().BoolVar(&empty, "empty", false, "write an empty config instead of the example")
	c.AddCommand(initCmd)

	c.AddCommand(&cobra.Command{
		Use:   "edit",
		Short: "Open config.yaml in $VISUAL or $EDITOR",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := config.Dir()
			if err != nil {
				return err
			}
			editor := cmp.Or(a.getenv("VISUAL"), a.getenv("EDITOR"), "vi")
			parts := strings.Fields(editor)
			ed := exec.CommandContext(cmd.Context(), parts[0], append(parts[1:], filepath.Join(dir, "config.yaml"))...)
			ed.Stdin, ed.Stdout, ed.Stderr = a.streams.In, a.streams.Out, a.streams.Err
			return ed.Run()
		},
	})

	c.AddCommand(&cobra.Command{
		Use:   "check",
		Short: "Validate the configuration and count its targets",
		RunE: func(*cobra.Command, []string) error {
			cfg, _, err := a.load()
			if err != nil {
				return err
			}
			counts := map[string]int{}
			for _, t := range cfg.Targets {
				counts[t.Type]++
			}
			parts := make([]string, 0, len(cfg.Plugins))
			for _, p := range cfg.Plugins {
				parts = append(parts, fmt.Sprintf("%s %d", p, counts[p]))
			}
			fmt.Fprintf(a.streams.Out, "ok: %d targets (%s)\n", len(cfg.Targets), strings.Join(parts, ", "))
			return nil
		},
	})
	return c
}
