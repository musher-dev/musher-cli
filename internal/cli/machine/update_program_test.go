package machine

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// answers makes a GitHub that gives one answer to the first request.
func answers(status int, headers map[string]string, body string) func(*testing.T, *gitHub) {
	return func(_ *testing.T, hub *gitHub) {
		hub.instead[apiHost+listPath] = func(w http.ResponseWriter, _ *http.Request) {
			for name, value := range headers {
				w.Header().Set(name, value)
			}

			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
	}
}

func published(versions ...string) func(*testing.T, *gitHub) {
	return func(t *testing.T, hub *gitHub) {
		t.Helper()

		for _, version := range versions {
			hub.publish(t, version)
		}
	}
}

// with publishes 1.2.3 and changes the content of its files.
func with(change func(t *testing.T, files map[string][]byte)) func(*testing.T, *gitHub) {
	return func(t *testing.T, hub *gitHub) {
		t.Helper()

		files := map[string][]byte{archiveName("1.2.3"): packed(t, newProgram)}
		files["checksums.txt"] = []byte(sumLine(files[archiveName("1.2.3")], archiveName("1.2.3")))
		change(t, files)
		hub.release("v1.2.3", files)
	}
}

// holding publishes 1.2.3 with an archive of other content and its right checksum.
func holding(archive func(t *testing.T) []byte) func(*testing.T, *gitHub) {
	return with(func(t *testing.T, files map[string][]byte) {
		t.Helper()

		files[archiveName("1.2.3")] = archive(t)
		files["checksums.txt"] = []byte(sumLine(files[archiveName("1.2.3")], archiveName("1.2.3")))
	})
}

// manyAnd publishes an old version behind as many newer ones as GitHub lists.
func manyAnd(old string) func(*testing.T, *gitHub) {
	return func(t *testing.T, hub *gitHub) {
		t.Helper()

		for minor := range listed {
			hub.release("v1."+strconv.Itoa(listed-minor)+".0", nil)
		}

		hub.publish(t, old)
	}
}

type updateCase struct {
	hub  func(*testing.T, *gitHub)
	from string
	args string
	code int
	// installed is the program after it: "" when it is the old one.
	installed string
	// says are texts of stdout and stderr together.
	says []string
	// asked is how many requests GitHub got, when not 0.
	asked int
}

var gitHubRefuses = `{"message":"API rate limit exceeded for 192.0.2.1.","documentation_url":"https://docs.github.com/rest"}`

func updateCases() map[string]updateCase {
	return map[string]updateCase{
		"the latest": {
			hub: published("1.2.3"), installed: newProgram + " 1.2.3", asked: 5,
			says: []string{
				"Update available: v1.0.0 -> v1.2.3", "Updated to v1.2.3",
				"Release notes: https://github.com/musher-dev/musher-cli/releases/tag/v1.2.3",
			},
		},
		"the highest, wherever it is":  {hub: published("1.2.3", "1.10.0", "1.9.0"), installed: newProgram + " 1.10.0"},
		"no older one":                 {hub: published("0.9.0"), says: []string{"Already up to date (v1.0.0)"}, asked: 1},
		"the same":                     {hub: published("1.0.0"), says: []string{"Already up to date (v1.0.0)"}, asked: 1},
		"the same by force":            {hub: published("1.0.0"), args: "--force", installed: newProgram + " 1.0.0", says: []string{"Reinstalling v1.0.0"}},
		"an older one by force":        {hub: published("0.9.0"), args: "--force", installed: newProgram + " 0.9.0"},
		"from a prerelease":            {hub: published("1.2.3"), from: "1.2.3-rc.1", installed: newProgram + " 1.2.3"},
		"from a version it cannot say": {hub: published("1.2.3"), from: "custom", installed: newProgram + " 1.2.3"},
		"only asked": {
			hub: published("1.2.3"), args: "--json", asked: 1,
			says: []string{`{"currentVersion":"1.0.0","latestVersion":"1.2.3","updateAvailable":true,"releaseURL":"https://github.com/musher-dev/musher-cli/releases/tag/v1.2.3"}`},
		},
		"neither drafts nor prereleases": {
			hub: func(t *testing.T, hub *gitHub) {
				t.Helper()
				hub.publish(t, "3.0.0").Draft = true
				hub.publish(t, "2.0.0").Prerelease = true
				hub.publish(t, "1.2.3")
			},
			installed: newProgram + " 1.2.3",
		},
		"not a release that has no files yet": {
			hub: func(t *testing.T, hub *gitHub) {
				t.Helper()
				hub.release("v1.3.0", nil)
				hub.release("nightly", map[string][]byte{archiveName("1.4.0"): packed(t, "x")})
				hub.release("v1.5.0", map[string][]byte{"musher_1.5.0_plan9_mips.tar.gz": packed(t, "x")})
				hub.publish(t, "1.2.3")
			},
			installed: newProgram + " 1.2.3",
		},
		"no release for this platform": {
			hub: func(_ *testing.T, hub *gitHub) {
				hub.release("v1.2.3", map[string][]byte{"checksums.txt": []byte("x")})
			},
			says: []string{"Already up to date (v1.0.0)"},
		},
		"no release for this platform, by force": {
			hub: published(), args: "--force", code: 1, says: []string{"No release found for this platform", "Your OS/arch may not have a published binary"},
		},

		"a version":            {hub: published("1.3.0", "1.2.3"), args: "--version 1.2.3", installed: newProgram + " 1.2.3", says: []string{"Installed v1.2.3"}},
		"a version with a v":   {hub: published("0.8.0"), args: "--version v0.8.0", installed: newProgram + " 0.8.0", says: []string{"Installed v0.8.0"}},
		"a version, as JSON":   {hub: published("1.2.3"), args: "--version 1.2.3 --json", installed: newProgram + " 1.2.3", says: []string{`{"currentVersion":"1.2.3","latestVersion":"1.2.3","updateAvailable":false}`}},
		"a version from dev":   {hub: published("1.2.3"), from: "dev", args: "--version 1.2.3", installed: newProgram + " 1.2.3"},
		"dev":                  {hub: published("1.2.3"), from: "dev", says: []string{"Development build", "Install a release build: https://github.com/"}},
		"a prerelease by name": {hub: func(t *testing.T, hub *gitHub) { t.Helper(); hub.publish(t, "2.0.0-rc.1").Prerelease = true }, args: "--version 2.0.0-rc.1", installed: newProgram + " 2.0.0-rc.1"},
		"a version whose files are not there yet": {
			hub:  func(_ *testing.T, hub *gitHub) { hub.release("v1.3.0", nil) },
			args: "--version 1.3.0", code: 1, asked: 1,
			says: []string{
				"Failed to install v1.3.0", "Cause: version 1.3.0 is published, but its files for " + runtime.GOOS + "/" + runtime.GOARCH + " are not there yet",
				"The files of a new release follow within minutes",
			},
		},
		"a version that GitHub no longer lists": {hub: manyAnd("0.4.0"), args: "--version 0.4.0", installed: newProgram + " 0.4.0", says: []string{"Installed v0.4.0"}},
		"a version there is not":                {hub: published("1.2.3"), args: "--version 1.2.4", code: 1, asked: 1, says: []string{"Failed to install v1.2.4", "Cause: version 1.2.4 not found", "Check available versions at https://github.com/"}},
	}
}

// TestUpdateChooses says which release and file an installed musher takes, and what it says.
func TestUpdateChooses(t *testing.T) {
	t.Parallel()
	runUpdateCases(t, updateCases())
}

func runUpdateCases(t *testing.T, cases map[string]updateCase) {
	t.Helper()

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			hub := newGitHub(t)
			test.hub(t, hub)

			if test.from == "" {
				test.from = "1.0.0"
			}

			got := install(t, hub, test.from).run(t, append([]string{"update"}, strings.Fields(test.args)...)...)
			if got.code != test.code || got.installed != test.installed {
				t.Errorf("want exit code %d and %q installed:\n%s", test.code, test.installed, got.String())
			}

			for _, text := range test.says {
				if !strings.Contains(got.stdout+got.stderr, text) {
					t.Errorf("want %q:\n%s", text, got.String())
				}
			}

			if requests := hub.requests(); test.asked > 0 && len(requests) != test.asked {
				t.Errorf("%d requests, want %d: %q", len(requests), test.asked, requests)
			}
		})
	}
}

