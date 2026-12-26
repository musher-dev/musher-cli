package agenthealth

import "testing"

func TestIsLowMemory(t *testing.T) {
	t.Parallel()

	for info, want := range map[string]bool{
		"MemTotal:       16000000 kB\nMemFree: 1 kB\nMemAvailable:    9000000 kB\n": false,
		"MemTotal:       16000000 kB\nMemFree: 1 kB\nMemAvailable:     700000 kB\n": true,
	} {
		if got, err := isLowMemory(info); got != want || err != nil {
			t.Errorf("%q: got %t, %v", info, got, err)
		}
	}

	for _, info := range []string{"", "MemTotal: 16000000 kB\n", "MemTotal: many kB\nMemAvailable: 1 kB\n"} {
		if _, err := isLowMemory(info); err == nil {
			t.Errorf("%q was read", info)
		}
	}
}
