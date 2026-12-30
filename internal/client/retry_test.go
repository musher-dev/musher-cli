package client_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/client"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/observability"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// sleepRecorder captures backoff waits instead of performing them, so the
// retry ladder can be asserted without spending real time.
type sleepRecorder struct {
	mu    sync.Mutex
	calls []time.Duration
	err   error
}

func (s *sleepRecorder) sleep(ctx context.Context, delay time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.calls = append(s.calls, delay)

	if s.err != nil {
		return s.err
	}

	if err := ctx.Err(); err != nil {
		return repoerrors.Errorf("backoff aborted: %w", err)
	}

	return nil
}

func (s *sleepRecorder) recorded() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]time.Duration(nil), s.calls...)
}

// retryClient returns a client whose backoff is deterministic (no jitter) and
// whose sleeps are recorded rather than performed.
func retryClient(baseURL string, attempts int) (*client.Client, *sleepRecorder) {
	rec := &sleepRecorder{}
	created := client.NewWithHTTPClient(baseURL, "key", ownHTTPClient())

	client.SetRetryHooks(created, backoff.Policy{
		Tries: attempts,
		Base:  10 * time.Millisecond,
		Max:   100 * time.Millisecond,

		MaxAsked: time.Minute,
	}, rec.sleep)

	return created, rec
}

// TestNewClientBackoff: the numbers themselves are held by internal/backoff.
func TestNewClientBackoff(t *testing.T) {
	t.Parallel()

	if got := client.Backoff(client.New("https://api.test", "k")); got != backoff.Request {
		t.Errorf("new clients use %+v, want %+v", got, backoff.Request)
	}
}

func TestParseRetryAfter(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.August, 5, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		header string
		want   time.Duration
	}{
		{"empty", "", 0},
		{"seconds", "5", 5 * time.Second},
		{"seconds with padding", "  30  ", 30 * time.Second},
		{"zero seconds", "0", 0},
		{"more seconds than a duration holds", "99999999999999", 9223372036 * time.Second},
		{"negative seconds", "-5", 0},
		{"http date in the future", "Wed, 05 Aug 2026 12:00:30 GMT", 30 * time.Second},
		{"http date in the past", "Wed, 05 Aug 2026 11:59:30 GMT", 0},
		{"http date equal to now", "Wed, 05 Aug 2026 12:00:00 GMT", 0},
		{"garbage", "soon", 0},
		{"float seconds are not delta-seconds", "1.5", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := client.ParseRetryAfter(tt.header, now); got != tt.want {
				t.Errorf("ParseRetryAfter(%q) = %v, want %v", tt.header, got, tt.want)
			}
		})
	}
}

func TestIsRetryableStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status int
		want   bool
	}{
		{http.StatusRequestTimeout, true},
		{http.StatusTooManyRequests, true},
		{http.StatusInternalServerError, true},
		{http.StatusBadGateway, true},
		{http.StatusServiceUnavailable, true},
		{http.StatusGatewayTimeout, true},
		{http.StatusOK, false},
		{http.StatusCreated, false},
		{http.StatusBadRequest, false},
		{http.StatusUnauthorized, false},
		{http.StatusForbidden, false},
		{http.StatusNotFound, false},
		{http.StatusConflict, false},
		{http.StatusUnprocessableEntity, false},
		{http.StatusNotImplemented, false},
		{http.StatusInsufficientStorage, false},
	}

	for _, tt := range tests {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			t.Parallel()

			if got := client.IsRetryableStatus(tt.status); got != tt.want {
				t.Errorf("IsRetryableStatus(%d) = %v, want %v", tt.status, got, tt.want)
			}
		})
	}
}

func TestIsWrite(t *testing.T) {
	t.Parallel()

	for method, want := range map[string]bool{
		http.MethodGet: false, http.MethodHead: false, "get": false,
		http.MethodPost: true, http.MethodPut: true, http.MethodPatch: true, http.MethodDelete: true,
	} {
		if got := client.IsWrite(method); got != want {
			t.Errorf("IsWrite(%q) = %v, want %v", method, got, want)
		}
	}
}