// TestUpdateRefuses holds that a download that is not what was published changes nothing.
func TestUpdateRefuses(t *testing.T) {
	t.Parallel()

	name := archiveName("1.2.3")

	runUpdateCases(t, map[string]updateCase{
		"no checksums yet": {
			hub: with(func(_ *testing.T, files map[string][]byte) { delete(files, "checksums.txt") }), asked: 1,
			says: []string{"Already up to date (v1.0.0)"},
		},
		"no checksums yet, by name": {
			hub: with(func(_ *testing.T, files map[string][]byte) { delete(files, "checksums.txt") }), args: "--version 1.2.3", code: 1, asked: 1,
			says: []string{"Failed to install v1.2.3", "are not there yet"},
		},
		"another file's checksum": {
			hub: with(func(_ *testing.T, files map[string][]byte) {
				files["checksums.txt"] = []byte(sumLine([]byte("x"), name))
			}), code: 1,
			says: []string{"Update failed", "sha256 validation failed", "Try again or download manually from GitHub Releases"},
		},
		"no checksum of its own": {
			hub: with(func(_ *testing.T, files map[string][]byte) {
				files["checksums.txt"] = []byte(sumLine(files[name], "other"))
			}), code: 1,
			says: []string{"hash not found in checksum file"},
		},
		"a short checksum": {
			hub: with(func(_ *testing.T, files map[string][]byte) { files["checksums.txt"] = []byte("abc  " + name + "\n") }), code: 1,
			says: []string{"incorrect checksum file format"},
		},
		"a checksum that is no hex": {
			hub: with(func(_ *testing.T, files map[string][]byte) {
				files["checksums.txt"] = []byte(strings.Repeat("x", 64) + "  " + name + "\n")
			}), code: 1,
			says: []string{"validat"},
		},
		"a page in place of the checksums": {
			hub: with(func(_ *testing.T, files map[string][]byte) { files["checksums.txt"] = []byte("<html>\n") }), code: 1,
			says: []string{"incorrect checksum file format"},
		},
		"checksums of Windows, in capitals": {
			hub: with(func(_ *testing.T, files map[string][]byte) {
				sum, _, _ := strings.Cut(sumLine(files[name], name), " ")
				files["checksums.txt"] = []byte(strings.ToUpper(sum) + "  " + name + "\r\n")
			}),
			installed: newProgram,
		},
		"no archive": {
			hub:  holding(func(*testing.T) []byte { return []byte("not an archive") }),
			code: 1, says: []string{"failed to decompress"},
		},
		"an archive without the program": {
			hub: holding(func(t *testing.T) []byte {
				t.Helper()
				return archiveWith(t, []string{"README.md", "musher-other"}, "x")
			}),
			code: 1, says: []string{"executable not found"},
		},
		"an archive cut short": {
			hub:  holding(func(t *testing.T) []byte { t.Helper(); whole := packed(t, newProgram); return whole[:len(whole)/2] }),
			code: 1,
		},
		"a version without its checksum": {
			hub: with(func(_ *testing.T, files map[string][]byte) {
				files["checksums.txt"] = []byte(sumLine([]byte("x"), name))
			}), args: "--version 1.2.3", code: 1,
			says: []string{"Failed to install v1.2.3", "sha256 validation failed"},
		},
	})
}

