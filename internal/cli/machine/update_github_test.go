package machine

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/output"
)

// The updater is tested as a program that replaces itself: a copy of this test binary runs
// `musher update` against a GitHub of the test's own. Nothing here knows how the updater is
// written, so the same tests hold for another one.
const (
	programVersion = "TEST_UPDATE_VERSION"
	gitHubAddress  = "TEST_UPDATE_GITHUB"
	gitHubTrust    = "TEST_UPDATE_TRUST"

	apiHost   = "api.github.com"
	filesHost = "release-assets.githubusercontent.com"
	listPath  = "/repos/musher-dev/musher-cli/releases"

	newProgram = "the new program"

	// GitHub lists as many when it is not asked for more.
	listed = 30
)

func TestMain(m *testing.M) {
	if version := os.Getenv(programVersion); version != "" {
		os.Exit(runProgram(version))
	}

	os.Exit(m.Run())
}

// runProgram is what cmd/musher does, for a program with the update command alone.
func runProgram(version string) int {
	if address := os.Getenv(gitHubAddress); address != "" {
		http.DefaultTransport = leadingTo(address, []byte(os.Getenv(gitHubTrust)))
	}

	buildinfo.Version = version
	out := output.Default()
	ordinary := &cobra.Command{Use: "ordinary", Annotations: meta.Calls(), RunE: func(*cobra.Command, []string) error { return nil }}

	root := cli.NewRoot(out, &cli.Program{Groups: []cli.Group{{ID: "machine", Title: "Machine:", Commands: []*cobra.Command{NewUpdate(), ordinary}}}, Updates: Updates{}})
	if err := root.Execute(); err != nil {
		out.JSON = out.JSON || cli.AsksForJSON(os.Args[1:])

		return cli.HandleError(out, err)
	}

	return 0
}

// leadingTo connects to one server whichever host is asked for, and still holds it to
// that host's name.
func leadingTo(address string, trust []byte) *http.Transport {
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(trust)

	return &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, address)
		},
		DialTLSContext: func(ctx context.Context, network, asked string) (net.Conn, error) {
			host := strings.TrimSuffix(asked, ":443")

			return (&tls.Dialer{Config: &tls.Config{RootCAs: pool, ServerName: host}}).DialContext(ctx, network, address)
		},
	}
}

type ghAsset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int    `json:"size"`
	URL  string `json:"browser_download_url"`
}

