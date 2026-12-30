// Package machine makes the commands about this copy of musher and the machine it is
// on: doctor, update and completion. It also looks for a new version beside others.
package machine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/update"
)

// NewUpdate makes `musher update`.
func NewUpdate() *cobra.Command {
	var (
		targetVersion string
		force         bool
		background    bool
	)

	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update musher to the latest version",
		Long: `Update musher to the latest version from GitHub Releases.

Downloads the new binary, verifies its checksum, and replaces the current
executable. If the binary is not writable, sudo is requested automatically.

With --json, musher only says whether there is an update, unless --version names
the one to install.

A musher from the install script also updates itself in the background. It does
not in CI, nor when you chose its version with --version, until you run
'musher update' again. To turn that off, run
'musher config set update.auto_apply false'. Homebrew and mise update the copies
they installed.

Set MUSHER_UPDATE_DISABLED=1 to turn off update checks as well.`,
		Example: `  musher update
  musher update --version 1.2.3
  musher update --force`,
		Args:        meta.NoArgs,
		Annotations: meta.Calls(),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := output.FromContext(cmd.Context())
			return runUpdate(cmd, out, targetVersion, force, background)
		},
	}

	cmd.Flags().StringVar(&targetVersion, "version", "", "Install a specific version (e.g. 1.2.3)")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Force update even if already up to date")
	cmd.Flags().BoolVar(&background, update.BackgroundFlag, false, "Update only a copy that updates itself")
	_ = cmd.Flags().MarkHidden(update.BackgroundFlag) //nolint:errcheck // MarkHidden cannot fail for registered flags

	// It is asked for by hand, and with sudo where musher belongs to root.
	return meta.WithLifecycle(cmd, meta.Lifecycle{NoUpdates: true, RootOK: true})
}

func runUpdate(cmd *cobra.Command, out *output.Writer, targetVersion string, force, background bool) error {
	ctx := cmd.Context()

	if out.JSON && (update.IsDisabled() || (buildinfo.Version == buildinfo.Dev && targetVersion == "")) {
		// Nothing was looked up, so there is no latest version to name.
		return kit.WriteJSONLine(out, &update.Info{CurrentVersion: buildinfo.Version})
	}

	if update.IsDisabled() {
		out.Warning("Updates are disabled (MUSHER_UPDATE_DISABLED is set)")
		return nil
	}

	currentVersion := buildinfo.Version

	if currentVersion == buildinfo.Dev && targetVersion == "" {
		out.Warning("Development build — cannot determine current version")
		out.Info("Install a release build: https://github.com/musher-dev/musher-cli/releases")

		return nil
	}

	// Once, because the program cannot find itself after it is replaced.
	install := update.CurrentInstallContext()

	// Somebody may have chosen a version since this was started.
	if background && !update.HasReceipt(install.ExecPath) {
		return nil
	}

	updater, err := initUpdater(install)
	if err != nil {
		return err
	}

	// Specific version mode
	if targetVersion != "" {
		targetVersion = strings.TrimPrefix(targetVersion, "v")
		return updateToVersion(ctx, out, updater, install, targetVersion)
	}

	wanted := update.TheLatest
	if background {
		wanted = update.InBackground
	}

	return updateToLatest(ctx, out, updater, install, currentVersion, force, wanted)
}

func initUpdater(install update.InstallContext) (*update.Updater, error) {
	if hint := update.UpgradeHint(install.Source); hint != "" {
		return nil, clierrors.New(clierrors.ExitGeneral, fmt.Sprintf("This musher was installed by %s, which updates it", install.Source)).
			WithHint(fmt.Sprintf("Run '%s' instead", hint))
	}

	updater, err := update.NewUpdater()
	if err != nil {
		return nil, clierrors.Wrap(clierrors.ExitGeneral, "Failed to initialize updater", err)
	}

	return updater, nil
}

func updateToLatest(
	ctx context.Context, out *output.Writer, updater *update.Updater, install update.InstallContext, currentVersion string,
	force bool, wanted update.Wanted,
) error {
	var spin *output.Spinner
	if !out.JSON {
		spin = out.Spinner("Checking for updates")
		spin.Start()
	}

	info, err := updater.CheckLatest(ctx, currentVersion)
	if err != nil {
		if spin != nil {
			spin.Stop()
		}

		return wrapCheckLatestError(err)
	}

	if out.JSON {
		return kit.WriteJSONLine(out, info)
	}

	if !info.UpdateAvailable && !force {
		spin.StopWithSuccess(fmt.Sprintf("Already up to date (v%s)", currentVersion))
		saveCheckState(install.Source, currentVersion, info.LatestVersion, info.ReleaseURL)

		// It may have been installed by name, and asking for the latest ends that. One that
		// needs sudo does not update itself anyway.
		if wanted == update.TheLatest && install.ExecPathKnown && !install.NeedsElevation {
			warnAboutReceipt(out, update.WriteReceipt(install.ExecPath))
		}

		return nil
	}

	if info.Release == nil {
		spin.Stop()

		return clierrors.New(clierrors.ExitGeneral, "No release found for this platform").
			WithHint("Your OS/arch may not have a published binary")
	}

	if info.UpdateAvailable {
		spin.StopWithSuccess(fmt.Sprintf("Update available: v%s -> v%s", currentVersion, info.LatestVersion))
	} else {
		spin.StopWithSuccess("Reinstalling v" + info.LatestVersion)
	}

	return applyUpdate(ctx, out, updater, install, info, currentVersion, wanted)
}