// TestUpdateWhenGitHubRefuses holds that a refusal is told at once: nothing is tried again,
// and no Retry-After is waited for.
func TestUpdateWhenGitHubRefuses(t *testing.T) {
	t.Parallel()

	reset := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	limited := map[string]string{"X-RateLimit-Limit": "60", "X-RateLimit-Remaining": "0", "X-RateLimit-Reset": reset}
	secondary := `{"message":"You have exceeded a secondary rate limit.","documentation_url":"https://docs.github.com/rest/overview/x#secondary-rate-limits"}`
	token := `"hint":"Set GITHUB_TOKEN to avoid rate limits"`

	runUpdateCases(t, map[string]updateCase{
		"rate limit": {
			hub: answers(http.StatusForbidden, limited, gitHubRefuses), args: "--json", code: 3, asked: 1,
			says: []string{`"code":"ERR-NETWORK"`, "403 API rate limit exceeded for 192.0.2.1. [rate reset in ", token},
		},
		"rate limit, as 429": {
			hub: answers(http.StatusTooManyRequests, limited, gitHubRefuses), args: "--json", code: 3, asked: 1,
			says: []string{"429 API rate limit exceeded for 192.0.2.1. [rate reset in "},
		},
		"secondary rate limit": {
			hub: answers(http.StatusForbidden, map[string]string{"Retry-After": "60"}, secondary), args: "--json", code: 3, asked: 1,
			says: []string{"403 You have exceeded a secondary rate limit. [retry after 1m0s]", token},
		},
		"a bad token": {
			hub: answers(http.StatusUnauthorized, nil, `{"message":"Bad credentials"}`), args: "--json", code: 3, asked: 1,
			says: []string{"detect latest release: GET https://api.github.com/repos/musher-dev/musher-cli/releases: 401 Bad credentials"},
		},
		"its own trouble": {
			hub: answers(http.StatusBadGateway, nil, "<html>"), args: "--json", code: 3, asked: 1, says: []string{"releases: 502"},
		},
		"no repository": {
			hub: answers(http.StatusNotFound, nil, `{"message":"Not Found"}`), asked: 1, says: []string{"Already up to date (v1.0.0)"},
		},
		"no JSON":    {hub: answers(http.StatusOK, nil, "<html>"), args: "--json", code: 3, asked: 1, says: []string{"Failed to check for updates"}},
		"a redirect": {hub: movedList, installed: newProgram + " 1.2.3"},
		"no file": {
			hub: func(t *testing.T, hub *gitHub) {
				t.Helper()
				hub.publish(t, "1.2.3")
				clear(hub.files)
			},
			code: 1, says: []string{"Update failed", "404"},
		},
	})
}