type ghRelease struct {
	Tag        string    `json:"tag_name"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Page       string    `json:"html_url"`
	Assets     []ghAsset `json:"assets"`
}

// gitHub answers for every host that the updater may ask.
type gitHub struct {
	releases []ghRelease
	files    map[string][]byte
	// instead answers in place of the paths it has.
	instead map[string]http.HandlerFunc

	mu    sync.Mutex
	asked []string
	auth  map[string]string

	address string
	trust   []byte
}

func newGitHub(t *testing.T) *gitHub {
	t.Helper()

	hub := &gitHub{files: map[string][]byte{}, instead: map[string]http.HandlerFunc{}, auth: map[string]string{}}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		DNSNames: []string{apiHost, "github.com", "*.githubusercontent.com", "elsewhere.example"},
	}

	certificate, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewUnstartedServer(hub)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{certificate}, PrivateKey: key}}}
	server.StartTLS()
	t.Cleanup(server.Close)

	hub.address = server.Listener.Addr().String()
	hub.trust = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate})

	return hub
}

func (h *gitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	asked := r.Host + r.URL.Path

	h.mu.Lock()
	h.asked = append(h.asked, asked)
	h.auth[asked] = r.Header.Get("Authorization")
	h.mu.Unlock()

	if answer := h.instead[asked]; answer != nil {
		answer(w, r)

		return
	}

	id := path.Base(r.URL.Path)

	switch {
	case asked == apiHost+listPath:
		w.Header().Set("Content-Type", "application/json")

		if err := json.NewEncoder(w).Encode(h.releases[:min(len(h.releases), listed)]); err != nil {
			panic(err)
		}
	case strings.HasPrefix(asked, apiHost+listPath+"/tags/"):
		index := slices.IndexFunc(h.releases, func(release ghRelease) bool { return release.Tag == id && !release.Draft })
		if index < 0 {
			http.NotFound(w, r)

			return
		}

		if err := json.NewEncoder(w).Encode(h.releases[index]); err != nil {
			panic(err)
		}
	case strings.HasPrefix(asked, apiHost+listPath+"/assets/") && r.Header.Get("Accept") == "application/octet-stream":
		http.Redirect(w, r, "https://"+filesHost+"/"+id, http.StatusFound)
	case r.Host == filesHost && h.files[id] != nil:
		_, _ = w.Write(h.files[id])
	default:
		http.NotFound(w, r)
	}
}

// release publishes files under a tag, and says nothing of checksums.
func (h *gitHub) release(tag string, files map[string][]byte) *ghRelease {
	release := ghRelease{Tag: tag, Page: "https://github.com/musher-dev/musher-cli/releases/tag/" + tag}

	for name, content := range files {
		id := int64(len(h.files) + 1)
		h.files[strconv.FormatInt(id, 10)] = content
		release.Assets = append(release.Assets, ghAsset{ID: id, Name: name, Size: len(content), URL: "https://github.com/x/" + name})
	}

	h.releases = append(h.releases, release)

	return &h.releases[len(h.releases)-1]
}

// publish makes a release as .goreleaser.yaml does, for the platform of the test.
func (h *gitHub) publish(t *testing.T, version string) *ghRelease {
	t.Helper()

	archive, slim := archiveName(version), "musher_"+version+"_"+runtime.GOOS+"_"+runtime.GOARCH+"_slim.tar.gz"
	files := map[string][]byte{archive: packed(t, newProgram+" "+version), slim: packed(t, "the slim program")}
	files["checksums.txt"] = []byte(sumLine(files[slim], slim) + sumLine(files[archive], archive))

	return h.release("v"+version, files)
}

func (h *gitHub) requests() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return slices.Clone(h.asked)
}

// tokens are what the requests carried, by what they asked for.
func (h *gitHub) tokens() map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return maps.Clone(h.auth)
}

func archiveName(version string) string {
	name := "musher_" + version + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		return name + ".zip"
	}

	return name + ".tar.gz"
}

func programName() string {
	if runtime.GOOS == "windows" {
		return "musher.exe"
	}

	return "musher"
}

func sumLine(content []byte, name string) string {
	sum := sha256.Sum256(content)

	return hex.EncodeToString(sum[:]) + "  " + name + "\n"
}

// packed is an archive of the platform's kind that holds a program among other files.
func packed(t *testing.T, program string) []byte {
	t.Helper()

	return archiveWith(t, []string{"README.md", "completions/_musher", programName()}, program)
}

func archiveWith(t *testing.T, names []string, content string) []byte {
	t.Helper()

	var (
		buffer bytes.Buffer
		errs   []error
	)

	if runtime.GOOS == "windows" {
		files := zip.NewWriter(&buffer)

		for _, name := range names {
			file, err := files.Create(name)
			if err != nil {
				t.Fatal(err)
			}

			_, err = io.WriteString(file, content)
			errs = append(errs, err)
		}

		errs = append(errs, files.Close())
	} else {
		zipped := gzip.NewWriter(&buffer)
		files := tar.NewWriter(zipped)

		for _, name := range names {
			errs = append(errs, files.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}))
			_, err := io.WriteString(files, content)
			errs = append(errs, err)
		}

		errs = append(errs, files.Close(), zipped.Close())
	}

	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}

	return buffer.Bytes()
}

// program is an installed copy of musher, which is this test binary.
type program struct {
	path    string
	dir     string
	version string
	env     []string
}

func install(t *testing.T, hub *gitHub, version string) *program {
	t.Helper()

	// What the test published is ready now. The server reads it after it takes the lock.
	hub.mu.Lock()
	defer hub.mu.Unlock()

	dir := t.TempDir()
	installed := &program{dir: dir, path: filepath.Join(dir, "bin", programName()), version: version}

	if err := os.Mkdir(filepath.Dir(installed.path), 0o755); err != nil {
		t.Fatal(err)
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// Windows deletes no link to a program that runs, and this one runs.
	if runtime.GOOS == "windows" || os.Link(self, installed.path) != nil {
		copyFile(t, self, installed.path)
	}

	for _, name := range []string{"CONFIG_HOME", "DATA_HOME", "STATE_HOME", "CACHE_HOME", "RUNTIME_DIR"} {
		installed.env = append(installed.env, "MUSHER_"+name+"="+filepath.Join(dir, name))
	}

	installed.env = append(installed.env, "HOME="+dir, "MUSHER_API_URL=http://127.0.0.1:1", "CI=", "GITHUB_TOKEN=",
		"MUSHER_UPDATE_DISABLED=", "MUSHER_JSON=", "SUDO_USER=", "NO_COLOR=1", programVersion+"="+version,
		gitHubAddress+"="+hub.address, gitHubTrust+"="+string(hub.trust))

	return installed
}

func copyFile(t *testing.T, from, onto string) {
	t.Helper()

	source, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()

	target, err := os.OpenFile(onto, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	_, err = io.Copy(target, source)
	if err = errors.Join(err, target.Close()); err != nil {
		t.Fatal(err)
	}
}

// ran is what a run of the program came to.
type ran struct {
	code           int
	stdout, stderr string
	// installed is the program's file after it: "" when it is still the old one.
	installed string
}

func (p *program) run(t *testing.T, args ...string) ran {
	t.Helper()

	var stdout, stderr bytes.Buffer

	cmd := exec.CommandContext(t.Context(), p.path, append([]string{"--no-color"}, args...)...)
	cmd.Env = append(os.Environ(), p.env...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if err := cmd.Run(); err != nil {
		var ended *exec.ExitError
		if !errors.As(err, &ended) {
			t.Fatal(err)
		}
	}

	result := ran{code: cmd.ProcessState.ExitCode(), stdout: stdout.String(), stderr: stderr.String()}

	info, err := os.Stat(p.path)
	if err != nil {
		t.Fatalf("no program is left: %v, stderr %s", err, result.stderr)
	}

	if info.Size() < 1000 {
		content, err := os.ReadFile(p.path)
		if err != nil {
			t.Fatal(err)
		}

		result.installed = string(content)
	}

	return result
}

func (r *ran) String() string {
	return fmt.Sprintf("exit code %d\nstdout: %s\nstderr: %s\ninstalled: %q", r.code, r.stdout, r.stderr, r.installed)
}
