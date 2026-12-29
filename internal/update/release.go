package update

import (
	"regexp"
	"strings"

	"github.com/Masterminds/semver/v3"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

const checksumsName = "checksums.txt"

// published is a release as GitHub lists it.
type published struct {
	Tag        string `json:"tag_name"`
	Page       string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Files      []file `json:"assets"`
}

type file struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Release is a release that has the full edition's archive for a platform.
type Release struct {
	// AssetName is the archive's name.
	AssetName string
	// URL is the release's page.
	URL string

	version     *semver.Version
	archiveID   int64
	checksumsID int64
}

// Version is the release's version, without the "v" of its tag.
func (r *Release) Version() string { return r.version.String() }

// archiveFilter matches the name .goreleaser.yaml gives the full edition's
// archive for a platform, whatever its version, and no other file's.
func archiveFilter(goos, goarch string) *regexp.Regexp {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}

	return regexp.MustCompile(`(?i)^musher_\d+\.\d+\.\d+(-[0-9a-z.-]+)?` + regexp.QuoteMeta("_"+goos+"_"+goarch+ext) + `$`)
}

// versionAtEnd is the version in a tag, and all that follows it.
var versionAtEnd = regexp.MustCompile(`\d+\.\d+\.\d+.*$`)

// choose finds the release with a tag, or without one the highest version that is neither a
// draft nor a prerelease. A release that lacks the archive is passed over: it is listed
// before its files are there. One that lacks only the checksums is an error, and none is nil.
func choose(list []published, tag string, archive *regexp.Regexp) (*Release, error) {
	var best *Release

	for index := range list {
		listed := &list[index]
		if tag != "" && listed.Tag != tag || tag == "" && (listed.Draft || listed.Prerelease) {
			continue
		}

		if found := listed.offer(archive); found != nil && (best == nil || found.version.GreaterThan(best.version)) {
			best = found
		}
	}

	if best != nil && best.checksumsID == 0 {
		return nil, repoerrors.Errorf("validation file not found: %q", checksumsName)
	}

	return best, nil
}

// offer is what a release has for a platform, or nil. A tag that has no version has nothing.
func (p *published) offer(archive *regexp.Regexp) *Release {
	version, ok := parseSemver(versionAtEnd.FindString(p.Tag))
	if !ok {
		return nil
	}

	offered := &Release{URL: p.Page, version: version}

	for _, found := range p.Files {
		switch {
		case found.Name == checksumsName:
			offered.checksumsID = found.ID
		case offered.AssetName == "" && archive.MatchString(found.Name):
			offered.AssetName, offered.archiveID = found.Name, found.ID
		}
	}

	if offered.AssetName == "" {
		return nil
	}

	return offered
}

func parseSemver(raw string) (*semver.Version, bool) {
	version, err := semver.NewVersion(raw)
	if err != nil {
		return nil, false
	}

	return version, true
}

// tagOf is the tag of a version that is given with or without its "v".
func tagOf(version string) string { return "v" + strings.TrimPrefix(version, "v") }
