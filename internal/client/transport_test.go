package client_test

import (
	"context"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/client"
)

// TestCustomCA pins what a CA file does for the client and for the probe: what it
// holds is trusted beside the system's, and an unusable file is an error that names
// what is wrong with it.
func TestCustomCA(t *testing.T) {
	t.Parallel()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[],"meta":{}}`)
	}))
	t.Cleanup(server.Close)

	dir := t.TempDir()
	trusted, garbage, absent := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "bad.pem"), filepath.Join(dir, "absent.pem")

	for path, content := range map[string][]byte{
		trusted: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}),
		garbage: []byte("not a certificate"),
	} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for path, trusts := range map[string]bool{trusted: true, " " + trusted + " ": true, "": false} {
		httpClient, err := client.NewInstrumentedHTTPClient(path)
		if err != nil {
			t.Fatalf("%q: %v", path, err)
		}

		httpTransport, ok := httpClient.Transport.(*http.Transport)
		if !ok || httpTransport.TLSClientConfig.MinVersion != 0x0303 {
			t.Errorf("%q: the client does not ask for TLS 1.2", path)
		}

		api := client.NewWithHTTPClient(server.URL, "k", httpClient)
		client.SetRetryHooks(api, backoff.Policy{Tries: 1}, nil)

		if _, err := api.ListOrganizations(t.Context()); (err == nil) != trusts {
			t.Errorf("%q: request: %v, want trusted = %v", path, err, trusts)
		}

		if got := client.ProbeHealth(t.Context(), server.URL, path); got.Reachable != trusts {
			t.Errorf("%q: probe: %+v, want trusted = %v", path, got, trusts)
		}
	}

	for path, want := range map[string]struct{ request, probe string }{
		garbage: {
			"parse CA cert file " + strconv.Quote(garbage) + ": no certificates found",
			"custom CA bundle error: parse probe CA cert " + strconv.Quote(garbage) + ": no certificates found",
		},
		absent: {"read CA cert file " + strconv.Quote(absent) + ": ", "custom CA bundle error: read probe CA cert: "},
	} {
		if _, err := client.NewInstrumentedHTTPClient(path); err == nil || !strings.HasPrefix(err.Error(), want.request) {
			t.Errorf("request: %v, want %s", err, want.request)
		}

		if got := client.ProbeHealth(t.Context(), server.URL, path); !strings.HasPrefix(got.Error, want.probe) {
			t.Errorf("probe: %s, want %s", got.Error, want.probe)
		}
	}
}

// endless is a body that never ends, and counts what is read of it.
type endless struct{ read int }

func (e *endless) Read(into []byte) (int, error) {
	e.read += len(into)

	return len(into), nil
}

func (e *endless) Close() error { return nil }

// TestRequestIdentifiesItself pins what the public API is told of this program, and
// how much of a refusal's body is read before the next try.
func TestRequestIdentifiesItself(t *testing.T) {
	t.Parallel()

	var (
		sent   []http.Header
		bodies []*endless
	)

	api := apiMock(t, func(req *http.Request) (*http.Response, error) {
		sent = append(sent, req.Header.Clone())
		bodies = append(bodies, &endless{})

		return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: http.Header{}, Body: bodies[len(bodies)-1]}, nil
	})
	client.SetRetryHooks(api, backoff.Policy{Tries: 2}, func(context.Context, time.Duration) error { return nil })

	if _, err := api.ListOrganizations(t.Context()); err == nil {
		t.Fatal("no error")
	}

	if len(sent) != 2 || sent[0].Get("User-Agent") != "musher/"+buildinfo.Version {
		t.Fatalf("sent = %v", sent)
	}

	if id := sent[0].Get("X-Request-ID"); id == "" || id != sent[1].Get("X-Request-ID") {
		t.Errorf("request ids = %q, %q, want one for both tries", id, sent[1].Get("X-Request-ID"))
	}

	if bodies[0].read != 64<<10 {
		t.Errorf("read %d bytes of the first refusal, want 64 KiB", bodies[0].read)
	}
}
