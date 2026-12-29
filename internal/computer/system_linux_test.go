package computer_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/musher-dev/musher-cli/internal/computer"
)

const (
	ubuntu  = "PRETTY_NAME=\"Ubuntu 24.04.2 LTS\"\nNAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\n"
	meminfo = "MemTotal:       16384000 kB\nMemFree:         1024000 kB\n"
)

// machineWith is the root of a system that holds only the files given.
func machineWith(t *testing.T, files map[string]string) string {
	t.Helper()

	root := t.TempDir()

	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func TestIsolation(t *testing.T) {
	t.Parallel()

	const setUp = "var/devcontainer/.patchEtcEnvironmentMarker"

	for name, want := range map[string]struct {
		files        map[string]string
		isolation    computer.Isolation
		devContainer bool
	}{
		"Docker":          {map[string]string{".dockerenv": ""}, computer.Container, false},
		"Podman":          {map[string]string{"run/.containerenv": ""}, computer.Container, false},
		"a dev container": {map[string]string{".dockerenv": "", setUp: ""}, computer.Container, true},
		// It could be a machine, a virtual one or another kind of container.
		"nothing tells":         {nil, "", false},
		"only the CLI's marker": {map[string]string{setUp: ""}, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			found := computer.ReadUnder(machineWith(t, want.files), t.TempDir())
			if found.Isolation != want.isolation || found.DevContainer != want.devContainer {
				t.Errorf("isolation %q, dev container %v; want %q, %v", found.Isolation, found.DevContainer, want.isolation, want.devContainer)
			}
		})
	}
}

func TestLinuxSystem(t *testing.T) {
	t.Parallel()

	found := computer.ReadUnder(machineWith(t, map[string]string{"etc/os-release": ubuntu}), t.TempDir())
	if want := (computer.OperatingSystem{Family: "LINUX", Name: "Ubuntu", Version: "24.04"}); *found.OS != want {
		t.Errorf("os = %+v, want %+v", *found.OS, want)
	}

	if found.DiskGiB == 0 {
		t.Error("the disk under the working folder has no size")
	}

	found = computer.ReadUnder(machineWith(t, nil), filepath.Join(t.TempDir(), "gone"))
	if want := (computer.OperatingSystem{Family: "LINUX"}); *found.OS != want || found.DiskGiB != 0 {
		t.Errorf("with nothing to read: %+v and %d GiB", *found.OS, found.DiskGiB)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()

	const (
		groups = "sys/fs/cgroup/"
		all    = 16000 // MiB, what meminfo says
	)

	processors := float64(runtime.NumCPU())

	for name, want := range map[string]struct {
		files  map[string]string
		vcpus  float64
		memory uint64
	}{
		"no limit": {map[string]string{
			"proc/self/cgroup": "0::/\n", groups + "cpu.max": "max 100000\n", groups + "memory.max": "max\n",
		}, processors, all},
		"a limit of its own": {map[string]string{
			"proc/self/cgroup": "0::/\n", groups + "cpu.max": "50000 100000\n", groups + "memory.max": "1073741824\n",
		}, 0.5, 1024},
		"a limit of a group above": {map[string]string{
			"proc/self/cgroup": "0::/slice/unit\n", groups + "slice/cpu.max": "25000 100000\n",
			groups + "slice/memory.max": "536870912\n", groups + "slice/unit/memory.max": "max\n",
		}, 0.25, 512},
		"a limit above what there is": {map[string]string{
			"proc/self/cgroup": "0::/\n", groups + "cpu.max": "99900000 100000\n", groups + "memory.max": "9000000000000\n",
		}, processors, all},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			want.files["proc/meminfo"] = meminfo
			want.files[groups+"cgroup.controllers"] = "cpu memory\n"

			found := computer.ReadUnder(machineWith(t, want.files), t.TempDir())
			if found.VCPUs != want.vcpus || found.MemoryMiB != want.memory {
				t.Errorf("%v vCPUs and %d MiB, want %v and %d", found.VCPUs, found.MemoryMiB, want.vcpus, want.memory)
			}
		})
	}
}

// Without control groups of version 2 a limit could be there and not be seen, so what
// the machine has would be a guess.
func TestUnreadableLimitsAreLeftOut(t *testing.T) {
	t.Parallel()

	found := computer.ReadUnder(machineWith(t, map[string]string{"proc/meminfo": meminfo}), t.TempDir())
	if found.VCPUs != 0 || found.MemoryMiB != 0 {
		t.Errorf("%v vCPUs and %d MiB, want neither", found.VCPUs, found.MemoryMiB)
	}
}
