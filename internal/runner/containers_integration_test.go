//go:build integration

package runner_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/build/guest"
)

// The registry production runs (infra services/zot, upstream 2.1.23) and the
// buildkitd the guest runs, both by digest.
const (
	zotImage      = "ghcr.io/project-zot/zot-linux-amd64:v2.1.23@sha256:b68f727fe35c1eb45b2ae91519dfb0e33192d69b5104882c3e7809b7146c4a02"
	buildkitImage = "moby/buildkit:v0.34.1@sha256:99368f3e46177c6405b9740e4461d91cee004128daeecca78d4ceac50ec1da5c"
)

// requireDocker skips a test where docker does not run. In CI it fails it: a
// skip there reads as a pass, and nobody would learn that nothing was proved.
//
// It also pulls what the tests run. Call it before t.Parallel, so that no pull
// competes with a push whose timing another test measures.
func requireDocker(t *testing.T) {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), "docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput()
	if err != nil {
		reason := fmt.Sprintf("docker is unavailable (%v: %s); this test runs containers", err, strings.TrimSpace(string(out)))
		if os.Getenv("CI") != "" {
			t.Fatal(reason)
		}

		t.Skip(reason)
	}

	images := []string{zotImage, buildkitImage}
	errs := make([]error, len(images))

	var wg sync.WaitGroup

	for i, image := range images {
		wg.Go(func() {
			if exec.CommandContext(t.Context(), "docker", "image", "inspect", image).Run() == nil {
				return
			}

			if out, err := exec.CommandContext(t.Context(), "docker", "pull", "--quiet", image).CombinedOutput(); err != nil {
				errs[i] = fmt.Errorf("docker pull %s: %w\n%s", image, err, out)
			}
		})
	}

	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// startZot runs a zot that lets in whom access says ("auth" and
// "accessControl" of its http section), with files beside its configuration in
// /etc/zot-test. It returns zot's address (127.0.0.1:<port>) once zot refuses
// an anonymous request with a challenge of the scheme.
func startZot(t *testing.T, scheme string, access map[string]any, files map[string]string) string {
	t.Helper()

	httpSection := map[string]any{"address": "0.0.0.0", "port": "5000", "compat": []string{"docker2s2"}}
	maps.Copy(httpSection, access)

	// The shape infra's entrypoint renders, with local storage for the bucket.
	config, err := json.Marshal(map[string]any{
		"distSpecVersion": "1.1.1",
		"http":            httpSection,
		"storage":         map[string]any{"rootDirectory": "/var/lib/registry", "dedupe": false, "gc": false},
		"log":             map[string]any{"level": "info"},
		"extensions": map[string]any{
			"metrics": map[string]any{"enable": true, "prometheus": map[string]any{"path": "/metrics"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	dir := worldReadableDir(t)
	writeFile(t, filepath.Join(dir, "config.json"), string(config))

	for name, content := range files {
		writeFile(t, filepath.Join(dir, name), content)
	}

	name := "musher-test-zot-" + randomHex(4)
	dockerRun(t, name, "-p", "127.0.0.1::5000", "-v", dir+":/etc/zot-test:ro", zotImage, "serve", "/etc/zot-test/config.json")

	addr, _, _ := strings.Cut(strings.TrimSpace(docker(t, "port", name, "5000/tcp")), "\n")

	waitFor(t, 60*time.Second, "zot to answer /v2/ with a "+scheme+" challenge", func() bool {
		resp, err := http.Get("http://" + addr + "/v2/") //nolint:noctx // a readiness probe
		if err != nil {
			return false
		}

		_ = resp.Body.Close()

		return resp.StatusCode == http.StatusUnauthorized && strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), scheme+" ")
	}, func() string { return docker(t, "logs", name) })

	return addr
}

// startBuildkitd runs the guest's buildkitd on the host network, where it
// reaches registryHost (localhost:<port>) over plain HTTP, and returns its
// address and its container's name once it lists its workers.
func startBuildkitd(t *testing.T, registryHost string) (addr, name string) {
	t.Helper()

	addr = "tcp://127.0.0.1:" + port(listenClosed(t))
	name = "musher-test-buildkitd-" + randomHex(4)

	dir := worldReadableDir(t)
	writeFile(t, filepath.Join(dir, "buildkitd.toml"), fmt.Sprintf("[registry.%q]\n  http = true\n  insecure = true\n", registryHost))

	dockerRun(t, name, "--privileged", "--network", "host", "-v", dir+":/etc/buildkit-test:ro",
		buildkitImage, "--addr", addr, "--config", "/etc/buildkit-test/buildkitd.toml")

	waitFor(t, 60*time.Second, "buildkitd to list its workers", func() bool {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()

		workers, err := guest.ProbeWorkers(ctx, addr)

		return err == nil && len(workers) > 0
	}, func() string { return docker(t, "logs", name) })

	return addr, name
}

func docker(t *testing.T, args ...string) string {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}

	return string(out)
}

// dockerRun starts a detached container that the test removes.
func dockerRun(t *testing.T, name string, args ...string) {
	t.Helper()

	t.Cleanup(func() {
		_ = exec.CommandContext(context.WithoutCancel(t.Context()), "docker", "rm", "--force", "--volumes", name).Run()
	})

	docker(t, append([]string{"run", "--detach", "--name", name}, args...)...)
}

func waitFor(t *testing.T, limit time.Duration, what string, ready func() bool, diagnose func() string) {
	t.Helper()

	deadline := time.Now().Add(limit)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s\n%s", what, diagnose())
		}

		time.Sleep(250 * time.Millisecond)
	}
}

func listen(t *testing.T) net.Listener {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	return ln
}

// listenClosed returns a free loopback port's listener, already closed, for a
// process outside the test to bind.
func listenClosed(t *testing.T) net.Listener {
	t.Helper()

	ln := listen(t)
	if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}

	return ln
}

func port(ln net.Listener) string {
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}

// worldReadableDir is a directory a container's user can read when it is
// bind-mounted.
func worldReadableDir(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
