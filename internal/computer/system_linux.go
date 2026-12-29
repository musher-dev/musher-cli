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

	found.VCPUs, found.MemoryMiB = limits(root, runtime.NumCPU())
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
// machine has, or less where a control group here or above says so. Without control
// groups of version 2 no limit can be read, and then neither is known.
func limits(root string, processors int) (vcpus float64, mebibytes uint64) {
	const groups = "sys/fs/cgroup"

	if !exists(filepath.Join(root, groups, "cgroup.controllers")) {
		return 0, 0
	}

	vcpus, bytes := float64(processors), totalMemory(readText(root, "proc/meminfo"))

	for _, group := range groupsAbove(readText(root, "proc/self/cgroup")) {
		quota, period, _ := strings.Cut(strings.TrimSpace(readText(root, filepath.Join(groups, group, "cpu.max"))), " ")
		if allowed, each := positive(quota), positive(period); allowed > 0 && each > 0 {
			vcpus = min(vcpus, float64(allowed)/float64(each))
		}

		if most := positive(strings.TrimSpace(readText(root, filepath.Join(groups, group, "memory.max")))); most > 0 && bytes > 0 {
			bytes = min(bytes, most)
		}
	}

	return vcpus, bytes / mebibyte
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

// totalMemory reads /proc/meminfo, in bytes.
func totalMemory(info string) uint64 {
	for line := range strings.Lines(info) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "MemTotal:" {
			return positive(fields[1]) * 1024
		}
	}

	return 0
}

// positive is a whole number, or 0 for "max" and for anything else.
func positive(text string) uint64 {
	number, err := strconv.ParseUint(text, 10, 63)
	if err != nil {
		return 0
	}

	return number
}
