package computer_test

import (
	"testing"

	"golang.org/x/sys/unix"

	"github.com/musher-dev/musher-cli/internal/computer"
)

func TestMacOSGivesEveryPageCount(t *testing.T) {
	t.Parallel()

	for _, name := range computer.RoomyPages {
		pages, known := computer.CountOf(name)
		if !known {
			raw, err := unix.SysctlRaw(name)
			t.Errorf("%s was not read: %d bytes, %v", name, len(raw), err)

			continue
		}

		t.Logf("%s is %d pages", name, pages)
	}
}
