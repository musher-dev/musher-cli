package runner

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/runner/api"
)

// refusing answers every request with one status, or with no answer when that is
// 0, and keeps when each came.
type refusing struct {
	status int

	mu sync.Mutex
	at []time.Time
}

func (r *refusing) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.at = append(r.at, time.Now())

	if r.status == 0 {
		return nil, errors.New("connection refused")
	}

	return &http.Response{StatusCode: r.status, Header: http.Header{}, Body: http.NoBody, Request: req}, nil
}

// waits are the times between the requests.
func (r *refusing) waits() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()

	between := []time.Duration{}
	for index := 1; index < len(r.at); index++ {
		between = append(between, r.at[index].Sub(r.at[index-1]))
	}

	return between
}

// wired is a fetcher and a builder as the commands get them, except that every
// request they make goes to transport.
func wired(t *testing.T, transport http.RoundTripper) (*Fetcher, *Builder) {
	t.Helper()

	environ := &Environment{APIURL: "https://api.test", Token: attemptTokenPrefix + "test", ScratchDir: t.TempDir()}
	log := slog.New(slog.DiscardHandler)

	fetcher, err := NewFetcher(environ, log)
	if err != nil {
		t.Fatal(err)
	}

	builder, err := NewBuilder(environ, "", nil, log)
	if err != nil {
		t.Fatal(err)
	}

	calls, err := api.NewClientWithResponses(environ.APIURL, api.WithHTTPClient(&http.Client{Transport: transport}))
	if err != nil {
		t.Fatal(err)
	}

	fetcher.Client.api, builder.Client.api = calls, calls
	fetcher.HTTP.Transport = transport

	return fetcher, builder
}

// TestRetryWaits pins how often runner mode tries and how long it waits between.
// It counts both on the clock, so it holds whatever computes them.
func TestRetryWaits(t *testing.T) {
	t.Parallel()

	const second = time.Second

	call := []time.Duration{second, 2 * second, 4 * second, 8 * second, 16 * second}
	transfer := []time.Duration{2 * second, 4 * second}

	for name, test := range map[string]struct {
		run  func(t *testing.T, fetcher *Fetcher, builder *Builder) error
		want []time.Duration
	}{
		"a call of fetch-source": {func(t *testing.T, fetcher *Fetcher, _ *Builder) error {
			t.Helper()

			_, err := fetcher.Client.SourceSnapshotAssignment(t.Context(), uuid.New())

			return err
		}, call},
		"a call of build": {func(t *testing.T, _ *Fetcher, builder *Builder) error {
			t.Helper()

			_, err := builder.Client.GrantPushAccess(t.Context(), uuid.New())

			return err
		}, call},
		"log lines": {func(t *testing.T, _ *Fetcher, builder *Builder) error {
			t.Helper()

			_, err := builder.Client.CreateLogLines(t.Context(), uuid.New(), api.CreateBuildLogLinesRequest{})

			return err
		}, call},
		"the download from the forge": {func(t *testing.T, fetcher *Fetcher, _ *Builder) error {
			t.Helper()

			_, _, err := fetcher.download(t.Context(), &SnapshotAssignment{FullName: "a/b"}, filepath.Join(t.TempDir(), "archive"))

			return err
		}, transfer},
		"the upload to storage": {func(t *testing.T, fetcher *Fetcher, _ *Builder) error {
			t.Helper()

			path := filepath.Join(t.TempDir(), "archive")
			if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}

			url := "https://storage.test/archive"

			return fetcher.upload(t.Context(), &api.ArchiveUploadResponse{UploadUrl: &url}, path, 1)
		}, transfer},
	} {
		for trouble, status := range map[string]int{"no answer": 0, "unavailable": http.StatusServiceUnavailable} {
			t.Run(name+", "+trouble, func(t *testing.T) {
				t.Parallel()

				synctest.Test(t, func(t *testing.T) {
					transport := &refusing{status: status}
					fetcher, builder := wired(t, transport)

					if err := test.run(t, fetcher, builder); err == nil {
						t.Error("no error after the last try")
					}

					if got := transport.waits(); !slices.Equal(got, test.want) {
						t.Errorf("waits = %v, want %v", got, test.want)
					}
				})
			})
		}
	}
}

// TestRetryPolicies pins the longest waits too, which so few tries never pass.
func TestRetryPolicies(t *testing.T) {
	t.Parallel()

	fetcher, builder := wired(t, &refusing{})

	for name, test := range map[string]struct{ got, want RetryPolicy }{
		"a call of fetch-source": {fetcher.Client.retry, RetryPolicy{Attempts: 6, Base: time.Second, Max: 16 * time.Second}},
		"a call of build":        {builder.Client.retry, RetryPolicy{Attempts: 6, Base: time.Second, Max: 16 * time.Second}},
		"a transfer":             {fetcher.Retry, RetryPolicy{Attempts: 3, Base: 2 * time.Second, Max: 8 * time.Second}},
	} {
		if test.got != test.want {
			t.Errorf("%s: %+v, want %+v", name, test.got, test.want)
		}
	}
}
