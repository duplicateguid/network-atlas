package basecli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// Shell names accepted by the completion command.
const (
	shellBash = "bash"
	shellZsh  = "zsh"
	shellFish = "fish"
)

const completionLongTemplate = `Generate shell completion scripts for %[1]s.

To load completions:

Bash:
  $ source <(%[1]s completion bash)
  # To load completions for every session:
  $ %[1]s completion bash > ~/.config/%[1]s.completion
  $ echo '[ -f ~/.config/%[1]s.completion ] && source ~/.config/%[1]s.completion' >> ~/.bashrc

Zsh:
  $ %[1]s completion zsh > "${fpath[1]}/_%[1]s"
  # You may need to restart your shell or run: compinit

Fish:
  $ %[1]s completion fish | source
  # To load completions for every session:
  $ %[1]s completion fish > ~/.config/fish/completions/%[1]s.fish
`

// newCompletionCmd returns the completion command for root. It writes to the
// command's own output stream so the script can be captured in tests and pipes
// alike.
func newCompletionCmd(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:                   CommandCompletion + " [" + shellBash + "|" + shellZsh + "|" + shellFish + "]",
		Short:                 "Generate shell completion scripts",
		Long:                  fmt.Sprintf(completionLongTemplate, root.Name()),
		DisableFlagsInUseLine: true,
		ValidArgs:             []string{shellBash, shellZsh, shellFish},
		Args:                  cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			switch args[0] {
			case shellBash:
				return root.GenBashCompletionV2(out, true)
			case shellZsh:
				return root.GenZshCompletion(out)
			case shellFish:
				return root.GenFishCompletion(out, true)
			default:
				return fmt.Errorf("unsupported shell: %s", args[0])
			}
		},
	}
}
