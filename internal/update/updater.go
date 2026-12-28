// Package update provides self-update functionality for the Musher CLI.
//
// It wraps the go-selfupdate library to check for and apply updates
// from GitHub Releases with checksum verification.
package update

import (
	"context"
	"regexp"
	"runtime"
	"strings"

	"github.com/Masterminds/semver/v3"
	selfupdate "github.com/creativeprojects/go-selfupdate"
	"github.com/musher-dev/musher-cli/internal/env"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

const repoSlug = "musher-dev/musher-cli"

// IsDisabled returns true if update checks are disabled via MUSHER_UPDATE_DISABLED.
func IsDisabled() bool {
	v := env.Get(env.UpdateDisabled)
	if v == "1" || strings.EqualFold(v, "true") {
		return true
	}

	return false
}

// Info holds the result of a version check.
type Info struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseURL,omitempty"`

	// Release is the underlying release metadata (nil if not available).
	Release *selfupdate.Release `json:"-"`
}

// Updater manages checking for and applying updates.
type Updater struct {
	updater *selfupdate.Updater
}

// NewUpdater creates a new Updater configured for GitHub Releases.
func NewUpdater() (*Updater, error) {
	source, err := selfupdate.NewGitHubSource(selfupdate.GitHubConfig{
		APIToken: env.Get(env.GitHubToken),
	})
	if err != nil {
		return nil, repoerrors.Errorf("create github source: %w", err)
	}

	return newUpdaterFrom(source, runtime.GOOS, runtime.GOARCH)
}

// archiveFilter matches the name .goreleaser.yaml gives the full edition's
// archive for a platform, whatever its version, and no other asset's. A filter
// replaces the library's own match on the platform, so this names all of it. The
// library lowercases a name before it matches.
func archiveFilter(goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}

	return `^musher_\d+\.\d+\.\d+(-[0-9a-z.-]+)?` + regexp.QuoteMeta("_"+goos+"_"+goarch+ext) + `$`
}

func newUpdaterFrom(source selfupdate.Source, goos, goarch string) (*Updater, error) {
	updater, err := selfupdate.NewUpdater(selfupdate.Config{
		Source:    source,
		Validator: &selfupdate.ChecksumValidator{UniqueFilename: "checksums.txt"},
		OS:        goos,
		Arch:      goarch,
		// Without a filter the library takes the first asset that ends in the
		// platform, whichever edition it is.
		Filters: []string{archiveFilter(goos, goarch)},
	})
	if err != nil {
		return nil, repoerrors.Errorf("create updater: %w", err)
	}

	return &Updater{updater: updater}, nil
}

// CheckLatest checks if a newer version is available.
func (u *Updater) CheckLatest(ctx context.Context, currentVersion string) (*Info, error) {
	latest, found, err := u.updater.DetectLatest(ctx, selfupdate.ParseSlug(repoSlug))
	if err != nil {
		return nil, repoerrors.Errorf("detect latest release: %w", err)
	}

	info := &Info{
		CurrentVersion: currentVersion,
	}

	if !found {
		info.LatestVersion = currentVersion
		return info, nil
	}

	info.LatestVersion = latest.Version()
	info.ReleaseURL = latest.URL
	info.Release = latest

	current, currentOK := parseSemver(currentVersion)
	if !currentOK {
		// Can't parse current version (e.g. "dev"), treat as needing update
		info.UpdateAvailable = true
		return info, nil
	}

	latestSemver, latestOK := parseSemver(latest.Version())
	if !latestOK {
		return info, nil
	}

	if latestSemver.GreaterThan(current) {
		info.UpdateAvailable = true
	}

	return info, nil
}

func parseSemver(raw string) (*semver.Version, bool) {
	version, err := semver.NewVersion(raw)
	if err != nil {
		return nil, false
	}

	return version, true
}

// Apply downloads and installs the given release, replacing the current binary.
func (u *Updater) Apply(ctx context.Context, release *selfupdate.Release) error {
	execPath, err := selfupdate.ExecutablePath()
	if err != nil {
		return repoerrors.Errorf("find executable path: %w", err)
	}

	if err := u.updater.UpdateTo(ctx, release, execPath); err != nil {
		return repoerrors.Errorf("apply update: %w", err)
	}

	return nil
}

// FindVersion looks up a specific version, given with or without the "v" of its
// tag.
func (u *Updater) FindVersion(ctx context.Context, version string) (*selfupdate.Release, error) {
	// The library compares the whole tag, and every release is tagged vX.Y.Z.
	tag := "v" + strings.TrimPrefix(version, "v")

	release, found, err := u.updater.DetectVersion(ctx, selfupdate.ParseSlug(repoSlug), tag)
	if err != nil {
		return nil, repoerrors.Errorf("detect version %s: %w", version, err)
	}

	if !found {
		return nil, repoerrors.Errorf("version %s not found", version)
	}

	return release, nil
}

// ApplyVersion downloads and installs a specific version.
func (u *Updater) ApplyVersion(ctx context.Context, version string) (*selfupdate.Release, error) {
	release, err := u.FindVersion(ctx, version)
	if err != nil {
		return nil, err
	}

	if err := u.Apply(ctx, release); err != nil {
		return nil, err
	}

	return release, nil
}
