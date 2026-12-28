package update

import (
	"path/filepath"
	"strings"

	"github.com/musher-dev/musher-cli/internal/env"
)

// InstallSource identifies how musher was installed.
type InstallSource string

const (
	// InstallSourceUnknown means install provenance could not be detected.
	InstallSourceUnknown InstallSource = "unknown"
	// InstallSourceStandalone means musher appears to be a standalone binary install.
	InstallSourceStandalone InstallSource = "standalone"
	// InstallSourceHomebrew means musher was installed via Homebrew formula.
	InstallSourceHomebrew InstallSource = "homebrew"
	// InstallSourceMise means mise installed musher, at a version it pins.
	InstallSourceMise InstallSource = "mise"
)

// DetectInstallSource infers the installation source from the executable path.
func DetectInstallSource(binaryPath string) InstallSource {
	paths := []string{binaryPath}
	if resolved, err := filepath.EvalSymlinks(binaryPath); err == nil {
		paths = append(paths, resolved)
	}

	for _, path := range paths {
		norm := strings.ToLower(filepath.ToSlash(path))
		if strings.Contains(norm, "/cellar/musher/") || strings.Contains(norm, "/homebrew/cellar/musher/") {
			return InstallSourceHomebrew
		}

		if strings.Contains(norm, "/mise/installs/") {
			return InstallSourceMise
		}
	}

	if strings.TrimSpace(binaryPath) != "" {
		return InstallSourceStandalone
	}

	return InstallSourceUnknown
}

// AutoApplyAllowed reports whether the copy at execPath may update itself: only
// one that Musher's installer put there, and never in CI, where a run should end
// with the version it began with.
func AutoApplyAllowed(source InstallSource, execPath string) bool {
	return source == InstallSourceStandalone && env.Get(env.CI) == "" && HasReceipt(execPath)
}

// UpgradeHint returns a package-manager command when known.
func UpgradeHint(source InstallSource) string {
	switch source {
	case InstallSourceHomebrew:
		return "brew upgrade musher"
	case InstallSourceMise:
		return "mise upgrade"
	default:
		return ""
	}
}
