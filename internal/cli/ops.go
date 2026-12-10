package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/UnfamousThomas/hop/hopplugin"
	"github.com/UnfamousThomas/hop/internal/action"
	"github.com/UnfamousThomas/hop/internal/doctor"
	"github.com/UnfamousThomas/hop/internal/importer"
	"github.com/UnfamousThomas/hop/internal/picker"
	"github.com/UnfamousThomas/hop/internal/plugin"
)

func (a *app) askYesNo(prompt string) bool { return a.ask(prompt, false) }

func (a *app) ask(prompt string, def bool) bool {
	if !isTTY(a.streams.In) {
		return false
	}
	if a.stdin == nil {
		a.stdin = bufio.NewReader(a.streams.In)
	}
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	fmt.Fprint(a.streams.Err, prompt+" "+hint+" ")
	line, _ := a.stdin.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "":
		return def
	case "y", "yes":
		return true
	}
	return false
}

func officialNames() string {
	names := make([]string, 0, len(plugin.Officials))
	for _, o := range plugin.Officials {
		names = append(names, o.Name)
	}
	return strings.Join(names, ", ")
}

func (a *app) missingOfficials(reg *plugin.Registry, recommendedOnly bool) []string {
	installed := reg.Installed()
	var out []string
	for _, o := range plugin.Officials {
		if (o.Recommended || !recommendedOnly) && !slices.Contains(installed, o.Name) {
			out = append(out, o.Name)
		}
	}
	return out
}

func (a *app) installPlugins(ctx context.Context, args []string, yes bool) error {
	reg, err := a.plugins()
	if err != nil {
		return err
	}
	srcs := make([]plugin.Source, 0, len(args))
	for _, arg := range args {
		src, err := plugin.ResolveSource(arg)
		if err != nil {
			return err
		}
		srcs = append(srcs, src)
		fmt.Fprintf(a.streams.Err, "Install plugin %s from %s (%s)\n", a.errSt.bold.Render(src.Name), src.Value, src.Kind)
	}
	fmt.Fprintln(a.streams.Err, a.errSt.warn.Render("Plugins are programs that run with your privileges. Only install code you trust."))
	if !yes && !a.askYesNo("Continue?") {
		return picker.ErrCancelled
	}
	var failed []string
	for _, src := range srcs {
		info, err := reg.Install(ctx, src, a.streams.Err, a.streams.Err)
		if err != nil {
			fmt.Fprintln(a.streams.Err, a.errSt.warn.Render("failed:"), src.Name+":", err)
			failed = append(failed, src.Name)
			continue
		}
		fmt.Fprintln(a.streams.Err, a.errSt.ok.Render("installed "+info.Name+" "+info.Version))
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not install %s", strings.Join(failed, ", "))
	}
	fmt.Fprintln(a.streams.Err, "next: `hop plugin info <name>` shows what to put in the config")
	return nil
}

func nextFreeName(dir, base string) string {
	path := filepath.Join(dir, base+".yaml")
	for i := 2; ; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return path
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.yaml", base, i))
	}
}

func (a *app) importCommand() *cobra.Command {
	var pluginArgs map[string]string
	var yes, dry bool
	c := &cobra.Command{
		Use:   "import <plugin>",
		Short: "Create targets by discovering them (kubeconfig contexts, ssh config hosts, ...)",
		Long: "Asks a plugin to discover targets that the config does not have yet, shows them,\n" +
			"and after confirmation writes them to conf.d/<plugin>-import.yaml. Which plugins\n" +
			"can import is shown by `hop plugin list`; their arguments by `hop plugin info <name>`.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completePlugins,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runImport(cmd.Context(), args[0], pluginArgs, yes, dry)
		},
	}
	c.Flags().StringToStringVar(&pluginArgs, "arg", nil, "plugin argument, repeatable (--arg kubeconfig=/path)")
	c.Flags().BoolVarP(&yes, "yes", "y", false, "write without asking")
	c.Flags().BoolVarP(&dry, "dry-run", "n", false, "print the YAML instead of writing it")
	return c
}

