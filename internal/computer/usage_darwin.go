package computer

import (
	"runtime"
	"syscall"
)

// system reads the processors and the memory. macOS counts processor time only for a
// program that links its C library, which this one does not, so the share in use is not
// known.
func (*Meter) system() (processorTime, Amount) {
	return processorTime{vcpus: float64(runtime.NumCPU())}, memoryUsage()
}

// memoryUsage is what Activity Monitor calls memory used: all but what is free, and
// the files and purgeable pages that are kept only because there is room.
func memoryUsage() Amount {
	total := memorySize()
	if total == 0 {
		return Amount{}
	}

	size, err := syscall.SysctlUint32("vm.pagesize")
	if err != nil {
		return Amount{Total: &total}
	}

	var room uint64

	for _, name := range []string{"vm.page_free_count", "vm.page_pageable_external_count", "vm.page_purgeable_count"} {
		pages, err := syscall.SysctlUint32(name)
		if err != nil {
			return Amount{Total: &total}
		}

		room += uint64(pages) * uint64(size)
	}

	return amountOf(total, total-min(room, total))
}
