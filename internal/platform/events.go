package platform

import "time"

// Events receives the progress of a use case that waits.
type Events interface {
	// PhaseChanged reports the phase a deployment is seen in, once for each
	// change and once at the start.
	PhaseChanged(at time.Time, phase string)
}

// NopEvents discards every event.
type NopEvents struct{}

// PhaseChanged is a no-op.
func (NopEvents) PhaseChanged(time.Time, string) {}
