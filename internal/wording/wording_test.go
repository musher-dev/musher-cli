package wording

import (
	"testing"
	"time"
)

func TestOrDashAndFormatTimestamp(t *testing.T) {
	t.Parallel()

	if OrDash("  ") != EmptyCell || OrDash("x") != "x" {
		t.Error("orDash is wrong")
	}

	if FormatTimestamp(time.Time{}) != "" {
		t.Error("the zero time must render as empty")
	}

	when := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	if FormatTimestamp(when) != "2026-04-01T10:00:00Z" {
		t.Errorf("formatTimestamp() = %q", FormatTimestamp(when))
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

			if got := RelativeAge(tt.when, now); got != tt.want {
				t.Errorf("relativeAge() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMessageOr(t *testing.T) {
	t.Parallel()

	if MessageOr("  ", "fallback") != "fallback" {
		t.Error("blank must fall back")
	}

	if MessageOr("value", "fallback") != "value" {
		t.Error("non-blank must win")
	}
}
