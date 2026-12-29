// Package update provides self-update functionality for the Musher CLI.
//
// It finds a release on GitHub, holds the archive to its checksum and takes the
// program out of it. Only putting that in place of the running program is left to a
// library, go-selfupdate/update, which knows what each system allows there.
package update

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/creativeprojects/go-selfupdate/update"
	"github.com/musher-dev/musher-cli/internal/env"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

const repoSlug = "musher-dev/musher-cli"

var (
	// ErrNotFound is that no release has the version that was asked for.
	ErrNotFound = errors.New("not found")
	// ErrNoFiles is that the release is there, and what this platform needs of it is not. A
	// release is published some minutes before its files are.
	ErrNoFiles = errors.New("is published, but its files for " + runtime.GOOS + "/" + runtime.GOARCH + " are not there yet")
)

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
	Release *Release `json:"-"`
}

// Updater manages checking for and applying updates.
type Updater struct {
	gitHub  *gitHub
	archive *regexp.Regexp
}

// NewUpdater creates a new Updater configured for GitHub Releases.
func NewUpdater() (*Updater, error) {
	via, err := directly()
	if err != nil {
		return nil, err
	}

	return newUpdaterFrom(newGitHub(via, env.Get(env.GitHubToken)), runtime.GOOS, runtime.GOARCH), nil
}

func newUpdaterFrom(source *gitHub, goos, goarch string) *Updater {
	return &Updater{gitHub: source, archive: archiveFilter(goos, goarch)}
}

// CheckLatest checks if a newer version is available.
func (u *Updater) CheckLatest(ctx context.Context, currentVersion string) (*Info, error) {
	list, err := u.gitHub.releases(ctx)
	if err != nil {
		return nil, repoerrors.Errorf("detect latest release: %w", err)
	}

	latest := newest(list, u.archive)

	info := &Info{
		CurrentVersion: currentVersion,
	}

	if latest == nil {
		info.LatestVersion = currentVersion
		return info, nil
	}

	info.LatestVersion = latest.Version()
	info.ReleaseURL = latest.URL
	info.Release = latest

	current, ok := parseSemver(currentVersion)

	// One that cannot be parsed (e.g. "dev") is treated as needing the update.
	info.UpdateAvailable = !ok || latest.version.GreaterThan(current)

	return info, nil
}

// Apply downloads and installs the given release, replacing the installed binary.
func (u *Updater) Apply(ctx context.Context, install InstallContext, release *Release) error {
	if !install.ExecPathKnown {
		return repoerrors.Errorf("find executable path: %w", install.unknown)
	}

	if err := u.replace(ctx, release, install.ExecPath); err != nil {
		return repoerrors.Errorf("apply update: %w", err)
	}

	return nil
}

// replace puts the program of a release in place of the one at execPath. Nothing there
// changes before the archive is found to be the one that was published.
func (u *Updater) replace(ctx context.Context, release *Release, execPath string) error {
	if release == nil {
		return errors.New("no release to install")
	}

	archive, err := u.gitHub.file(ctx, release.archiveID, maxArchive)
	if err != nil {
		return repoerrors.Errorf("failed to read asset %q: %w", release.AssetName, err)
	}

	checksums, err := u.gitHub.file(ctx, release.checksumsID, maxChecksums)
	if err != nil {
		return repoerrors.Errorf("failed reading validation data %q: %w", checksumsName, err)
	}

	if err = verify(release.AssetName, archive, checksums); err != nil {
		return repoerrors.Errorf("failed validating asset content %q: %w", release.AssetName, err)
	}

	program, err := unpack(release.AssetName, archive, filepath.Base(execPath), maxUnpacked)
	if err != nil {
		return err
	}

	if err := update.Apply(bytes.NewReader(program), update.Options{TargetPath: execPath}); err != nil {
		return repoerrors.Errorf("replace %s: %w", execPath, err)
	}

	return nil
}

// FindVersion looks up a specific version, given with or without the "v" of its
// tag, however old it is.
func (u *Updater) FindVersion(ctx context.Context, version string) (*Release, error) {
	listed, err := u.gitHub.tagged(ctx, tagOf(version))
	if errors.Is(err, ErrNotFound) {
		return nil, repoerrors.Errorf("version %s %w", version, err)
	}

	if err != nil {
		return nil, repoerrors.Errorf("detect version %s: %w", version, err)
	}

	release := listed.offer(u.archive)
	if !release.complete() {
		return nil, repoerrors.Errorf("version %s %w", version, ErrNoFiles)
	}

	return release, nil
}

// ApplyVersion downloads and installs a specific version.
func (u *Updater) ApplyVersion(ctx context.Context, install InstallContext, version string) (*Release, error) {
	release, err := u.FindVersion(ctx, version)
	if err != nil {
		return nil, err
	}

	if err := u.Apply(ctx, install, release); err != nil {
		return nil, err
	}

	return release, nil
}
