//go:build !windows

package update

// inUse is for Windows: elsewhere a file is renamed whoever has it open.
func inUse(error) bool { return false }
