package update

import (
	"slices"
	"testing"
)

// fullArchives lists the archives .goreleaser.yaml makes for a version, and the
// checksums beside them.
func fullArchives(version string) []string {
	return []string{
		"checksums.txt",
		"musher_" + version + "_darwin_amd64.tar.gz",
		"musher_" + version + "_darwin_arm64.tar.gz",
		"musher_" + version + "_linux_amd64.tar.gz",
		"musher_" + version + "_linux_arm64.tar.gz",
		"musher_" + version + "_windows_amd64.zip",
		"musher_" + version + "_windows_arm64.zip",
	}
}

// decoys lists files a release may also hold for a platform, none of which is
// the full edition's archive.
func decoys(version, platform, ext string) []string {
	return []string{
		"musher_" + version + "_" + platform + "_slim" + ext,
		"musher-slim_" + version + "_" + platform + ext,
		"musher_slim_" + version + "_" + platform + ext,
		"musher_" + version + "_slim_" + platform + ext,
		"musher_" + version + "_" + platform + ext + ".sig",
		"musher_" + version + "_" + platform,
		"musher-cli-contracts-v" + version + ".tar.gz",
	}
}

func TestUpdaterPicksTheFullArchive(t *testing.T) {
	t.Parallel()

	platforms := []struct{ goos, goarch, ext string }{
		{"linux", "amd64", ".tar.gz"},
		{"linux", "arm64", ".tar.gz"},
		{"darwin", "amd64", ".tar.gz"},
		{"darwin", "arm64", ".tar.gz"},
		{"windows", "amd64", ".zip"},
		{"windows", "arm64", ".zip"},
	}

	for _, version := range []string{"1.2.3", "1.2.3-RC.1"} {
		for _, platform := range platforms {
			name := platform.goos + "_" + platform.goarch
			want := "musher_" + version + "_" + name + platform.ext
			full, others := fullArchives(version), decoys(version, name, platform.ext)

			reversed := slices.Concat(full, others)
			slices.Reverse(reversed)

			orders := map[string][]string{
				"full archives first": slices.Concat(full, others),
				"decoys first":        slices.Concat(others, full),
				"reversed":            reversed,
			}
			for _, decoy := range others {
				orders["first "+decoy] = slices.Concat([]string{decoy}, full)
			}

			for order, assets := range orders {
				t.Run(version+"/"+name+"/"+order, func(t *testing.T) {
					t.Parallel()

					updater, err := newUpdaterFrom(releases{tag: "v" + version, assets: assets}, platform.goos, platform.goarch)
					if err != nil {
						t.Fatal(err)
					}

					info, err := updater.CheckLatest(t.Context(), "1.0.0")
					if err != nil {
						t.Fatalf("CheckLatest: %v", err)
					}

					if info.Release == nil {
						t.Fatal("CheckLatest found no release")
					}

					if got := info.Release.AssetName; got != want {
						t.Errorf("CheckLatest picked %s, want %s", got, want)
					}

					release, err := updater.FindVersion(t.Context(), version)
					if err != nil {
						t.Fatalf("FindVersion: %v", err)
					}

					if got := release.AssetName; got != want {
						t.Errorf("FindVersion picked %s, want %s", got, want)
					}
				})
			}
		}
	}
}

// A release without the full archive offers nothing, rather than another edition.
func TestUpdaterNeverFallsBackToAnotherEdition(t *testing.T) {
	t.Parallel()

	assets := append(decoys("1.2.3", "linux_amd64", ".tar.gz"), "checksums.txt")

	updater, err := newUpdaterFrom(releases{tag: "v1.2.3", assets: assets}, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}

	info, err := updater.CheckLatest(t.Context(), "1.0.0")
	if err != nil {
		t.Fatalf("CheckLatest: %v", err)
	}

	if info.UpdateAvailable || info.Release != nil {
		t.Errorf("CheckLatest offers %+v, want no update", info.Release)
	}

	if release, err := updater.FindVersion(t.Context(), "1.2.3"); err == nil {
		t.Errorf("FindVersion picked %s, want an error", release.AssetName)
	}
}