func TestRetryOnRetryableStatuses(t *testing.T) {
	t.Parallel()

	for _, status := range []int{408, 429, 500, 502, 503, 504} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()

			var calls int

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++

				if calls == 1 {
					w.WriteHeader(status)

					return
				}

				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"data":[{"id":"org-1","name":"A"}],"meta":{}}`)
			}))
			defer srv.Close()

			created, rec := retryClient(srv.URL, 4)

			orgs, err := created.ListOrganizations(t.Context())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(orgs) != 1 {
				t.Errorf("orgs = %+v, want the retried success", orgs)
			}

			if calls != 2 {
				t.Errorf("server calls = %d, want 2", calls)
			}

			if slept := rec.recorded(); len(slept) != 1 || slept[0] != 10*time.Millisecond {
				t.Errorf("sleeps = %v, want one base delay", slept)
			}
		})
	}
}

func TestNoRetryOnTerminalStatuses(t *testing.T) {
	t.Parallel()

	for _, status := range []int{400, 401, 403, 404, 409, 422, 501} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()

			var calls int

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++

				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"detail":"nope"}`)
			}))
			defer srv.Close()

			created, rec := retryClient(srv.URL, 4)

			if _, err := created.ListOrganizations(t.Context()); err == nil {
				t.Fatal("expected an error")
			}

			if calls != 1 {
				t.Errorf("server calls = %d, want exactly 1 for a terminal status", calls)
			}

			if slept := rec.recorded(); len(slept) != 0 {
				t.Errorf("sleeps = %v, want none", slept)
			}
		})
	}
}

func TestRetryExhaustionReturnsLastResponse(t *testing.T) {
	t.Parallel()

	var calls int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++

		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"type":"`+problemType+`rate-limit-exceeded","detail":"too many requests"}`)
	}))
	defer srv.Close()

	created, rec := retryClient(srv.URL, 4)

	_, err := created.ListOrganizations(t.Context())
	if err == nil {
		t.Fatal("expected an error after retries are exhausted")
	}

	if calls != 4 {
		t.Errorf("server calls = %d, want 4 (the full attempt budget)", calls)
	}

	if slept := rec.recorded(); len(slept) != 3 {
		t.Errorf("sleeps = %v, want 3", slept)
	}

	var statusErr *client.HTTPStatusError
	if !errors.As(err, &statusErr) {
		t.Fatalf("error = %v, want *HTTPStatusError", err)
	}

	if statusErr.ExitCode() != repoerrors.ExitRateLimited {
		t.Errorf("exit code = %d, want %d", statusErr.ExitCode(), repoerrors.ExitRateLimited)
	}

	if statusErr.Detail != "too many requests" {
		t.Errorf("detail = %q, want the final problem document", statusErr.Detail)
	}
}

func TestRetryBackoffLadder(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	created, rec := retryClient(srv.URL, 4)

	if _, err := created.ListOrganizations(t.Context()); err == nil {
		t.Fatal("expected an error")
	}

	want := []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 40 * time.Millisecond}

	got := rec.recorded()
	if len(got) != len(want) {
		t.Fatalf("sleeps = %v, want %v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sleep[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestRetryHonorsRetryAfter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		header func() string
		want   time.Duration
	}{
		{
			name:   "delta seconds",
			header: func() string { return "3" },
			want:   3 * time.Second,
		},
		{
			name:   "http date",
			header: func() string { return time.Now().Add(30 * time.Second).UTC().Format(http.TimeFormat) },
			want:   30 * time.Second,
		},
		{
			name:   "past http date is ignored",
			header: func() string { return time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat) },
			want:   10 * time.Millisecond,
		},
		{
			name:   "absent header falls back to the ladder",
			header: func() string { return "" },
			want:   10 * time.Millisecond,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var calls int

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++

				if calls == 1 {
					if value := tt.header(); value != "" {
						w.Header().Set("Retry-After", value)
					}

					w.WriteHeader(http.StatusTooManyRequests)

					return
				}

				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"data":[],"meta":{}}`)
			}))
			defer srv.Close()

			created, rec := retryClient(srv.URL, 4)

			if _, err := created.ListOrganizations(t.Context()); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			slept := rec.recorded()
			if len(slept) != 1 {
				t.Fatalf("sleeps = %v, want 1", slept)
			}

			// A date has whole seconds, and some of the wait passes on the way here.
			if early := tt.want - slept[0]; early < 0 || early > 0 && (tt.name != "http date" || early > 5*time.Second) {
				t.Errorf("sleep = %v, want %v", slept[0], tt.want)
			}
		})
	}
}

// askedToWait answers every request with 429 and one Retry-After.
type askedToWait struct {
	seconds string
	calls   int
}

func (a *askedToWait) RoundTrip(req *http.Request) (*http.Response, error) {
	a.calls++

	resp := testutil.JSONResponse(http.StatusTooManyRequests, `{"detail":"too many requests"}`)
	resp.Header.Set("Retry-After", a.seconds)
	resp.Request = req

	return resp, nil
}

