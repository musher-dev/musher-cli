package computer_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/computer"
)

const (
	groups    = "sys/fs/cgroup/"
	mebibyte  = 1 << 20
	available = "MemTotal: 16384000 kB\nMemFree: 1 kB\nMemAvailable: 6144000 kB\n"
)

// machineStat is /proc/stat of a machine with as many processors as this one.
func machineStat(busy, idle int) string {
	line := fmt.Sprintf(" %d 0 0 %d 0 0 0 0 99 99\n", busy, idle)

	var stat strings.Builder

	stat.WriteString("cpu" + line)

	for processor := range runtime.NumCPU() {
		fmt.Fprintf(&stat, "cpu%d%s", processor, line)
	}

	return stat.String() + "intr 1 2 3 4 5 6 7 8 9\nctxt 5\n"
}

func rewrite(t *testing.T, root, name, content string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func wantShare(t *testing.T, when string, got *float64, want float64) {
	t.Helper()

	if got == nil {
		t.Errorf("%s: no share, want %v", when, want)
	} else if *got != want {
		t.Errorf("%s: share = %v, want %v", when, *got, want)
	}
}

func TestMemoryInUse(t *testing.T) {
	t.Parallel()

	none := map[string]string{"proc/meminfo": available, "proc/self/cgroup": "0::/\n", groups + "cgroup.controllers": "memory\n"}
	with := func(more map[string]string) map[string]string {
		files := maps.Clone(none)
		maps.Copy(files, more)

		return files
	}

	const unread = 0

	for name, test := range map[string]struct {
		files       map[string]string
		total, used uint64 // in MiB
	}{
		"the machine's": {none, 16000, 10000},
		"a container's, not its host's": {with(map[string]string{
			groups + "memory.max": "1073741824\n", groups + "memory.current": "734003200\n",
			groups + "memory.stat": "anon 1\ninactive_file 209715200\nactive_file 7\n",
		}), 1024, 500},
		"the group's above that sets the limit": {with(map[string]string{
			"proc/self/cgroup":          "0::/slice/unit\n",
			groups + "slice/memory.max": "1073741824\n", groups + "slice/memory.current": "838860800\n",
			groups + "slice/memory.stat": "inactive_file 0\n", groups + "slice/unit/memory.max": "max\n",
			groups + "slice/unit/memory.current": "1048576\n", groups + "slice/unit/memory.stat": "inactive_file 0\n",
		}), 1024, 800},
		"above a limit that was lowered": {with(map[string]string{
			groups + "memory.max": "1073741824\n", groups + "memory.current": "2147483648\n", groups + "memory.stat": "inactive_file 0\n",
		}), 1024, 2048},
		"a group that does not say":      {with(map[string]string{groups + "memory.max": "1073741824\n"}), 1024, unread},
		"a machine that does not say":    {with(map[string]string{"proc/meminfo": "MemTotal: 16384000 kB\n"}), 16000, unread},
		"no control groups of version 2": {map[string]string{"proc/meminfo": available}, unread, unread},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := computer.NewMeterUnder(machineWith(t, test.files), t.TempDir()).Read().Memory

			for what, pair := range map[string]struct {
				got  *uint64
				want uint64
			}{"total": {got.Total, test.total}, "used": {got.Used, test.used}} {
				if pair.got == nil && pair.want != unread || pair.got != nil && *pair.got != pair.want*mebibyte {
					t.Errorf("%s = %v, want %d MiB", what, pair.got, pair.want)
				}
			}
		})
	}
}

func TestProcessorsInUse(t *testing.T) {
	t.Parallel()

	t.Run("the machine's", func(t *testing.T) {
		t.Parallel()

		root := machineWith(t, map[string]string{groups + "cgroup.controllers": "cpu\n", "proc/stat": machineStat(100, 900)})
		meter := computer.NewMeterUnder(root, t.TempDir())

		if got := meter.Read(); got.CPUUsedPercent != nil || *got.VCPUs != float64(runtime.NumCPU()) {
			t.Errorf("first = %+v", got)
		}

		rewrite(t, root, "proc/stat", machineStat(130, 970))
		wantShare(t, "30 of 100 ticks", meter.Read().CPUUsedPercent, 30)

		if got := meter.Read().CPUUsedPercent; got != nil {
			t.Errorf("no time went by, and the share is %v", *got)
		}

		rewrite(t, root, "proc/stat", machineStat(1, 9))

		if got := meter.Read().CPUUsedPercent; got != nil {
			t.Errorf("the counter began again, and the share is %v", *got)
		}

		// A machine with more processors than this program may use.
		rewrite(t, root, "proc/stat", machineStat(20, 90)+"cpu999 1 0 0 1 0 0 0 0 0 0\n")

		if got := meter.Read(); got.CPUUsedPercent != nil || got.VCPUs == nil {
			t.Errorf("with processors that are not its own: %+v", got)
		}
	})

	t.Run("a container's, not its host's", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			root := machineWith(t, map[string]string{
				groups + "cgroup.controllers": "cpu\n", "proc/self/cgroup": "0::/\n", "proc/stat": machineStat(100, 0),
				groups + "cpu.max": "50000 100000\n", groups + "cpu.stat": "usage_usec 7000000\nuser_usec 1\n",
			})
			meter := computer.NewMeterUnder(root, t.TempDir())

			if got := meter.Read(); got.CPUUsedPercent != nil || *got.VCPUs != 0.5 {
				t.Errorf("first = %+v", got)
			}

			after := func(limit, usage string) *float64 {
				time.Sleep(time.Minute)
				rewrite(t, root, groups+"cpu.max", limit)
				rewrite(t, root, groups+"cpu.stat", "usage_usec "+usage+"\n")

				return meter.Read().CPUUsedPercent
			}

			// Half a processor has 30 seconds in a minute.
			wantShare(t, "15 of 30 seconds", after("50000 100000\n", "22000000"), 50)
			wantShare(t, "a burst above the limit", after("50000 100000\n", "82000000"), 100)

			if got := after("25000 100000\n", "83000000"); got != nil {
				t.Errorf("under another limit the share is %v", *got)
			}

			wantShare(t, "again under the same limit", after("25000 100000\n", "86000000"), 20)
		})
	})

	t.Run("where nothing can be read", func(t *testing.T) {
		t.Parallel()

		got := computer.NewMeterUnder(machineWith(t, nil), filepath.Join(t.TempDir(), "gone")).Read()
		if got != (computer.Usage{}) {
			t.Errorf("got %+v", got)
		}
	})
}
