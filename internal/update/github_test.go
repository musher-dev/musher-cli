package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/transport"
)

// releases is a GitHub with one release, tagged as ours are. The content of an asset is
// answered by the API itself, which GitHub's documentation allows for.
type releases struct {
	tag     string
	assets  []string
	content map[string][]byte
}

func (r releases) RoundTrip(req *http.Request) (*http.Response, error) {
	asked := req.URL.String()
	if asked == releasesURL || strings.HasPrefix(asked, releasesURL+"/tags/") {
		listed := published{Tag: r.tag}
		for i, name := range r.assets {
			listed.Files = append(listed.Files, file{ID: int64(i + 1), Name: name})
		}

		var found any = listed
		if asked == releasesURL {
			found = []published{listed}
		} else if asked != releasesURL+"/tags/"+r.tag {
			return answered(req, http.StatusNotFound, `{"message":"Not Found"}`), nil
		}

		list, err := json.Marshal(found)
		if err != nil {
			return nil, repoerrors.Errorf("list: %w", err)
		}

		return answered(req, http.StatusOK, string(list)), nil
	}

	id, err := strconv.Atoi(strings.TrimPrefix(asked, releasesURL+"/assets/"))
	if err != nil {
		return nil, repoerrors.Errorf("no file has this address: %w", err)
	}

	return answered(req, http.StatusOK, string(r.content[r.assets[id-1]])), nil
}

func answered(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Request: req, Header: http.Header{},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)),
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestFindVersion(t *testing.T) {
	t.Parallel()

	updater := newUpdaterFrom(newGitHub(releases{tag: "v1.2.3", assets: fullArchives("1.2.3")}, ""), "linux", "amd64")

	for _, version := range []string{"1.2.3", "v1.2.3"} {
		release, err := updater.FindVersion(t.Context(), version)
		if err != nil {
			t.Fatalf("FindVersion(%q): %v", version, err)
		}

		if release.Version() != "1.2.3" {
			t.Errorf("FindVersion(%q) = %s, want 1.2.3", version, release.Version())
		}
	}

	// One that is no version must not lead to another address either.
	for _, version := range []string{"9.9.9", "../v1.2.3", "1.2.3?x", ""} {
		if _, err := updater.FindVersion(t.Context(), version); !errors.Is(err, ErrNotFound) {
			t.Errorf("FindVersion(%q) = %v, want that there is none", version, err)
		}
	}
}

// TestRedirects follows a file to where GitHub keeps it, over https alone, and gives the
// token to nobody on the way.
func TestRedirects(t *testing.T) {
	t.Parallel()

	for location, follows := range map[string]bool{
		"https://release-assets.githubusercontent.com/1?sig=hunter2": true,
		"https://objects.githubusercontent.com/1?sig=hunter2":        true,
		"https://github.com/1":     true,
		"https://api.github.com/1": true,
		"/1":                       true,
		"http://release-assets.githubusercontent.com/1?sig=hunter2": false,
		"https://githubusercontent.com.example/1?sig=hunter2":       false,
		"https://example.com/1?sig=hunter2":                         false,
		"https://api.github.com:8443/1":                             false,
		"https://api.github.com@example.com/1":                      false,
		"file:///etc/passwd":                                        false,
	} {
		asked := 0
		hub := newGitHub(roundTrip(func(req *http.Request) (*http.Response, error) {
			asked++
			if asked > 1 {
				if token := req.Header.Get("Authorization"); (token != "") != (req.URL.Host == apiHost) {
					t.Errorf("%s got the token %q", location, token)
				}

				return answered(req, http.StatusOK, "content"), nil
			}

			moved := answered(req, http.StatusFound, "")
			moved.Header.Set("Location", location)

			return moved, nil
		}), "secret")

		content, err := hub.file(t.Context(), 1, 100)
		if follows != (err == nil && string(content) == "content") {
			t.Errorf("%s: %q, %v, want followed = %v", location, content, err, follows)
		}

		if err != nil && (asked != 1 || strings.Contains(err.Error(), "hunter2")) {
			t.Errorf("%s: %d requests, %v", location, asked, err)
		}
	}
}

// TestFilesThatAreStillBeingSent is a release while it is uploaded. Its files arrive one by
// one, and GitHub lists one before it has all of it.
func TestFilesThatAreStillBeingSent(t *testing.T) {
	t.Parallel()

	archive := file{ID: 1, Name: "musher_1.2.3_linux_amd64.tar.gz", State: "uploaded"}
	sums := file{ID: 2, Name: checksumsName, State: "uploaded"}
	sending := func(whole file) file {
		whole.State = "starter"

		return whole
	}

	for name, test := range map[string]struct {
		files []file
		ready bool
	}{
		"none":                   {nil, false},
		"only the archive":       {[]file{archive}, false},
		"only the checksums":     {[]file{sums}, false},
		"the archive is sent":    {[]file{sending(archive), sums}, false},
		"the checksums are sent": {[]file{archive, sending(sums)}, false},
		"both":                   {[]file{archive, sums}, true},
	} {
		release := published{Tag: "v1.2.3", Files: test.files}
		updater := newUpdaterFrom(newGitHub(roundTrip(func(req *http.Request) (*http.Response, error) {
			var found any = release
			if req.URL.String() == releasesURL {
				found = []published{release}
			}

			content, err := json.Marshal(found)

			return answered(req, http.StatusOK, string(content)), err
		}), ""), "linux", "amd64")

		if info, err := updater.CheckLatest(t.Context(), "1.0.0"); err != nil || info.UpdateAvailable != test.ready {
			t.Errorf("%s: CheckLatest = %+v, %v, want an update: %v", name, info, err, test.ready)
		}

		if _, err := updater.FindVersion(t.Context(), "1.2.3"); (err == nil) != test.ready || !test.ready && !errors.Is(err, ErrNoFiles) {
			t.Errorf("%s: FindVersion = %v", name, err)
		}
	}
}

