package computer

import (
	"encoding/binary"
	"runtime"
	"syscall"
)

// readUnder asks the kernel. macOS runs no containers and sets no limit on a program,
// so what the machine has is what a program here may use.
func readUnder(_, work string) *Computer {
	version, _ := syscall.Sysctl("kern.osproductversion") //nolint:errcheck // "" is left out

	return &Computer{
		Isolation:       isolation(),
		OS:              &OperatingSystem{Family: familyMacOS, Name: "macOS", Version: known(version, longestVersion)},
		CPUArchitecture: architecture(),
		VCPUs:           float64(runtime.NumCPU()),
		MemoryMiB:       memorySize() / mebibyte,
		DiskGiB:         diskSize(work) / gibibyte,
	}
}

func isolation() Isolation {
	switch isGuest, err := syscall.SysctlUint32("kern.hv_vmm_present"); {
	case err != nil:
		return ""
	case isGuest == 1:
		return VirtualMachine
	default:
		return NoIsolation
	}
}

// architecture is the processor's, also when this program is one for Intel that
// Rosetta translates.
func architecture() string {
	if translated, err := syscall.SysctlUint32("sysctl.proc_translated"); err == nil && translated == 1 {
		return architectures["arm64"]
	}

	return architectures[runtime.GOARCH]
}

// memorySize reads a number of 8 bytes. Sysctl is for texts, and takes away one zero
// byte at the end.
func memorySize() uint64 {
	const size = 8

	raw, err := syscall.Sysctl("hw.memsize")
	if err != nil || len(raw) > size {
		return 0
	}

	var number [size]byte

	copy(number[:], raw)

	return binary.LittleEndian.Uint64(number[:])
}
