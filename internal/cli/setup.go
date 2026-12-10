package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/UnfamousThomas/hop/internal/shell"
)

func (a *app) setupCommand() *cobra.Command {
	var shellName, file string
	var uninstall, dry bool
	c := &cobra.Command{
		Use:   "setup",
		Short: "Add the shell integration to your shell startup file",
		Long: "Adds a marked block to ~/.bashrc, ~/.zshrc or your PowerShell profile that loads\n" +
			"hop's shell function and completion, so `hop <words>` can switch kubectl contexts\n" +
			"in the current shell. Running it again updates the block; --uninstall removes it.",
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
			if !changed {
				fmt.Fprintln(a.streams.Err, a.errSt.ok.Render("already set up in "+path))
				if a.getenv("HOP_EVAL_FILE") == "" {
					// hop ran without its wrapper function: this shell predates the setup.
					fmt.Fprintln(a.streams.Err, "but this shell has not loaded it. Run:", a.errSt.bold.Render(reloadHint(sh, path)), "(or open a new terminal)")
				}
				return nil
			}
			fmt.Fprintln(a.streams.Err, a.errSt.ok.Render("added the hop integration to "+path))
			fmt.Fprintln(a.streams.Err, "restart your shell, or run:", a.errSt.bold.Render(reloadHint(sh, path)))
			return nil
		},
	}
	f := c.Flags()
	f.StringVar(&shellName, "shell", "", "bash, zsh or pwsh (default: detected from $SHELL)")
	f.StringVar(&file, "file", "", "startup file to edit (default: ~/.bashrc, ~/.zshrc or the PowerShell profile)")
	f.BoolVar(&uninstall, "uninstall", false, "remove the integration")
	f.BoolVarP(&dry, "dry-run", "n", false, "print what would be added")
	_ = c.RegisterFlagCompletionFunc("shell", cobra.FixedCompletions(
		[]string{shell.Bash, shell.Zsh, shell.Pwsh}, cobra.ShellCompDirectiveNoFileComp))
	return c
}

func reloadHint(sh, path string) string {
	if sh == shell.Pwsh {
		return ". " + path
	}
	return "source " + path
}