func (a *app) runImport(ctx context.Context, name string, args map[string]string, yes, dry bool) error {
	cfg, _, err := a.load()
	if err != nil {
		return err
	}
	reg, err := a.plugins()
	if err != nil {
		return err
	}
	p, err := reg.Get(name)
	if err != nil {
		return err
	}
	info := p.Info()
	imp, ok := p.(hopplugin.Importer)
	if info.Import == nil || !ok {
		return fmt.Errorf("the %s plugin cannot import targets", name)
	}
	var existing []hopplugin.Target
	for _, t := range cfg.Targets {
		if t.Type == name {
			existing = append(existing, t.ToPlugin())
		}
	}
	env := map[string]string{}
	for _, k := range info.Env {
		if v := a.getenv(k); v != "" {
			env[k] = v
		}
	}
	resp, err := imp.Import(ctx, hopplugin.ImportRequest{
		Args: args, Existing: existing, Envs: cfg.Envs, Aliases: cfg.AliasMap(), Env: env,
	})
	if err != nil {
		return err
	}
	for _, n := range resp.Notes {
		fmt.Fprintln(a.streams.Err, a.errSt.dim.Render("note: "+n))
	}
	if len(resp.Targets) == 0 {
		fmt.Fprintln(a.streams.Err, "nothing new to import")
		return nil
	}
	body, err := importer.Marshal(info, resp.Targets)
	if err != nil {
		return err
	}
	dir := filepath.Join(cfg.Dir, "conf.d")
	dest := nextFreeName(dir, name+"-import")
	fmt.Fprintf(a.streams.Err, "%d new %s targets for %s:\n", len(resp.Targets), name, dest)
	for _, e := range resp.Targets {
		fmt.Fprintf(a.streams.Err, "  %s\n", describeEntry(info, e))
	}
	if dry {
		_, err := a.streams.Out.Write(body)
		return err
	}
	if !yes {
		if !isTTY(a.streams.In) {
			return fmt.Errorf("not a terminal; re-run with --yes to write %s", dest)
		}
		if !a.askYesNo("Write " + dest + "?") {
			return nil
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dest, body, 0o644); err != nil {
		return err
	}
	fmt.Fprintln(a.streams.Err, "wrote", dest)
	return nil
}

func describeEntry(info hopplugin.Info, e map[string]any) string {
	name, _ := e["name"].(string)
	if name == "" {
		name = fmt.Sprint(e[info.NameField])
	}
	var rest []string
	for _, k := range slices.Sorted(maps.Keys(e)) {
		if k != "name" && k != info.NameField {
			rest = append(rest, fmt.Sprintf("%s=%v", k, e[k]))
		}
	}
	return name + "  " + strings.Join(rest, " ")
}

func (a *app) doctorCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check the config and what it points at for mistakes",
		Long: "Asks every plugin in use to validate its targets and run its own checks, for\n" +
			"example kube reports contexts whose name, cluster and namespace disagree on the\n" +
			"environment (a \"dev\" name on a live cluster) and missing kubectl or ssh binaries.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, _, err := a.load()
			if err != nil {
				return err
			}
			reg, err := a.plugins()
			if err != nil {
				return err
			}
			warns := 0
			for _, f := range doctor.Run(cmd.Context(), cfg, reg, a.getenv) {
				style := a.outSt.dim
				if f.Level == hopplugin.LevelWarn {
					warns++
					style = a.outSt.warn
				}
				fmt.Fprintln(a.streams.Out, style.Render(doctor.Format(f)))
			}
			if warns > 0 {
				return fmt.Errorf("%d warnings", warns)
			}
			fmt.Fprintln(a.streams.Err, a.errSt.ok.Render("no problems found"))
			return nil
		},
	}
}

