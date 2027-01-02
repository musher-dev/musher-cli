package agenthealth

import (
	"errors"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// The machine is low on something when less than a twentieth of it is left. A big
// disk has plenty at that point, so there it also takes less than lowDisk.
const (
	lowShare = 20
	lowDisk  = 5 << 30
)

// errUnreadable says that this system has no way to read something that musher
// knows.
var errUnreadable = errors.New("not readable on this system")

// volume is what a file system has and what is left of it for this user. One that
// does not count its files has none.
type volume struct {
	size, free       uint64
	files, freeFiles uint64
}

func (v volume) isLow() bool {
	return (isLowShare(v.free, v.size) && v.free < lowDisk) || isLowShare(v.freeFiles, v.files)
}

func isLowShare(left, all uint64) bool { return left < all/lowShare }

// machine reads whether what the agent runs on has room left.
type machine struct {
	places     []string
	readVolume func(place string) (volume, error)
	// memoryIsLow reports whether memory is nearly used up.
	memoryIsLow func() (bool, error)
}

func newMachine(places []string) *machine {
	return &machine{places: places, readVolume: readVolume, memoryIsLow: memoryIsLow}
}

// read finds the first thing that is low. All is well only when both a disk and the
// memory could be read.
func (m *machine) read() Reading {
	disks := 0

	for _, place := range m.places {
		found, err := m.readVolume(place)
		if err != nil {
			continue
		}

		if found.isLow() {
			return bad(healthreport.ReasonDiskLow)
		}

		disks++
	}

	low, err := m.memoryIsLow()

	switch {
	case err != nil:
		return unknown
	case low:
		return bad(healthreport.ReasonMemoryLow)
	case disks == 0:
		return unknown
	default:
		return good
	}
}
