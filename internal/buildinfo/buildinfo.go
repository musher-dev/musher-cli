// Package buildinfo stores build-time metadata shared across packages.
package buildinfo

// Dev is the version of a build that is no release.
const Dev = "dev"

// Version is set via ldflags during build. Defaults to "dev".
var Version = "dev"

// Commit is set via ldflags during build. Defaults to "none".
var Commit = "none"

// Date is set via ldflags during build. Defaults to "unknown".
var Date = "unknown"
