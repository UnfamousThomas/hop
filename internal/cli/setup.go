package cli

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/UnfamousThomas/hop/internal/plugin"
	"github.com/UnfamousThomas/hop/internal/shell"
)

func (a *app) setupCommand() *cobra.Command {
	var shellName, file string
	var plugins []string
	var uninstall, dry, noPlugins bool
	c := &cobra.Command{
		Use:   "setup",
		Short: "Add the shell integration to your shell startup file, and pick plugins",
		Long: "Adds a marked block to ~/.bashrc, ~/.zshrc or your PowerShell profile that loads\n" +
			"hop's shell function and completion, so `hop <words>` can switch kubectl contexts\n" +
			"in the current shell. Running it again updates the block; --uninstall removes it.\n\n" +
			"Then it offers the first-party plugins (kube, ssh, docker) that are not installed\n" +
			"yet; --plugins kube,ssh installs them without asking, --no-plugins skips the step.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			sh := shellName
			if sh == "" {
				sh = shell.DetectLogin(a.getenv)
			}
			path := file
			if path == "" {
				home, err := os.UserHomeDir()
				if err != nil {
					return err
				}
				if path, err = shell.RCFile(sh, home); err != nil {
					return err
				}
			} else if !shell.Valid(sh) {
				return fmt.Errorf("unsupported shell %q (want bash, zsh or pwsh)", sh)
			}

			switch {
			case dry:
				fmt.Fprintf(a.streams.Out, "# would update %s\n%s", path, shell.Block(sh))
				return nil
			case uninstall:
				changed, err := shell.Uninstall(path)
				if err != nil {
					return err
				}
				if changed {
					fmt.Fprintln(a.streams.Err, "removed the hop block from", path)
				} else {
					fmt.Fprintln(a.streams.Err, "nothing to remove in", path)
				}
				return nil
			}

			changed, err := shell.Install(path, shell.Block(sh))
			if err != nil {
				return err
			}
			switch {
			case !changed:
				fmt.Fprintln(a.streams.Err, a.errSt.ok.Render("already set up in "+path))
				if a.getenv("HOP_EVAL_FILE") == "" {

					fmt.Fprintln(a.streams.Err, "but this shell has not loaded it. Run:", a.errSt.bold.Render(reloadHint(sh, path)), "(or open a new terminal)")
				}
			default:
				fmt.Fprintln(a.streams.Err, a.errSt.ok.Render("added the hop integration to "+path))
				fmt.Fprintln(a.streams.Err, "restart your shell, or run:", a.errSt.bold.Render(reloadHint(sh, path)))
			}
			if noPlugins {
				return nil
			}
			return a.setupPlugins(cmd.Context(), plugins)
		},
	}
	f := c.Flags()
	f.StringVar(&shellName, "shell", "", "bash, zsh or pwsh (default: detected from $SHELL)")
	f.StringVar(&file, "file", "", "startup file to edit (default: ~/.bashrc, ~/.zshrc or the PowerShell profile)")
	f.BoolVar(&uninstall, "uninstall", false, "remove the integration")
	f.BoolVarP(&dry, "dry-run", "n", false, "print what would be added")
	f.StringSliceVar(&plugins, "plugins", nil, "install these plugins without asking (kube,ssh,docker)")
	f.BoolVar(&noPlugins, "no-plugins", false, "do not offer to install plugins")
	_ = c.RegisterFlagCompletionFunc("shell", cobra.FixedCompletions(
		[]string{shell.Bash, shell.Zsh, shell.Pwsh}, cobra.ShellCompDirectiveNoFileComp))
	return c
}

func (a *app) setupPlugins(ctx context.Context, names []string) error {
	reg, err := a.plugins()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		installed := reg.Installed()
		var offered []plugin.Official
		for _, o := range plugin.Officials {
			if !slices.Contains(installed, o.Name) {
				offered = append(offered, o)
			}
		}
		if len(offered) == 0 {
			fmt.Fprintln(a.streams.Err, "all first-party plugins are installed ("+officialNames()+")")
			return nil
		}
		if !a.interactive() {
			fmt.Fprintln(a.streams.Err, "plugins add the kinds of targets hop can reach:", a.errSt.bold.Render("hop plugin install "+strings.Join(a.missingOfficials(reg, false), " ")))
			return nil
		}
		fmt.Fprintln(a.streams.Err, "\nPlugins add the kinds of targets hop can reach (they are built with Go).")
		for _, o := range offered {
			if a.ask(fmt.Sprintf("Install the %s plugin? %s.", a.errSt.bold.Render(o.Name), o.Description), o.Recommended) {
				names = append(names, o.Name)
			}
		}
		if len(names) == 0 {
			return nil
		}
	}
	return a.installPlugins(ctx, names, true)
}

func reloadHint(sh, path string) string {
	if sh == shell.Pwsh {
		return ". " + path
	}
	return "source " + path
}