// TestRetryAfterOnTheClock holds what a person waits for, with the policy and the
// sleep that commands use.
func TestRetryAfterOnTheClock(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		seconds  string
		deadline time.Duration // of the command, or 0
		cancel   time.Duration // when it is stopped, or 0
		calls    int
		waited   time.Duration
		want     error
	}{
		"the longest that is waited for": {seconds: "60", calls: 4, waited: 3 * time.Minute},
		"a second more":                  {seconds: "61", calls: 1},
		"a day":                          {seconds: "86400", calls: 1},
		"more than the command has":      {seconds: "30", deadline: 20 * time.Second, calls: 1, want: context.DeadlineExceeded},
		"stopped while it waits":         {seconds: "30", cancel: 5 * time.Second, calls: 1, waited: 5 * time.Second, want: context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				if test.deadline > 0 {
					ctx, cancel = context.WithTimeout(ctx, test.deadline)
					defer cancel()
				}

				if test.cancel > 0 {
					time.AfterFunc(test.cancel, cancel)
				}

				busy := &askedToWait{seconds: test.seconds}
				started := time.Now()

				_, err := client.NewWithHTTPClient("https://api.test", "k", &http.Client{Transport: busy}).ListOrganizations(ctx)

				if busy.calls != test.calls || time.Since(started) != test.waited {
					t.Errorf("%d calls in %s, want %d in %s", busy.calls, time.Since(started), test.calls, test.waited)
				}

				if test.want != nil {
					if !errors.Is(err, test.want) {
						t.Errorf("error = %v, want %v", err, test.want)
					}

					return
				}

				var statusErr *client.HTTPStatusError
				if !errors.As(err, &statusErr) || statusErr.Status != http.StatusTooManyRequests || statusErr.Detail != "too many requests" {
					t.Fatalf("error = %v, want the answer itself", err)
				}

				if asked := statusErr.RetryAfter.Seconds(); strconv.FormatFloat(asked, 'f', -1, 64) != test.seconds {
					t.Errorf("RetryAfter = %vs, want %ss", asked, test.seconds)
				}
			})
		})
	}
}

// TestRetryAfterIsLogged: the log is what says why nothing happens for a while.
func TestRetryAfterIsLogged(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var logged strings.Builder

		ctx := observability.WithLogger(t.Context(), slog.New(slog.NewTextHandler(&logged, nil)))
		api := client.NewWithHTTPClient("https://api.test", "k", &http.Client{Transport: &askedToWait{seconds: "60"}})

		if _, err := api.ListOrganizations(ctx); err == nil {
			t.Fatal("no error")
		}

		if got := strings.Count(logged.String(), "wait_ms=60000"); got != 3 {
			t.Errorf("log = %q, want each of 3 waits", logged.String())
		}
	})
}