func (a *app) pluginCommand() *cobra.Command {
	c := &cobra.Command{
		Use:   "plugin",
		Short: "List, install and write plugins",
		Long: "Targets come from plugins. exec and url are built in; kube, ssh and docker are\n" +
			"first-party plugins you install with `hop plugin install`, and you can install or\n" +
			"write more. Plugins are programs named hop-<name> in `hop plugin dir`; hop starts\n" +
			"them with a JSON protocol (see the README).",
	}

	c.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List built-in and installed plugins",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			reg, err := a.plugins()
			if err != nil {
				return err
			}
			for _, info := range reg.All() {
				kind := "external"
				if reg.IsBuiltin(info.Name) {
					kind = "built-in"
				}
				var caps []string
				if info.Import != nil {
					caps = append(caps, "import")
				}
				if info.Check {
					caps = append(caps, "doctor")
				}
				if len(info.Commands) > 0 {
					caps = append(caps, "commands")
				}
				fmt.Fprintf(a.streams.Out, "%-10s %-9s %-8s %s\n", info.Name, kind, info.Version, info.Description)
				if len(caps) > 0 {
					fmt.Fprintf(a.streams.Out, "%-10s %s\n", "", a.outSt.dim.Render("supports: "+strings.Join(caps, ", ")))
				}
			}
			return nil
		},
	})

	c.AddCommand(&cobra.Command{
		Use:   "available",
		Short: "List the first-party plugins you can install",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			reg, err := a.plugins()
			if err != nil {
				return err
			}
			installed := reg.Installed()
			for _, o := range plugin.Officials {
				state := "available"
				if slices.Contains(installed, o.Name) {
					state = "installed"
				}
				fmt.Fprintf(a.streams.Out, "%-10s %-10s %s\n", o.Name, state, o.Description)
			}
			fmt.Fprintln(a.streams.Err, a.errSt.dim.Render("install with: hop plugin install <name>..."))
			return nil
		},
	})

	c.AddCommand(&cobra.Command{
		Use:   "dir",
		Short: "Print the directory plugins are installed in",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			reg, err := a.plugins()
			if err != nil {
				return err
			}
			fmt.Fprintln(a.streams.Out, reg.Dir())
			return nil
		},
	})

	c.AddCommand(&cobra.Command{
		Use:               "info <name>",
		Short:             "Show what a plugin offers: fields, actions, commands",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completePlugins,
		RunE: func(_ *cobra.Command, args []string) error {
			reg, err := a.plugins()
			if err != nil {
				return err
			}
			info, err := reg.Info(args[0])
			if err != nil {
				return err
			}
			a.printPluginInfo(reg, info)
			return nil
		},
	})

	var yes bool
	install := &cobra.Command{
		Use:   "install <name | go-package | directory | file>...",
		Short: "Install plugins",
		Long: "Installs plugins into the plugins directory and checks that they answer the protocol.\n\n" +
			"  hop plugin install kube ssh                                first-party plugins from\n" +
			"                                                             " + plugin.FirstPartyBase + "/hop-<name>\n" +
			"  hop plugin install github.com/someone/hop-foo[@version]    any Go package (needs Go)\n" +
			"  hop plugin install ./hop-foo                               a directory (go build) or a program\n\n" +
			"First-party plugins: " + officialNames() + ".\n" +
			"Plugins are programs that run with your privileges: only install code you trust.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.installPlugins(cmd.Context(), args, yes)
		},
	}
	install.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	c.AddCommand(install)

	c.AddCommand(&cobra.Command{
		Use:               "remove <name>",
		Aliases:           []string{"rm", "uninstall"},
		Short:             "Remove an installed plugin",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completePlugins,
		RunE: func(_ *cobra.Command, args []string) error {
			reg, err := a.plugins()
			if err != nil {
				return err
			}
			if err := reg.Remove(args[0]); err != nil {
				return err
			}
			fmt.Fprintln(a.streams.Err, "removed", args[0])
			return nil
		},
	})

	var dir string
	scaffold := &cobra.Command{
		Use:   "new <name>",
		Short: "Create a Go plugin skeleton in ./hop-<name>",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := plugin.Scaffold(cmd.Context(), dir, args[0], true)
			if target != "" {
				fmt.Fprintln(a.streams.Err, "created", target)
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(a.streams.Err, "next: cd %s && hop plugin install .\n", target)
			return nil
		},
	}
	scaffold.Flags().StringVar(&dir, "dir", ".", "where to create the plugin directory")
	c.AddCommand(scaffold)

	c.AddCommand(&cobra.Command{
		Use:                "run <plugin> <command> [args...]",
		Short:              "Run a command provided by a plugin",
		DisableFlagParsing: true,
		Args:               cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runPluginCommand(cmd.Context(), args[0], args[1], args[2:])
		},
	})
	return c
}

