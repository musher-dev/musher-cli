package computer_test

import (
	"testing"

	"github.com/musher-dev/musher-cli/internal/computer"
)

func TestReadsThisComputer(t *testing.T) {
	t.Parallel()

	found := computer.Read(t.TempDir())

	if found.OS == nil || found.OS.Family == "" {
		t.Errorf("os = %+v, want a family on every system", found.OS)
	}

	if found.DevContainer && found.Isolation != computer.Container {
		t.Errorf("%+v is a dev container and no container", found)
	}
}
