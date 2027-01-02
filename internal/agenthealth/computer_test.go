package agenthealth

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/musher-dev/musher-cli/internal/computer"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// TestComputerOf: the platform refuses a whole report for one figure out of range, so
// none may be sent.
func TestComputerOf(t *testing.T) {
	t.Parallel()

	bytes := func(total, used uint64) computer.Amount { return computer.Amount{Total: &total, Used: &used} }
	number := func(of float64) *float64 { return &of }

	const nothing = `null`

	for name, test := range map[string]struct {
		usage computer.Usage
		want  string
	}{
		"all of it": {
			computer.Usage{VCPUs: number(0.5), CPUUsedPercent: number(12.345), Memory: bytes(200, 100), Disk: bytes(400, 400)},
			`{"vcpus":0.5,"cpuUsedPercent":12.345,"memoryTotalBytes":200,"memoryUsedBytes":100,"diskTotalBytes":400,"diskUsedBytes":400}`,
		},
		"nothing": {computer.Usage{}, nothing},
		"nothing is in use": {
			computer.Usage{CPUUsedPercent: number(0), Memory: bytes(200, 0)},
			`{"vcpus":null,"cpuUsedPercent":0,"memoryTotalBytes":200,"memoryUsedBytes":0,"diskTotalBytes":null,"diskUsedBytes":null}`,
		},
		"more in use than there is": {
			computer.Usage{Memory: bytes(200, 201), Disk: bytes(400, 100)},
			`{"vcpus":null,"cpuUsedPercent":null,"memoryTotalBytes":null,"memoryUsedBytes":null,"diskTotalBytes":400,"diskUsedBytes":100}`,
		},
		"a total alone": {
			computer.Usage{Memory: computer.Amount{Total: bytes(200, 0).Total}},
			`{"vcpus":null,"cpuUsedPercent":null,"memoryTotalBytes":200,"memoryUsedBytes":null,"diskTotalBytes":null,"diskUsedBytes":null}`,
		},
		"below the range": {computer.Usage{VCPUs: number(0), CPUUsedPercent: number(-1), Memory: bytes(0, 0)}, nothing},
		"above the range": {
			computer.Usage{
				VCPUs: number(healthreport.AgentMostVCPUs + 1), CPUUsedPercent: number(100.1),
				Memory: bytes(healthreport.AgentMostBytes+1, 1), Disk: bytes(math.MaxUint64, 1),
			}, nothing,
		},
		"no number": {computer.Usage{VCPUs: number(math.NaN()), CPUUsedPercent: number(math.NaN())}, nothing},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := json.Marshal(computerOf(t.Context(), test.usage))
			if err != nil || string(got) != test.want {
				t.Errorf("got %s, %v\nwant %s", got, err, test.want)
			}
		})
	}
}
