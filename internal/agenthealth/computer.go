package agenthealth

import (
	"context"
	"log/slog"

	"github.com/musher-dev/musher-cli/internal/computer"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/observability"
)

// computerOf puts what was read of the computer into a report, or answers nil when
// nothing was. The platform refuses a whole report for one figure out of range, and an
// agent whose reports are refused reads as gone. So such a figure is left out here, and
// the log says so.
func computerOf(ctx context.Context, usage computer.Usage) *healthreport.AgentComputer {
	log := observability.FromContext(ctx)
	found := healthreport.AgentComputer{}

	if vcpus := usage.VCPUs; vcpus != nil {
		if *vcpus > 0 && *vcpus <= healthreport.AgentMostVCPUs {
			found.VCPUs = vcpus
		} else {
			log.WarnContext(ctx, "left the vCPUs out of the report: out of range", slog.Float64("vcpus", *vcpus))
		}
	}

	if share := usage.CPUUsedPercent; share != nil {
		if *share >= 0 && *share <= 100 {
			found.CPUUsedPercent = share
		} else {
			log.WarnContext(ctx, "left the CPU in use out of the report: out of range", slog.Float64("percent", *share))
		}
	}

	found.MemoryTotalBytes, found.MemoryUsedBytes = bytesOf(ctx, log, "memory", usage.Memory)
	found.DiskTotalBytes, found.DiskUsedBytes = bytesOf(ctx, log, "disk", usage.Disk)

	if found == (healthreport.AgentComputer{}) {
		return nil
	}

	return &found
}

// bytesOf leaves out both where they cannot both be so. What is in use says nothing
// without the total, and the total can be sent alone.
func bytesOf(ctx context.Context, log *slog.Logger, what string, amount computer.Amount) (total, used *int64) {
	if amount.Total == nil {
		return nil, nil
	}

	all := *amount.Total
	if all == 0 || all > healthreport.AgentMostBytes || amount.Used != nil && *amount.Used > all {
		log.WarnContext(ctx, "left the "+what+" out of the report: out of range", slog.Uint64("total", all))

		return nil, nil
	}

	size := int64(all)
	if amount.Used == nil {
		return &size, nil
	}

	inUse := int64(*amount.Used)

	return &size, &inUse
}
