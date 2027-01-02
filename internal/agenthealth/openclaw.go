package agenthealth

import (
	"regexp"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// OpenClaw reads the version of an OpenClaw.
type OpenClaw struct{ versionOnly }

// NewOpenClaw reads the OpenClaw that is on the PATH.
func NewOpenClaw() *OpenClaw { return &OpenClaw{versionOnlyOf("openclaw", openClawVersion)} }

// Kind implements Harness.
func (*OpenClaw) Kind() string { return healthreport.HarnessOpenClaw }

// openClawVersion is the version in "OpenClaw 2026.12.24 (f9a7b8a)".
var openClawVersion = regexp.MustCompile(`^OpenClaw (\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.+-]+)?)(?:\s|$)`)