func TestRetryRewindsRequestBody(t *testing.T) {
	t.Parallel()

	var (
		mu       sync.Mutex
		received []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)

		mu.Lock()

		received = append(received, string(body))
		attempt := len(received)

		mu.Unlock()

		if attempt == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"org-1","name":"A"}`)
	}))
	defer srv.Close()

	created, _ := retryClient(srv.URL, 4)

	org, err := client.PostJSON(t.Context(), created, []string{"v1", "organizations"},
		map[string]string{"name": "A"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if org.ID != "org-1" {
		t.Errorf("id = %q, want org-1", org.ID)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(received) != 2 {
		t.Fatalf("server saw %d attempts, want 2", len(received))
	}

	for i, body := range received {
		if body != `{"name":"A"}` {
			t.Errorf("attempt %d body = %q, want the rewound payload", i+1, body)
		}
	}
}

// TestWriteWaitsForItsOwnFirstAttempt: when an answer is lost the first attempt
// may still be running, and the platform says so until it can replay the answer.
func TestWriteWaitsForItsOwnFirstAttempt(t *testing.T) {
	t.Parallel()

	const problem = `{"type": "https://api.musher.dev/errors/%s", "status": 409, "detail": "still here"}`

	var keys []string

	answers := []string{"idempotency-in-progress", "idempotency-in-progress", "resource-conflict"}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug := answers[len(keys)]
		keys = append(keys, r.Header.Get("Idempotency-Key"))

		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusConflict)
		fmt.Fprintf(w, problem, slug)
	}))
	defer srv.Close()

	created, rec := retryClient(srv.URL, 4)

	_, err := client.PostJSON(t.Context(), created, []string{"v1", "deployments"}, map[string]string{"name": "web"})

	// Any other conflict is an answer, and it still has its text.
	if prob := client.ProblemOf(err); prob == nil || prob.Slug() != client.SlugResourceConflict || prob.Detail != "still here" {
		t.Fatalf("error = %v, want the conflict", err)
	}

	if len(keys) != 3 || keys[0] == "" || keys[0] != keys[1] || keys[1] != keys[2] {
		t.Errorf("keys = %q, want one key for all 3 attempts", keys)
	}

	if slept := rec.recorded(); len(slept) != 2 {
		t.Errorf("sleeps = %v, want 2", slept)
	}
}

func TestRetryOnTransportError(t *testing.T) {
	t.Parallel()

	t.Run("GET retries then fails", func(t *testing.T) {
		t.Parallel()

		addr := droppingServerURL(t) // Every attempt is a transport error.

		created, rec := retryClient(addr, 3)

		_, err := created.ListOrganizations(t.Context())
		if err == nil {
			t.Fatal("expected a transport error")
		}

		var reqErr *client.RequestError
		if !errors.As(err, &reqErr) {
			t.Fatalf("error = %v, want *RequestError", err)
		}

		if slept := rec.recorded(); len(slept) != 2 {
			t.Errorf("sleeps = %v, want 2 (3 attempts)", slept)
		}
	})

	t.Run("POST retries with its key", func(t *testing.T) {
		t.Parallel()

		addr := droppingServerURL(t)

		created, rec := retryClient(addr, 3)

		if _, err := client.PostJSON(t.Context(), created, []string{"v1", "x"}, map[string]string{"a": "b"}); err == nil {
			t.Fatal("expected a transport error")
		}

		if slept := rec.recorded(); len(slept) != 2 {
			t.Errorf("sleeps = %v, want 2 (3 attempts)", slept)
		}
	})
}

func TestRetryStopsWhenDelayExceedsDeadline(t *testing.T) {
	t.Parallel()

	var calls int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++

		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	rec := &sleepRecorder{}
	created := client.NewWithHTTPClient(srv.URL, "key", ownHTTPClient())

	// A 5m backoff cannot fit in a 1m budget: sleeping would guarantee a
	// timeout, so the client must fail immediately instead.
	client.SetRetryHooks(created, backoff.Policy{
		Tries: 4,
		Base:  5 * time.Minute,
		Max:   10 * time.Minute,
	}, rec.sleep)

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	_, err := created.ListOrganizations(ctx)
	if err == nil {
		t.Fatal("expected an error")
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want a deadline-flavored failure", err)
	}

	if !strings.Contains(err.Error(), "exceeds the remaining timeout") {
		t.Errorf("error = %q, want it to explain the abandoned backoff", err.Error())
	}

	if slept := rec.recorded(); len(slept) != 0 {
		t.Errorf("sleeps = %v, want none — the client must not sleep into a certain failure", slept)
	}

	if calls != 1 {
		t.Errorf("server calls = %d, want 1", calls)
	}
}

func TestRetryAbortsOnContextCancellation(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(t.Context())

	rec := &sleepRecorder{err: context.Canceled}
	created := client.NewWithHTTPClient(srv.URL, "key", ownHTTPClient())

	client.SetRetryHooks(created, backoff.Policy{
		Tries: 4,
		Base:  10 * time.Millisecond,
		Max:   time.Second,
	}, func(sleepCtx context.Context, delay time.Duration) error {
		cancel() // The user hits Ctrl-C while the client is backing off.

		return rec.sleep(sleepCtx, delay)
	})

	_, err := created.ListOrganizations(ctx)
	if err == nil {
		t.Fatal("expected an error")
	}

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}

	if slept := rec.recorded(); len(slept) != 1 {
		t.Errorf("sleeps = %v, want the backoff to abort after the first wait", slept)
	}
}

// droppingServerURL starts a server that accepts each connection and closes it
// without answering, so every request fails at the transport layer. Unlike
// closing an httptest server and reusing its URL, the port stays bound for the
// whole test, so a parallel test cannot pick it up and answer instead.
func droppingServerURL(t *testing.T) string {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("response writer does not support hijacking")

			return
		}

		conn, _, err := hijacker.Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)

			return
		}

		_ = conn.Close()
	}))
	t.Cleanup(srv.Close)

	return srv.URL
}
