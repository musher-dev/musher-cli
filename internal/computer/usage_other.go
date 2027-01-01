//go:build !linux && !darwin && !windows

package computer

func (*Meter) system() (processorTime, Amount) { return processorTime{}, Amount{} }

func diskUsage(string) Amount { return Amount{} }
