package agenthealth

import (
	"regexp"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// Hermes reads the version of a Hermes.
type Hermes struct{ versionOnly }

// NewHermes reads the Hermes that is on the PATH.
func NewHermes() *Hermes { return &Hermes{versionOnlyOf("hermes", hermesVersion)} }

// Kind implements Harness.
func (*Hermes) Kind() string { return healthreport.HarnessHermes }

// hermesVersion is the version in "Hermes Agent v1.1.0 (2026.9.24)", the first of several
// lines.
var hermesVersion = regexp.MustCompile(`^Hermes Agent v(\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.+-]+)?)(?:\s|$)`)
