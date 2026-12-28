package runner

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
// counts whatever its Content-Type. One that cannot be read leaves the status.
func TestCallReadsAProblem(t *testing.T) {
	t.Parallel()

	const problemJSON, html = "application/problem+json", "text/html"

	for _, test := range []struct {
		contentType, body, want string
	}{
		{problemJSON, `{"type":"https://x/errors/not-ready","title":"T","detail":"Wait","traceId":"t1"}`, ": not-ready, Wait, trace t1"},
		{html, `{"type":"https://x/errors/not-ready","title":"T","detail":"Wait"}`, ": not-ready, Wait"},
		{problemJSON, `{"type":"about:blank","detail":" Wait "}`, ": about:blank,  Wait "},
		{problemJSON, `{"type":"https://x/errors/not-ready/"}`, ""},
		{problemJSON, `{"type":"https://x/errors/a?b=c"}`, ": a?b=c"},
		{html, `{"type":7,"detail":"Wait"}`, ""},
		{html, `<html>`, ""},
		{html, ``, ""},
		{problemJSON, `<html>`, ""},
		{problemJSON, ``, ""},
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
		if want := string(OpGrantPushAccess) + ": HTTP 418" + test.want; !errors.As(err, &refused) || refused.Error() != want {
			t.Errorf("%s as %s: %v, want %s", test.body, test.contentType, err, want)
		}
	}
}

// TestUnreadableRefusalsAreJudgedByTheirStatus: a proxy or a broken server can send
// anything under the name of JSON, and its status still says whether to stop.
func TestUnreadableRefusalsAreJudgedByTheirStatus(t *testing.T) {
	t.Parallel()

	for status, want := range map[int]struct {
		calls  int
		fenced bool
	}{
		http.StatusBadRequest:          {1, false},
		http.StatusUnauthorized:        {1, true},
		http.StatusNotFound:            {1, true},
		http.StatusUnprocessableEntity: {1, false},
		http.StatusTooManyRequests:     {3, false},
		http.StatusInternalServerError: {3, false},
		http.StatusServiceUnavailable:  {3, false},
	} {
		for name, send := range map[string]func(client *Client) error{
			"push access": func(client *Client) error {
				_, err := client.GrantPushAccess(t.Context(), uuid.New())

				return err
			},
			"assignment": func(client *Client) error {
				_, err := client.ImageBuildAssignment(t.Context(), uuid.New())

				return err
			},
		} {
			for _, body := range []string{"", "<html>", `{"type":"/errors/x"`, `{"type":7}`} {
				calls := 0

				client, err := NewClient("https://api.test", "token", &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
					calls++

					header := http.Header{"Content-Type": {"application/problem+json"}}

					return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}, backoff.Policy{Tries: 3})
				if err != nil {
					t.Fatal(err)
				}

				client.sleep = func(context.Context, time.Duration) error { return nil }

				var refused *APIError

				err = send(client)
				if calls != want.calls || IsFenced(err) != want.fenced || errors.As(err, &refused) == want.fenced {
					t.Errorf("%s: %d with %q: %d calls and %v, want %d calls and fenced = %v", name, status, body, calls, err, want.calls, want.fenced)
				}
			}
		}
	}
}

// endless is a body that never ends, and counts what is read of it.
type endless struct{ read int }

func (e *endless) Read(into []byte) (int, error) {
	if e.read > 1<<20 {
		return 0, errors.New("nothing stops reading")
	}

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

	stored, asked, refused := &endless{}, &endless{}, &endless{}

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

	client, err := NewClient("https://api.test", "token", &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: refused}, nil
	})}, backoff.Policy{Tries: 1})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.GrantPushAccess(t.Context(), uuid.New()); !IsFenced(err) {
		t.Errorf("a refusal without an end: %v", err)
	}

	if stored.read != 64<<10 || asked.read != 64<<10 || refused.read != 64<<10 {
		t.Errorf("read %d, %d and %d bytes, want 64 KiB of each", stored.read, asked.read, refused.read)
	}
}
