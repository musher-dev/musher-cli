package main

import (
	"testing"
	"time"
)

func TestOrDashAndFormatTimestamp(t *testing.T) {
	t.Parallel()

	if orDash("  ") != emptyCell || orDash("x") != "x" {
		t.Error("orDash is wrong")
	}

	if formatTimestamp(time.Time{}) != "" {
		t.Error("the zero time must render as empty")
	}

	when := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	if formatTimestamp(when) != "2026-04-01T10:00:00Z" {
		t.Errorf("formatTimestamp() = %q", formatTimestamp(when))
	}
}

func TestRelativeAge(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)

	tests := map[string]struct {
		when time.Time
		want string
	}{
		"unknown": {when: time.Time{}, want: "-"},
		"seconds": {when: now.Add(-30 * time.Second), want: "30s"},
		"minutes": {when: now.Add(-90 * time.Second), want: "1m"},
		"hours":   {when: now.Add(-3 * time.Hour), want: "3h"},
		"days":    {when: now.Add(-50 * time.Hour), want: "2d"},
		"future":  {when: now.Add(time.Hour), want: "0s"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := relativeAge(tt.when, now); got != tt.want {
				t.Errorf("relativeAge() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMessageOr(t *testing.T) {
	t.Parallel()

	if messageOr("  ", "fallback") != "fallback" {
		t.Error("blank must fall back")
	}

	if messageOr("value", "fallback") != "value" {
		t.Error("non-blank must win")
	}
}
