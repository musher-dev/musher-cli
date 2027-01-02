package agenthealth

import (
	"runtime"
	"testing"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

const gib = 1 << 30

func TestMachine(t *testing.T) {
	t.Parallel()

	roomy := volume{size: 100 * gib, free: 50 * gib, files: 1000, freeFiles: 500}

	for name, test := range map[string]struct {
		volumes []volume // a zero one cannot be read
		low     bool
		err     error
		want    Reading
	}{
		"all is well":                   {volumes: []volume{roomy}, want: good},
		"one that counts no files":      {volumes: []volume{{size: 100 * gib, free: 50 * gib}}, want: good},
		"a disk is full":                {volumes: []volume{roomy, {size: 100 * gib, free: 4 * gib}}, want: bad(healthreport.ReasonDiskLow)},
		"a big disk with 100 GiB left":  {volumes: []volume{{size: 4096 * gib, free: 100 * gib}}, want: good},
		"no more files fit":             {volumes: []volume{{size: 100 * gib, free: 50 * gib, files: 1000, freeFiles: 9}}, want: bad(healthreport.ReasonDiskLow)},
		"memory is short":               {volumes: []volume{roomy}, low: true, want: bad(healthreport.ReasonMemoryLow)},
		"memory cannot be read":         {volumes: []volume{roomy}, err: errUnreadable, want: unknown},
		"a full disk says enough":       {volumes: []volume{{size: 100 * gib}}, err: errUnreadable, want: bad(healthreport.ReasonDiskLow)},
		"no disk can be read":           {volumes: []volume{{}}, want: unknown},
		"one disk of two can be read":   {volumes: []volume{{}, roomy}, want: good},
		"short memory without the disk": {volumes: []volume{{}}, low: true, want: bad(healthreport.ReasonMemoryLow)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			next := 0
			from := &machine{
				places: make([]string, len(test.volumes)),
				readVolume: func(string) (volume, error) {
					next++
					if test.volumes[next-1] == (volume{}) {
						return volume{}, errUnreadable
					}

					return test.volumes[next-1], nil
				},
				memoryIsLow: func() (bool, error) { return test.low, test.err },
			}

			if got := from.read(); got != test.want {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

// TestThisMachine reads the real one, so that a system whose numbers are not where
// they are looked for is noticed.
func TestThisMachine(t *testing.T) {
	t.Parallel()

	found, volumeErr := readVolume(t.TempDir())
	_, memoryErr := memoryIsLow()

	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		if got := newMachine(placesInUse()).read(); got != unknown {
			t.Errorf("got %+v, want unknown", got)
		}

		return
	}

	if volumeErr != nil || memoryErr != nil {
		t.Errorf("errors = %v, %v", volumeErr, memoryErr)
	}

	if found.size == 0 || found.free > found.size || found.freeFiles > found.files {
		t.Errorf("volume = %+v", found)
	}
}