// warnAboutReceipt says that a copy cannot update itself, if that is so.
func warnAboutReceipt(out *output.Writer, err error) {
	if err != nil {
		out.Warning("musher will not update itself, and only says when there is an update: %v", err)
	}
}

func wrapCheckLatestError(err error) error {
	cliErr := clierrors.Wrap(clierrors.ExitNetwork, "Failed to check for updates", err)
	if strings.Contains(err.Error(), "403") {
		cliErr = cliErr.WithHint("Set GITHUB_TOKEN to avoid rate limits")
	}

	return cliErr
}

func applyUpdate(
	ctx context.Context, out *output.Writer, updater *update.Updater, install update.InstallContext, info *update.Info,
	currentVersion string, wanted update.Wanted,
) error {
	reexeced, err := ensureUpdateWritable(install)
	if err != nil {
		return err
	}

	if reexeced {
		return nil
	}

	spin := out.Spinner("Downloading v" + info.LatestVersion)
	spin.Start()

	err = updater.Apply(ctx, install, info.Release, wanted)

	var receipt *update.ReceiptError

	switch {
	case errors.Is(err, update.ErrNotWanted):
		spin.Stop()

		return nil
	case err != nil && !errors.As(err, &receipt):
		spin.Stop()

		return clierrors.Wrap(clierrors.ExitGeneral, "Update failed", err).
			WithHint("Try again or download manually from GitHub Releases")
	}

	spin.StopWithSuccess("Updated to v" + info.LatestVersion)

	if receipt != nil {
		warnAboutReceipt(out, receipt)
	}

	if info.ReleaseURL != "" {
		out.Muted("Release notes: %s", info.ReleaseURL)
	}

	saveCheckState(install.Source, currentVersion, info.LatestVersion, info.ReleaseURL)

	return nil
}

func updateToVersion(ctx context.Context, out *output.Writer, updater *update.Updater, install update.InstallContext, version string) error {
	reexeced, err := ensureUpdateWritable(install)
	if err != nil {
		return err
	}

	if reexeced {
		return nil
	}

	var spin *output.Spinner
	if !out.JSON {
		spin = out.Spinner("Installing v" + version)
		spin.Start()
	}

	release, err := updater.ApplyVersion(ctx, install, version)
	if err != nil && spin != nil {
		spin.Stop()
	}

	var receipt *update.ReceiptError

	switch {
	case errors.As(err, &receipt):
		// Somebody chose this version, so it stays until they run "musher update". A script that
		// asked for it has to learn that it may not.
		return clierrors.Wrap(clierrors.ExitGeneral, "Installed v"+release.Version()+", but musher may still update itself to a later version", err).
			WithHint("Run 'musher config set update.auto_apply false' to keep this version")
	case err != nil:
		return wrapVersionError(version, err)
	}

	if out.JSON {
		return kit.WriteJSONLine(out, &update.Info{CurrentVersion: release.Version(), LatestVersion: release.Version()})
	}

	spin.StopWithSuccess("Installed v" + release.Version())

	return nil
}

func wrapVersionError(version string, err error) error {
	cliErr := clierrors.Wrap(clierrors.ExitGeneral, "Failed to install v"+version, err)

	switch {
	case errors.Is(err, update.ErrNotFound):
		return cliErr.WithHint("Check available versions at https://github.com/musher-dev/musher-cli/releases")
	case errors.Is(err, update.ErrNoFiles):
		return cliErr.WithHint("The files of a new release follow within minutes, so try again then, or see what it has at https://github.com/musher-dev/musher-cli/releases")
	default:
		return cliErr
	}
}

func saveCheckState(source update.InstallSource, current, latest, releaseURL string) {
	_ = update.SaveCheckResult(source, current, latest, releaseURL) //nolint:errcheck // best-effort state persistence
}

func ensureUpdateWritable(install update.InstallContext) (bool, error) {
	reexeced, err := update.EnsureWritable(install)
	if err != nil {
		return false, clierrors.Wrap(clierrors.ExitGeneral, "Failed to re-exec updater with sudo", err)
	}

	return reexeced, nil
}