func TestApplyNeedsThePath(t *testing.T) {
	t.Parallel()

	gone := errors.New("gone")
	updater := newUpdaterFrom(newGitHub(releases{}, ""), "linux", "amd64")

	if err := updater.Apply(t.Context(), InstallContext{unknown: gone}, &Release{}); !errors.Is(err, gone) {
		t.Errorf("Apply = %v, want why the path is not known", err)
	}
}

func TestRedirectsEnd(t *testing.T) {
	t.Parallel()

	asked := 0
	hub := newGitHub(roundTrip(func(req *http.Request) (*http.Response, error) {
		asked++
		moved := answered(req, http.StatusFound, "")
		moved.Header.Set("Location", "/again")

		return moved, nil
	}), "")

	if _, err := hub.releases(t.Context()); err == nil || asked != maxRedirects {
		t.Errorf("%d requests and %v, want an error after %d", asked, err, maxRedirects)
	}
}

// TestAnswersAreBounded says a size that is too large in advance, and also sends one unsaid.
func TestAnswersAreBounded(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		said   int64
		sent   string
		refuse bool
	}{
		"as large as allowed": {10, "0123456789", false},
		"unsaid":              {-1, "0123456789", false},
		"said to be larger":   {11, "", true},
		"larger, and unsaid":  {-1, "0123456789+", true},
	} {
		hub := newGitHub(roundTrip(func(req *http.Request) (*http.Response, error) {
			resp := answered(req, http.StatusOK, test.sent)
			resp.ContentLength = test.said

			return resp, nil
		}), "")

		if content, err := hub.file(t.Context(), 1, 10); (err != nil) != test.refuse || err == nil && string(content) != test.sent {
			t.Errorf("%s: %q, %v", name, content, err)
		}
	}
}

// TestEachDownloadHasALimit answers more than each may be.
func TestEachDownloadHasALimit(t *testing.T) {
	t.Parallel()

	const archive = "musher_1.2.3_linux_amd64.tar.gz"

	for index, limit := range []int64{maxList, maxArchive, maxChecksums} {
		asked := 0
		hub := releases{tag: "v1.2.3", assets: []string{archive, checksumsName}}
		updater := newUpdaterFrom(newGitHub(roundTrip(func(req *http.Request) (*http.Response, error) {
			resp, err := hub.RoundTrip(req)
			if err == nil && asked == index {
				resp.ContentLength = limit + 1
			}

			asked++

			return resp, err
		}), ""), "linux", "amd64")

		release, err := updater.FindVersion(t.Context(), "1.2.3")
		if err == nil {
			err = updater.replace(t.Context(), release, filepath.Join(t.TempDir(), "musher"))
		}

		if err == nil || !strings.Contains(err.Error(), "larger than "+strconv.FormatInt(limit, 10)) || asked != index+1 {
			t.Errorf("request %d: %v after %d", index, err, asked)
		}
	}
}

func TestRequests(t *testing.T) {
	t.Parallel()

	hub := newGitHub(roundTrip(func(req *http.Request) (*http.Response, error) {
		if got := req.Header.Get("User-Agent"); got != transport.UserAgent(transport.Musher) {
			t.Errorf("User-Agent = %q", got)
		}

		if _, sent := req.Header["Authorization"]; sent {
			t.Error("a token was sent, and there is none")
		}

		<-req.Context().Done()

		return nil, req.Context().Err()
	}), "")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if _, err := newUpdaterFrom(hub, "linux", "amd64").CheckLatest(ctx, "1.0.0"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("CheckLatest = %v, want the deadline", err)
	}
}

func TestReadAtMostTellsABrokenAnswer(t *testing.T) {
	t.Parallel()

	broken := errors.New("broken")
	if _, err := readAtMost(io.MultiReader(strings.NewReader("half"), iotest.ErrReader(broken)), 100); !errors.Is(err, broken) {
		t.Errorf("readAtMost = %v, want %v", err, broken)
	}
}

func TestReplaceWithNoRelease(t *testing.T) {
	t.Parallel()

	if err := newUpdaterFrom(newGitHub(releases{}, ""), "linux", "amd64").replace(t.Context(), nil, os.DevNull); err == nil {
		t.Error("nothing was installed without an error")
	}
}