// movedList is what GitHub answers for a repository that was renamed.
func movedList(t *testing.T, hub *gitHub) {
	t.Helper()
	hub.publish(t, "1.2.3")

	list := hub.releases
	hub.instead[apiHost+"/repositories/1/releases"] = func(w http.ResponseWriter, r *http.Request) {
		(&gitHub{releases: list, auth: map[string]string{}}).ServeHTTP(w, httptest.NewRequestWithContext(r.Context(), http.MethodGet, "https://"+apiHost+listPath, http.NoBody))
	}
	hub.instead[apiHost+listPath] = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://"+apiHost+"/repositories/1/releases", http.StatusMovedPermanently)
	}
}

func TestUpdateWithoutGitHub(t *testing.T) {
	t.Parallel()

	hub := newGitHub(t)
	hub.address = "127.0.0.1:1"

	got := install(t, hub, "1.0.0").run(t, "update", "--json")
	if got.code != 3 || got.installed != "" || !strings.Contains(got.stderr, `"code":"ERR-NETWORK"`) {
		t.Error(got.String())
	}
}

// TestUpdateGivesTheTokenToTheAPIAlone also holds that there need not be one.
func TestUpdateGivesTheTokenToTheAPIAlone(t *testing.T) {
	t.Parallel()

	for token, want := range map[string]string{"": "", "hunter2": "Bearer hunter2"} {
		hub := newGitHub(t)
		hub.publish(t, "1.2.3")

		musher := install(t, hub, "1.0.0")
		musher.env = append(musher.env, "GITHUB_TOKEN="+token)

		if got := musher.run(t, "update"); got.code != 0 {
			t.Error(got.String())
		}

		files := 0

		for asked, auth := range hub.tokens() {
			if strings.HasPrefix(asked, apiHost) != (auth == want) && token != "" {
				t.Errorf("%s got %q", asked, auth)
			}

			if strings.HasPrefix(asked, filesHost) {
				files++
			}

			if token == "" && auth != "" {
				t.Errorf("%s got %q without a token", asked, auth)
			}
		}

		if files != 2 {
			t.Errorf("%d files were read, want the archive and the checksums: %q", files, hub.requests())
		}
	}
}

