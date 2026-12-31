package computer

import (
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/safeio"
)

// readUnder reads the system's files below root, which a test sets.
func readUnder(root, work string) *Computer {
	found := &Computer{CPUArchitecture: architectures[runtime.GOARCH], OS: systemOf(readText(root, "etc/os-release"))}

	// Docker and Podman each leave a file in the containers they run. Without one, what
	// this is cannot be told: another kind of container looks like a machine.
	if exists(filepath.Join(root, ".dockerenv")) || exists(filepath.Join(root, "run", ".containerenv")) {
		found.Isolation = Container
		// The Dev Container CLI, which editors use too, leaves this in each it sets up.
		found.DevContainer = exists(filepath.Join(root, "var", "devcontainer", ".patchEtcEnvironmentMarker"))
	}

	if limit, known := limitsUnder(root, runtime.NumCPU()); known {
		found.VCPUs, found.MemoryMiB = limit.vcpus, limit.memory/mebibyte
	}

	found.DiskGiB = diskSize(work) / gibibyte

	return found
}

func readText(root, name string) string {
	raw, err := safeio.ReadFile(filepath.Join(root, name))
	if err != nil {
		return ""
	}

	return string(raw)
}

// limits are the processors and the memory that a program here may use: what the
// machine has, or less where a control group here or above says so.
type limits struct {
	vcpus  float64
	memory uint64 // in bytes, 0 when it is not known
	// The folders of the groups that set them, "" where the machine does.
	processorGroup, memoryGroup string
}

// limitsUnder reads the limits. Without control groups of version 2 none can be read,
// and then what a program may use is not known.
func limitsUnder(root string, processors int) (found limits, known bool) {
	const groups = "sys/fs/cgroup"

	if !exists(filepath.Join(root, groups, "cgroup.controllers")) {
		return limits{}, false
	}

	machine, _ := fieldOf(readText(root, "proc/meminfo"), "MemTotal:")
	found = limits{vcpus: float64(processors), memory: machine * kibibyte}

	for _, name := range groupsAbove(readText(root, "proc/self/cgroup")) {
		group := filepath.Join(groups, name)

		quota, period, _ := strings.Cut(strings.TrimSpace(readText(root, filepath.Join(group, "cpu.max"))), " ")
		if allowed, each := positive(quota), positive(period); allowed > 0 && each > 0 {
			if vcpus := float64(allowed) / float64(each); vcpus < found.vcpus {
				found.vcpus, found.processorGroup = vcpus, group
			}
		}

		if most := positive(strings.TrimSpace(readText(root, filepath.Join(group, "memory.max")))); most > 0 && most < found.memory {
			found.memory, found.memoryGroup = most, group
		}
	}

	return found, true
}

// groupsAbove are a process's own control group and each one above it.
func groupsAbove(membership string) []string {
	own := "/"

	for line := range strings.Lines(membership) {
		if group, found := strings.CutPrefix(strings.TrimSpace(line), "0::"); found {
			own = filepath.Clean("/" + group)
		}
	}

	groups := []string{own}
	for own != "/" {
		own = filepath.Dir(own)
		groups = append(groups, own)
	}

	return groups
}

// fieldOf is the number after a name in one of the kernel's lists of them.
func fieldOf(list, name string) (number uint64, found bool) {
	for line := range strings.Lines(list) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == name {
			number, err := strconv.ParseUint(fields[1], 10, 63)

			return number, err == nil
		}
	}

	return 0, false
}

// positive is a whole number, or 0 for "max" and for anything else.
func positive(text string) uint64 {
	number, err := strconv.ParseUint(text, 10, 63)
	if err != nil {
		return 0
	}

	return number
}
