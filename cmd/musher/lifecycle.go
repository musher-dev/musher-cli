package main

import "github.com/spf13/cobra"

// loadsConfig reports whether the root's hooks load the config file, the profile
// and the stored credential. Runner mode reads only the guest's environment, and a
// server for an agent only its flags.
func loadsConfig(cmd *cobra.Command) bool { return !isRunnerMode(cmd) && !isAgentServer(cmd) }

// startsUpdater reports whether the root's hooks look for a new version in the
// background. Checking documents and looking at a worklist are local work, and
// nobody watches the health reporter.
func startsUpdater(cmd *cobra.Command) bool {
	return loadsConfig(cmd) && !isRootCommand(cmd, cmdNameValidate) && !isUnder(cmd, cmdNameWork) && !isAgentReporter(cmd)
}

// warnsAsRoot reports whether a person who runs it as root is warned.
func warnsAsRoot(cmd *cobra.Command) bool { return !isRootCommand(cmd, cmdNameUpdate) }
