package computer

import "time"

// Usage is how much there is of this computer for a program here, and how much of it is
// in use. What could not be read is nil, never an estimate.
type Usage struct {
	// VCPUs are the processors a program here may use, which a limit may set below what
	// the machine has.
	VCPUs *float64
	// CPUUsedPercent is the share of VCPUs in use since the last reading, 0 to 100. The
	// first reading has none.
	CPUUsedPercent *float64
	Memory         Amount
	// Disk is of the volume that holds the folder the work is in.
	Disk Amount
}

// Amount is a size and what is in use of it, in bytes, as they were read. More can be in
// use than there is, for a moment after a limit was lowered.
type Amount struct{ Total, Used *uint64 }

func amountOf(total, used uint64) Amount { return Amount{Total: &total, Used: &used} }

// Meter reads the usage of this computer again and again. It is for one goroutine.
type Meter struct {
	root, work string
	started    time.Time
	last       processorTime
}

// NewMeter starts a meter. work is the folder the agent works in.
func NewMeter(work string) *Meter { return newMeterUnder("/", work) }

func newMeterUnder(root, work string) *Meter {
	return &Meter{root: root, work: work, started: time.Now()}
}

// Read reads the usage now.
func (m *Meter) Read() Usage {
	processors, memory := m.system()
	usage := Usage{CPUUsedPercent: processors.shareSince(m.last), Memory: memory, Disk: diskUsage(m.work)}

	if processors.vcpus > 0 {
		usage.VCPUs = &processors.vcpus
	}

	m.last = processors

	return usage
}

// processorTime is a reading of a counter of processor time. used and available grow
// in the same unit, which differs between counters.
type processorTime struct {
	vcpus float64
	// counter names what counted, "" when nothing did.
	counter         string
	used, available float64
}

// shareSince is the share of the time since an earlier reading that was used, in
// percent. Two readings can be compared only when the same counter made them for the
// same processors. A program can briefly use more than its limit.
func (p processorTime) shareSince(earlier processorTime) *float64 {
	used, available := p.used-earlier.used, p.available-earlier.available
	if p.counter == "" || p.counter != earlier.counter || p.vcpus != earlier.vcpus || used < 0 || available <= 0 {
		return nil
	}

	share := min(100*used/available, 100)

	return &share
}
