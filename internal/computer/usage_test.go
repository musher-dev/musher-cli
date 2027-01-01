package computer_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/computer"
)

// TestUsageOfThisComputer reads the real one, so that a system whose numbers are not
// where they are looked for is noticed.
func TestUsageOfThisComputer(t *testing.T) {
	t.Parallel()

	meter := computer.NewMeter(t.TempDir())

	first := meter.Read()
	if first.CPUUsedPercent != nil {
		t.Errorf("the first reading has a share: %v", *first.CPUUsedPercent)
	}

	for name, amount := range map[string]computer.Amount{"memory": first.Memory, "disk": first.Disk} {
		if amount.Total == nil || amount.Used == nil {
			t.Errorf("%s was not read: %+v", name, amount)

			continue
		}

		if *amount.Used == 0 || *amount.Used > *amount.Total {
			t.Errorf("%s: %d in use of %d", name, *amount.Used, *amount.Total)
		}
	}

	if first.VCPUs == nil || *first.VCPUs <= 0 || *first.VCPUs > float64(runtime.NumCPU()) {
		t.Errorf("vcpus = %v", first.VCPUs)
	}

	time.Sleep(100 * time.Millisecond)

	share := meter.Read().CPUUsedPercent
	if runtime.GOOS == "darwin" {
		if share != nil {
			t.Errorf("a share of %v, which macOS does not tell", *share)
		}

		return
	}

	if share == nil || *share < 0 || *share > 100 {
		t.Errorf("share = %v", share)
	}
}