// TestUpdateLeavesOneProgram looks at the folder after it, with what an update that was
// interrupted left there.
func TestUpdateLeavesOneProgram(t *testing.T) {
	t.Parallel()

	hub := newGitHub(t)
	hub.publish(t, "1.2.3")

	musher := install(t, hub, "1.0.0")
	dir := filepath.Dir(musher.path)

	for _, left := range []string{".new", ".old"} {
		if err := os.WriteFile(filepath.Join(dir, "."+programName()+left), []byte("left by another"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if got := musher.run(t, "update"); got.code != 0 || got.installed != newProgram+" 1.2.3" {
		t.Fatal(got.String())
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	want := []string{programName()}
	if runtime.GOOS == "windows" {
		// The program that ran cannot be deleted while it runs.
		want = []string{".musher.exe.old", "musher.exe"}
	}

	if !slices.Equal(names, want) {
		t.Errorf("the folder has %q, want %q", names, want)
	}

	if info, err := os.Stat(musher.path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o700 != 0o700 {
		t.Errorf("the program is %v, %v", info.Mode(), err)
	}
}

// TestUpdateFollowsALink replaces the program, and not the link that started it.
func TestUpdateFollowsALink(t *testing.T) {
	t.Parallel()

	hub := newGitHub(t)
	hub.publish(t, "1.2.3")

	musher := install(t, hub, "1.0.0")
	program, link := musher.path, filepath.Join(t.TempDir(), "link"+filepath.Ext(musher.path))

	if err := os.Symlink(program, link); err != nil {
		t.Skip("no symbolic links here:", err)
	}

	musher.path = link
	if got := musher.run(t, "update"); got.code != 0 || got.installed != newProgram+" 1.2.3" {
		t.Error(got.String())
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is gone: %v, %v", info, err)
	}
}

// TestUpdateThatCannotReplaceKeepsTheProgram stops it at each of its two files.
func TestUpdateThatCannotReplaceKeepsTheProgram(t *testing.T) {
	t.Parallel()

	for _, blocked := range []string{".new", ".old"} {
		hub := newGitHub(t)
		hub.publish(t, "1.2.3")

		musher := install(t, hub, "1.0.0")
		if err := os.MkdirAll(filepath.Join(filepath.Dir(musher.path), "."+programName()+blocked, "in the way"), 0o755); err != nil {
			t.Fatal(err)
		}

		if got := musher.run(t, "update"); got.code != 1 || got.installed != "" || !strings.Contains(got.stderr, "Update failed") {
			t.Errorf("%s: %s", blocked, got.String())
		}
	}
}

func TestUpdateOfAProgramThatIsNotOurs(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the folder can be written here whatever its mode is")
	}

	for args, asked := range map[string]int{"": 1, "--version 1.2.3": 0} {
		hub := newGitHub(t)
		hub.publish(t, "1.2.3")

		musher := install(t, hub, "1.0.0")
		musher.env = append(musher.env, "PATH="+t.TempDir())
		dir := filepath.Dir(musher.path)

		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}

		got := musher.run(t, append([]string{"update"}, strings.Fields(args)...)...)
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}

		if got.code != 1 || got.installed != "" || !strings.Contains(got.stderr, "sudo not found in PATH") || len(hub.requests()) != asked {
			t.Errorf("%d requests, want %d:\n%s", len(hub.requests()), asked, got.String())
		}
	}
}

// TestUpdateThroughAProxy uses what a company's network sets: a proxy, and a certificate
// of its own, which only Linux reads from the environment.
func TestUpdateThroughAProxy(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "linux" {
		t.Skip("SSL_CERT_FILE is not read here")
	}

	hub := newGitHub(t)
	hub.publish(t, "1.2.3")

	connected := make(chan string, 20)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connected <- r.Method + " " + r.Host

		onward, err := new(net.Dialer).DialContext(r.Context(), "tcp", hub.address)
		if err != nil {
			t.Error(err)

			return
		}
		defer onward.Close()

		w.WriteHeader(http.StatusOK)

		client, early, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)

			return
		}
		defer client.Close()

		// The server may have read the client's first bytes already: early has them.
		go func() { _, _ = io.Copy(onward, early) }()

		_, _ = io.Copy(client, onward)
	}))
	t.Cleanup(proxy.Close)

	trust := filepath.Join(t.TempDir(), "company.pem")
	if err := os.WriteFile(trust, hub.trust, 0o600); err != nil {
		t.Fatal(err)
	}

	musher := install(t, hub, "1.0.0")
	musher.env = append(musher.env, gitHubAddress+"=", "HTTPS_PROXY="+proxy.URL, "NO_PROXY=", "no_proxy=", "SSL_CERT_FILE="+trust, "SSL_CERT_DIR="+t.TempDir())

	if got := musher.run(t, "update"); got.code != 0 || got.installed != newProgram+" 1.2.3" {
		t.Error(got.String())
	}

	if first := <-connected; first != "CONNECT "+apiHost+":443" {
		t.Errorf("the proxy was asked for %q", first)
	}

	musher = install(t, hub, "1.0.0")
	musher.env = append(musher.env, gitHubAddress+"=", "HTTPS_PROXY="+proxy.URL, "NO_PROXY=", "no_proxy=")

	if got := musher.run(t, "update", "--json"); got.code != 3 || got.installed != "" || !strings.Contains(got.stderr, "certificate") {
		t.Errorf("a certificate that nobody vouches for was taken:\n%s", got.String())
	}
}
