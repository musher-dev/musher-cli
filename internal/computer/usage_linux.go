package computer

import (
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// system reads the processors and the memory. Where a control group sets the limit, what
// is in use is that group's, so that a container never reads as its whole host.
func (m *Meter) system() (processorTime, Amount) {
	limit, known := limitsUnder(m.root, runtime.NumCPU())
	if !known {
		return processorTime{}, Amount{}
	}

	return m.processorTime(limit), memoryUsage(m.root, limit)
}

func (m *Meter) processorTime(limit limits) processorTime {
	read := processorTime{vcpus: limit.vcpus}

	if limit.processorGroup != "" {
		micros, found := fieldOf(readText(m.root, filepath.Join(limit.processorGroup, "cpu.stat")), "usage_usec")
		if found {
			read.counter, read.used = limit.processorGroup, float64(micros)
			read.available = float64(time.Since(m.started).Microseconds()) * limit.vcpus
		}

		return read
	}

	used, all, processors := machineTime(readText(m.root, "proc/stat"))
	// Where a program may use only some of the machine's processors, the machine's
	// counter says nothing of those.
	if processors == runtime.NumCPU() {
		read.counter, read.used, read.available = "proc/stat", used, all
	}

	return read
}

// machineTime reads /proc/stat: the time all processors have worked, all of their time,
// and how many there are.
func machineTime(stat string) (used, all float64, processors int) {
	const (
		idle    = 3 // and the next is waiting for a disk, when a processor is idle too
		counted = 8 // what comes after these is in them already
	)

	for line := range strings.Lines(stat) {
		fields := strings.Fields(line)
		if len(fields) <= counted || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}

		if fields[0] != "cpu" {
			processors++

			continue
		}

		for place, field := range fields[1 : counted+1] {
			ticks := float64(positive(field))
			all += ticks

			if place != idle && place != idle+1 {
				used += ticks
			}
		}
	}

	return used, all, processors
}

// memoryUsage is what is in use of the limit. Files that are kept in memory only
// because there was room are not counted, by the kernel's own account of them.
func memoryUsage(root string, limit limits) Amount {
	if limit.memory == 0 {
		return Amount{}
	}

	total := Amount{Total: &limit.memory}

	if limit.memoryGroup == "" {
		left, found := fieldOf(readText(root, "proc/meminfo"), "MemAvailable:")
		if !found {
			return total
		}

		return amountOf(limit.memory, limit.memory-min(left*kibibyte, limit.memory))
	}

	current := positive(strings.TrimSpace(readText(root, filepath.Join(limit.memoryGroup, "memory.current"))))
	files, found := fieldOf(readText(root, filepath.Join(limit.memoryGroup, "memory.stat")), "inactive_file")

	if current == 0 || !found {
		return total
	}

	return amountOf(limit.memory, current-min(files, current))
}
