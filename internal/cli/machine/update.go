// Package machine makes the commands about this copy of musher and the machine it is
// on: doctor, update and completion. It also looks for a new version beside others.
package machine

import (
	"context"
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
			return runUpdate(cmd, out, targetVersion, force)
		},
	}

	cmd.Flags().StringVar(&targetVersion, "version", "", "Install a specific version (e.g. 1.2.3)")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Force update even if already up to date")

	// It is asked for by hand, and with sudo where musher belongs to root.
	return meta.WithLifecycle(cmd, meta.Lifecycle{NoUpdates: true, RootOK: true})
}

func runUpdate(cmd *cobra.Command, out *output.Writer, targetVersion string, force bool) error {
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

	updater, err := initUpdater()
	if err != nil {
		return err
	}

	// Specific version mode
	if targetVersion != "" {
		targetVersion = strings.TrimPrefix(targetVersion, "v")
		return updateToVersion(ctx, out, updater, targetVersion)
	}

	return updateToLatest(ctx, out, updater, currentVersion, force)
}

func initUpdater() (*update.Updater, error) {
	install := update.CurrentInstallContext()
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

func updateToLatest(ctx context.Context, out *output.Writer, updater *update.Updater, currentVersion string, force bool) error {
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
		saveCheckState(currentVersion, info.LatestVersion, info.ReleaseURL)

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

	return applyUpdate(ctx, out, updater, info, currentVersion)
}

func wrapCheckLatestError(err error) error {
	cliErr := clierrors.Wrap(clierrors.ExitNetwork, "Failed to check for updates", err)
	if strings.Contains(err.Error(), "403") {
		cliErr = cliErr.WithHint("Set GITHUB_TOKEN to avoid rate limits")
	}

	return cliErr
}

func applyUpdate(ctx context.Context, out *output.Writer, updater *update.Updater, info *update.Info, currentVersion string) error {
	reexeced, err := ensureUpdateWritable(update.CurrentInstallContext())
	if err != nil {
		return err
	}

	if reexeced {
		return nil
	}

	spin := out.Spinner("Downloading v" + info.LatestVersion)
	spin.Start()

	if err := updater.Apply(ctx, info.Release); err != nil {
		spin.Stop()

		return clierrors.Wrap(clierrors.ExitGeneral, "Update failed", err).
			WithHint("Try again or download manually from GitHub Releases")
	}

	spin.StopWithSuccess("Updated to v" + info.LatestVersion)

	_ = update.WriteReceipt() //nolint:errcheck // without it, musher only says when there is an update

	if info.ReleaseURL != "" {
		out.Muted("Release notes: %s", info.ReleaseURL)
	}

	saveCheckState(currentVersion, info.LatestVersion, info.ReleaseURL)

	return nil
}

func updateToVersion(ctx context.Context, out *output.Writer, updater *update.Updater, version string) error {
	reexeced, err := ensureUpdateWritable(update.CurrentInstallContext())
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

	release, err := updater.ApplyVersion(ctx, version)
	if err != nil {
		if spin != nil {
			spin.Stop()
		}

		cliErr := clierrors.Wrap(clierrors.ExitGeneral, "Failed to install v"+version, err)
		if strings.Contains(err.Error(), "not found") {
			cliErr = cliErr.WithHint("Check available versions at https://github.com/musher-dev/musher-cli/releases")
		}

		return cliErr
	}

	// Somebody chose this version, so it stays until they run "musher update".
	_ = update.RemoveReceipt() //nolint:errcheck // best-effort; the version is installed either way

	if out.JSON {
		return kit.WriteJSONLine(out, &update.Info{CurrentVersion: release.Version(), LatestVersion: release.Version()})
	}

	spin.StopWithSuccess("Installed v" + release.Version())

	return nil
}

func saveCheckState(current, latest, releaseURL string) {
	_ = update.SaveCheckResult(current, latest, releaseURL) //nolint:errcheck // best-effort state persistence
}

func ensureUpdateWritable(install update.InstallContext) (bool, error) {
	reexeced, err := update.EnsureWritable(install)
	if err != nil {
		return false, clierrors.Wrap(clierrors.ExitGeneral, "Failed to re-exec updater with sudo", err)
	}

	return reexeced, nil
}