func (a *app) printPluginInfo(reg *plugin.Registry, info hopplugin.Info) {
	out := a.streams.Out
	kind := "external"
	if reg.IsBuiltin(info.Name) {
		kind = "built-in"
	}
	fmt.Fprintf(out, "%s (%s) %s\n%s\n\n", a.outSt.bold.Render(info.Name), kind, info.Version, info.Description)
	fmt.Fprintln(out, "Config (fields of a target; every other key is a tag):")
	fmt.Fprintf(out, "  %s:\n    defaults: {...}\n    targets:\n      - name: ...\n", info.Name)
	for _, f := range info.Fields {
		req := ""
		if f.Required {
			req = " (required)"
		}
		fmt.Fprintf(out, "        %-14s %s%s\n", f.Name+":", f.Description, req)
	}
	if info.NameField != "" {
		fmt.Fprintf(out, "  `name` defaults to the %s field.\n", info.NameField)
	}
	if len(info.Actions) > 0 {
		fmt.Fprintln(out, "\nActions (hop <words> -a <action> [-- args]):")
		for _, act := range info.Actions {
			def := ""
			if act.Default {
				def = " (default)"
			}
			fmt.Fprintf(out, "  %-10s %s%s\n", act.Name, act.Description, def)
		}
	}
	if len(info.Commands) > 0 {
		fmt.Fprintln(out, "\nCommands:")
		for _, c := range info.Commands {
			fmt.Fprintf(out, "  hop %-10s %s\n", c.Name, c.Description)
		}
	}
	if info.Import != nil {
		fmt.Fprintf(out, "\nImport (hop import %s [--arg name=value]): %s\n", info.Name, info.Import.Description)
		for _, f := range info.Import.Args {
			fmt.Fprintf(out, "  %-14s %s\n", f.Name, f.Description)
		}
	}
	if len(info.Env) > 0 {
		fmt.Fprintf(out, "\nEnvironment passed to the plugin: %s\n", strings.Join(info.Env, ", "))
	}
}

func (a *app) runPluginCommand(ctx context.Context, name, command string, args []string) error {
	reg, err := a.plugins()
	if err != nil {
		return err
	}
	p, err := reg.Get(name)
	if err != nil {
		return err
	}
	cmdr, ok := p.(hopplugin.Commander)
	if !ok || !slices.ContainsFunc(p.Info().Commands, func(c hopplugin.CommandInfo) bool { return c.Name == command }) {
		return fmt.Errorf("the %s plugin has no command %q", name, command)
	}
	err = cmdr.Command(ctx, command, args, hopplugin.IO{In: a.streams.In, Out: a.streams.Out, Err: a.streams.Err})

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return &action.ExitError{Code: exitErr.ExitCode()}
	}
	return err
}

func (a *app) addPluginCommands(root *cobra.Command) {
	reg, err := a.plugins()
	if err != nil {
		return
	}
	taken := map[string]bool{}
	for _, c := range root.Commands() {
		taken[c.Name()] = true
		for _, al := range c.Aliases {
			taken[al] = true
		}
	}
	for _, info := range reg.All() {
		for _, ci := range info.Commands {
			if taken[ci.Name] {
				continue
			}
			taken[ci.Name] = true
			pluginName, command := info.Name, ci.Name
			root.AddCommand(&cobra.Command{
				Use:                command + " [args...]",
				Short:              ci.Description + " (plugin " + pluginName + ")",
				DisableFlagParsing: true,
				RunE: func(cmd *cobra.Command, args []string) error {
					return a.runPluginCommand(cmd.Context(), pluginName, command, args)
				},
			})
		}
	}
}
