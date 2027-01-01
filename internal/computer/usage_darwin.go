package computer

import (
	"encoding/binary"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// system reads the processors and the memory. macOS counts processor time only for a
// program that links its C library, which this one does not, so the share in use is not
// known.
func (*Meter) system() (processorTime, Amount) {
	return processorTime{vcpus: float64(runtime.NumCPU())}, memoryUsage()
}

// roomyPages are the kernel's counts of the pages that are free, and of those that are
// kept only because there is room: files and purgeable memory.
var roomyPages = []string{"vm.page_free_count", "vm.page_pageable_external_count", "vm.page_purgeable_count"}

// memoryUsage is what Activity Monitor calls memory used: all but the roomy pages.
func memoryUsage() Amount {
	total := memorySize()
	if total == 0 {
		return Amount{}
	}

	var room uint64

	for _, name := range roomyPages {
		pages, known := countOf(name)
		if !known {
			return Amount{Total: &total}
		}

		room += pages * uint64(os.Getpagesize())
	}

	return amountOf(total, total-min(room, total))
}

// countOf reads a number of the kernel's, which is 4 bytes long or 8, and reports whether
// it could.
func countOf(name string) (uint64, bool) {
	raw, err := unix.SysctlRaw(name)
	if err != nil {
		return 0, false
	}

	switch len(raw) {
	case 4:
		return uint64(binary.NativeEndian.Uint32(raw)), true
	case 8:
		return binary.NativeEndian.Uint64(raw), true
	default:
		return 0, false
	}
}
