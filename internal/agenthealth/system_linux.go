package agenthealth

import (
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/safeio"
)

func memoryIsLow() (bool, error) {
	info, err := safeio.ReadFile("/proc/meminfo")
	if err != nil {
		return false, err //nolint:wrapcheck // it says what failed
	}

	return isLowMemory(string(info))
}

// isLowMemory reads /proc/meminfo. MemAvailable is the kernel's own estimate of what
// programs can still take without swapping.
func isLowMemory(info string) (bool, error) {
	kibibytes := map[string]uint64{}

	for line := range strings.Lines(info) {
		name, rest, _ := strings.Cut(line, ":")
		if fields := strings.Fields(rest); len(fields) > 0 {
			if count, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				kibibytes[name] = count
			}
		}
	}

	all, hasAll := kibibytes["MemTotal"]
	left, hasLeft := kibibytes["MemAvailable"]

	if !hasAll || !hasLeft {
		return false, errUnreadable
	}

	return isLowShare(left, all), nil
}
