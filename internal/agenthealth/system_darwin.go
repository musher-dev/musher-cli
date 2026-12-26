package agenthealth

import (
	"syscall"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// criticalPressure is the last of the kernel's levels of memory pressure: 1 normal,
// 2 warning, 4 critical.
const criticalPressure = 4

// memoryIsLow asks the kernel. How much memory is free says little on macOS, which
// keeps it full and compresses it.
func memoryIsLow() (bool, error) {
	level, err := syscall.SysctlUint32("kern.memorystatus_vm_pressure_level")
	if err != nil {
		return false, repoerrors.Errorf("read the memory pressure: %w", err)
	}

	return level >= criticalPressure, nil
}
