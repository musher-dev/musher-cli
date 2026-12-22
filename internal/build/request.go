package build

import (
	"context"
	"maps"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/containerd/platforms"

	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// DefaultPlatform is the platform images are built for unless told otherwise.
// Compute hosts are x86_64 Linux; building for an Apple Silicon workstation's
// own arm64 would produce images the platform cannot run.
const DefaultPlatform = "linux/amd64"

// Image label keys written on every build.
const (
	LabelRevision     = "org.opencontainers.image.revision"
	LabelSource       = "org.opencontainers.image.source"
	LabelCreated      = "org.opencontainers.image.created"
	LabelRecipeDigest = "dev.musher.recipe-digest"
)

// timestampLayout is the UTC timestamp used in generated tags.
const timestampLayout = "20060102150405"

// tagPattern is the OCI distribution tag grammar.
var tagPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// RequestOptions are the caller-supplied parts of a Request; empty fields take
// their defaults.
type RequestOptions struct {
	// Tag overrides the generated tag.
	Tag string
	// Platform overrides DefaultPlatform.
	Platform string
	// Labels are merged over the generated labels.
	Labels map[string]string
	// Now overrides the clock, for tests.
	Now func() time.Time
}

// NewRequest builds a Request for recipe rooted at root, filling in the
// default tag, platform and labels.
func NewRequest(ctx context.Context, recipe Recipe, root string, opts RequestOptions) (Request, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return Request{}, clierrors.Errorf("resolve source root %s: %w", root, err)
	}

	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}

	stamp := now().UTC()

	tag := opts.Tag
	if tag == "" {
		tag = DefaultTag(ctx, absRoot, stamp)
	}

	if !tagPattern.MatchString(tag) {
		return Request{}, clierrors.Errorf("image tag %q is invalid: use letters, digits, '_', '.' and '-' (max 128, not starting with '.' or '-')", tag)
	}

	platform := strings.TrimSpace(opts.Platform)
	if platform == "" {
		platform = DefaultPlatform
	}

	if _, err := platforms.Parse(platform); err != nil {
		return Request{}, clierrors.Errorf("platform %q is invalid (want os/arch, e.g. linux/amd64): %w", platform, err)
	}

	date, dateErr := sourceDate(ctx, absRoot)
	if dateErr != nil {
		return Request{}, dateErr
	}

	created := stamp
	if !date.IsZero() {
		created = date
	}

	labels := Labels(ctx, absRoot, recipe, created)
	maps.Copy(labels, opts.Labels)

	return Request{
		Recipe:     recipe,
		Root:       absRoot,
		Tag:        tag,
		Platform:   platform,
		Labels:     labels,
		SourceDate: date,
	}, nil
}

// maxEpoch is the last second of the year 9999, the last one RFC 3339 can hold.
const maxEpoch = 253402300799

// sourceDate is the time of the source, which a second build of it has too:
// SOURCE_DATE_EPOCH when it is set, or the time of the commit when the working
// tree has no uncommitted changes. It is zero when neither gives one.
//
// The time only stops equal content from getting a new digest. The digest still
// covers every file in the image, so content git does not report, such as an
// ignored file, makes another image.
func sourceDate(ctx context.Context, root string) (time.Time, error) {
	if value := strings.TrimSpace(env.Get(env.SourceDateEpoch)); value != "" {
		date, ok := parseEpoch(value)
		if !ok {
			return time.Time{}, clierrors.Errorf("%s must be a whole number of seconds since 1970", env.SourceDateEpoch)
		}

		return date, nil
	}

	if !cleanCheckout(ctx, root) {
		return time.Time{}, nil
	}

	value, err := git(ctx, root, "log", "-1", "--no-show-signature", "--format=%ct")
	if err != nil {
		return time.Time{}, nil //nolint:nilerr // without a commit there is no time to take
	}

	date, _ := parseEpoch(value)

	return date, nil
}

func parseEpoch(value string) (time.Time, bool) {
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil || seconds < 0 || seconds > maxEpoch {
		return time.Time{}, false
	}

	return time.Unix(seconds, 0).UTC(), true
}

// cleanCheckout reports whether root is in a git checkout with no uncommitted
// changes. Untracked files count, whatever the user's git configuration says.
func cleanCheckout(ctx context.Context, root string) bool {
	status, err := git(ctx, root, "status", "--porcelain", "--untracked-files=normal")

	return err == nil && status == ""
}

// DefaultTag returns the tag a build pushes when none is given: the short git
// commit, suffixed with -dirty.<UTC yyyymmddhhmmss> when the working tree has
// uncommitted changes, or build.<UTC yyyymmddhhmmss> outside a git checkout.
// Every dirty or non-git build gets a fresh tag, so a tag never silently names
// two different images.
func DefaultTag(ctx context.Context, root string, now time.Time) string {
	stamp := now.UTC().Format(timestampLayout)

	short, err := git(ctx, root, "rev-parse", "--short", "HEAD")
	if err != nil || short == "" {
		return "build." + stamp
	}

	if !cleanCheckout(ctx, root) {
		return short + "-dirty." + stamp
	}

	return short
}

// Labels returns the image labels a build writes: the OCI revision, source and
// created annotations (revision and source only inside a git checkout) and the
// recipe digest. created is the source's time when it has one, so that no label
// differs between two builds of the same source.
func Labels(ctx context.Context, root string, recipe Recipe, created time.Time) map[string]string {
	labels := map[string]string{
		LabelCreated:      created.UTC().Format(time.RFC3339),
		LabelRecipeDigest: recipe.Digest(),
	}

	if revision, err := git(ctx, root, "rev-parse", "HEAD"); err == nil && revision != "" {
		labels[LabelRevision] = revision
	}

	if remote, err := git(ctx, root, "config", "--get", "remote.origin.url"); err == nil && remote != "" {
		labels[LabelSource] = redactRemote(remote)
	}

	return labels
}

// redactRemote strips credentials from a remote URL so a token embedded in
// https://user:token@host/... never lands in an image label.
func redactRemote(remote string) string {
	parsed, err := url.Parse(remote)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		// scp-like (git@github.com:acme/web.git) or unparsable: no password to strip.
		return remote
	}

	parsed.User = nil

	return parsed.String()
}

// git runs a read-only git command in dir and returns its trimmed stdout.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // G204: fixed read-only git subcommands; no user input in args
	cmd.Dir = dir

	out, err := cmd.Output()
	if err != nil {
		return "", clierrors.Errorf("git %s: %w", strings.Join(args, " "), err)
	}

	return strings.TrimSpace(string(out)), nil
}
