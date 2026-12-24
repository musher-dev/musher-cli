package main

import (
	"os"

	"github.com/spf13/cobra"
)

func newCompletionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "completion [bash|zsh|fish|powershell]",
		Short: "Generate shell completion scripts",
		Example: `  musher completion bash
  source <(musher completion bash)`,
		Long: `Generate shell completion scripts for Musher CLI.

To load completions:

Bash:
  $ source <(musher completion bash)

  # To load completions for each session, execute once:
  # Linux:
  $ musher completion bash > /etc/bash_completion.d/musher
  # macOS:
  $ musher completion bash > $(brew --prefix)/etc/bash_completion.d/musher

Zsh:
  # If shell completion is not already enabled in your environment,
  # you will need to enable it. You can execute the following once:
  $ echo "autoload -U compinit; compinit" >> ~/.zshrc

  # To load completions for each session, execute once:
  $ musher completion zsh > "${fpath[1]}/_musher"

  # You will need to start a new shell for this setup to take effect.

Fish:
  $ musher completion fish | source

  # To load completions for each session, execute once:
  $ musher completion fish > ~/.config/fish/completions/musher.fish

PowerShell:
  PS> musher completion powershell | Out-String | Invoke-Expression

  # To load completions for every new session, run:
  PS> musher completion powershell > musher.ps1
  # and source this file from your PowerShell profile.
`,
		DisableFlagsInUseLine: true,
		ValidArgs:             []string{"bash", "zsh", "fish", "powershell"},
		Args:                  cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		Annotations:           calls(),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch args[0] {
			case "bash":
				return cmd.Root().GenBashCompletion(os.Stdout)
			case "zsh":
				return cmd.Root().GenZshCompletion(os.Stdout)
			case "fish":
				return cmd.Root().GenFishCompletion(os.Stdout, true)
			case "powershell":
				return cmd.Root().GenPowerShellCompletionWithDesc(os.Stdout)
			}

			return nil
		},
	}

	return cmd
}
