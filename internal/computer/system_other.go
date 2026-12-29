//go:build !linux && !darwin

package computer

import "runtime"

// readUnder knows the family and the processor here, and nothing that takes a system
// call of its own.
func readUnder(_, _ string) *Computer {
	family := familyOther
	if runtime.GOOS == "windows" {
		family = familyWindows
	}

	return &Computer{OS: &OperatingSystem{Family: family}, CPUArchitecture: architectures[runtime.GOARCH]}
}
