package runner

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/runner/api"
)

type roundTrip func(req *http.Request) (*http.Response, error)

func (r roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return r(req) }

// TestCallIdentifiesItself pins what the runner API is told of this program. It
// gets no request id, unlike the public API.
func TestCallIdentifiesItself(t *testing.T) {
	t.Parallel()

	var sent http.Header

	client, err := NewClient("https://api.test", "token", &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		sent = req.Header.Clone()

		return &http.Response{StatusCode: http.StatusTeapot, Header: http.Header{}, Body: http.NoBody}, nil
	})}, backoff.RunnerCall)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.GrantPushAccess(t.Context(), uuid.New()); err == nil {
		t.Fatal("no error")
	}

	if got, want := sent.Get("User-Agent"), "musher-runner/"+buildinfo.Version; got != want {
		t.Errorf("User-Agent = %q, want %q", got, want)
	}

	if got := sent.Values("X-Request-ID"); len(got) != 0 {
		t.Errorf("X-Request-ID = %q, want none", got)
	}
}

// TestCallReadsAProblem pins how a refusal of the runner API reads: only the last
// part of the type is taken, a trace is read from the body alone, and a document
// counts whatever its Content-Type. One that cannot be read is no refusal when it
// says that it is JSON, because the generated client reads that itself.
func TestCallReadsAProblem(t *testing.T) {
	t.Parallel()

	const problemJSON, html = "application/problem+json", "text/html"

	for _, test := range []struct {
		contentType, body, want string
		unread                  bool
	}{
		{problemJSON, `{"type":"https://x/errors/not-ready","title":"T","detail":"Wait","traceId":"t1"}`, ": not-ready, Wait, trace t1", false},
		{html, `{"type":"https://x/errors/not-ready","title":"T","detail":"Wait"}`, ": not-ready, Wait", false},
		{problemJSON, `{"type":"about:blank","detail":" Wait "}`, ": about:blank,  Wait ", false},
		{problemJSON, `{"type":"https://x/errors/not-ready/"}`, "", false},
		{problemJSON, `{"type":"https://x/errors/a?b=c"}`, ": a?b=c", false},
		{html, `{"type":7,"detail":"Wait"}`, "", false},
		{html, `<html>`, "", false},
		{html, ``, "", false},
		{problemJSON, `<html>`, "", true},
		{problemJSON, ``, "", true},
	} {
		client, err := NewClient("https://api.test", "token", &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			header := http.Header{"Content-Type": {test.contentType}, "X-Trace-Id": {"from-header"}}

			return &http.Response{StatusCode: http.StatusTeapot, Header: header, Body: io.NopCloser(strings.NewReader(test.body))}, nil
		})}, backoff.Policy{Tries: 1})
		if err != nil {
			t.Fatal(err)
		}

		_, err = client.GrantPushAccess(t.Context(), uuid.New())

		var refused *APIError
		if errors.As(err, &refused) == test.unread || err == nil {
			t.Errorf("%s as %s: %v, want unread = %v", test.body, test.contentType, err, test.unread)
		}

		if want := string(OpGrantPushAccess) + ": HTTP 418" + test.want; refused != nil && refused.Error() != want {
			t.Errorf("%s as %s: %v, want %s", test.body, test.contentType, err, want)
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

// TestAnswersAreReadToALimit pins how much is read of an answer that nobody needs.
func TestAnswersAreReadToALimit(t *testing.T) {
	t.Parallel()

	answer := func(body *endless) *http.Client {
		return &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: body}, nil
		})}
	}

	stored, asked := &endless{}, &endless{}

	path := filepath.Join(t.TempDir(), "archive")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	url := "https://storage.test/archive"

	fetcher := &Fetcher{HTTP: answer(stored)}
	if err := fetcher.upload(t.Context(), &api.ArchiveUploadResponse{UploadUrl: &url}, path, 1); err != nil {
		t.Error(err)
	}

	if _, err := (&SelfTest{}).get(t.Context(), answer(asked), url); err != nil {
		t.Error(err)
	}

	if stored.read != 64<<10 || asked.read != 64<<10 {
		t.Errorf("read %d and %d bytes, want 64 KiB of each", stored.read, asked.read)
	}
}
