package service

import (
	"context"
	"testing"
	"time"
)

// steps waits a second for each failure, or as long as it is asked to.
type steps struct{ unit time.Duration }

func (s *steps) Delay(failures int, retryAfter time.Duration) time.Duration {
	return max(time.Duration(failures)*s.unit, retryAfter)
}

func TestRetryCountsOneKindOfTrouble(t *testing.T) {
	t.Parallel()

	slow, fast := &steps{time.Minute}, &steps{time.Second}
	retry := Retry{Floor: 2 * time.Second}

	for index, step := range []struct {
		schedule   Schedule
		retryAfter time.Duration
		want       time.Duration
	}{
		{fast, 0, 2 * time.Second}, // the floor
		{fast, 0, 2 * time.Second},
		{fast, 0, 3 * time.Second},
		{slow, 0, time.Minute}, // another kind starts again
		{slow, 0, 2 * time.Minute},
		{slow, time.Hour, time.Hour},
		{fast, 0, 2 * time.Second},
	} {
		if got := retry.Next(step.schedule, step.retryAfter); got != step.want {
			t.Errorf("wait %d = %s, want %s", index, got, step.want)
		}
	}

	retry.Next(slow, 0)
	retry.Reset()

	if got := retry.Next(slow, 0); got != time.Minute {
		t.Errorf("wait after Reset = %s, want the first one", got)
	}
}

func TestSleep(t *testing.T) {
	t.Parallel()

	if !Sleep(t.Context(), time.Millisecond) {
		t.Error("Sleep says that a good context ended")
	}

	ended, cancel := context.WithCancel(t.Context())
	cancel()

	if Sleep(ended, time.Hour) {
		t.Error("Sleep says that an ended context is good")
	}
}
