package main

import (
	"testing"
)

func TestCompletionCmdRequiresOneArg(t *testing.T) {
	root := newRootCmd()
	root.SilenceErrors = true
	root.SilenceUsage = true
	root.SetArgs([]string{"completion"})

	if err := root.Execute(); err == nil {
		t.Error("expected error when no args provided")
	}
}

func TestCompletionCmdRejectsInvalidShell(t *testing.T) {
	root := newRootCmd()
	root.SilenceErrors = true
	root.SilenceUsage = true
	root.SetArgs([]string{"completion", "invalid"})

	if err := root.Execute(); err == nil {
		t.Error("expected error for invalid shell")
	}
}

func TestCompletionCmdBash(t *testing.T) {
	root := newRootCmd()
	root.SetArgs([]string{"completion", "bash"})

	if err := root.Execute(); err != nil {
		t.Fatalf("completion bash error = %v", err)
	}
}

func TestCompletionCmdZsh(t *testing.T) {
	root := newRootCmd()
	root.SetArgs([]string{"completion", "zsh"})

	if err := root.Execute(); err != nil {
		t.Fatalf("completion zsh error = %v", err)
	}
}

func TestCompletionCmdFish(t *testing.T) {
	root := newRootCmd()
	root.SetArgs([]string{"completion", "fish"})

	if err := root.Execute(); err != nil {
		t.Fatalf("completion fish error = %v", err)
	}
}

func TestCompletionCmdPowershell(t *testing.T) {
	root := newRootCmd()
	root.SetArgs([]string{"completion", "powershell"})

	if err := root.Execute(); err != nil {
		t.Fatalf("completion powershell error = %v", err)
	}
}
