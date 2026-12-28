package machine

import (
	"testing"

	"github.com/musher-dev/musher-cli/internal/update"
)

func TestEnsureUpdateWritableNoElevation(t *testing.T) {
	install := update.InstallContext{
		ExecPathKnown:  true,
		NeedsElevation: false,
		ExecPath:       "/usr/local/bin/musher",
	}

	reexeced, err := ensureUpdateWritable(install)
	if err != nil {
		t.Fatalf("ensureUpdateWritable error = %v", err)
	}

	if reexeced {
		t.Error("reexeced = true, want false")
	}
}

func TestEnsureUpdateWritableUnknownPath(t *testing.T) {
	install := update.InstallContext{
		ExecPathKnown: false,
	}

	reexeced, err := ensureUpdateWritable(install)
	if err != nil {
		t.Fatalf("ensureUpdateWritable error = %v", err)
	}

	if reexeced {
		t.Error("reexeced = true, want false")
	}
}
