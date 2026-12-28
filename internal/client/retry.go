package client

import (
	"bytes"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/transport"
)

// retryableStatuses are the statuses worth re-attempting. Everything else is a
// deterministic answer that a retry cannot change.
var retryableStatuses = map[int]struct{}{
	http.StatusRequestTimeout:      {},
	http.StatusTooManyRequests:     {},
	http.StatusInternalServerError: {},
	http.StatusBadGateway:          {},
	http.StatusServiceUnavailable:  {},
	http.StatusGatewayTimeout:      {},
}

func isRetryableStatus(status int) bool {
	_, ok := retryableStatuses[status]

	return ok
}

// slugIdempotencyInProgress is the conflict a write gets while the attempt before
// it, with the same Idempotency-Key, is still running. Asked again later, the
// server gives that attempt's answer.
const slugIdempotencyInProgress = "idempotency-in-progress"

// isRetryableResponse reports whether asking again can change the answer. It
// leaves the body as it was, for the caller to read.
func isRetryableResponse(resp *http.Response) bool {
	if resp.StatusCode != http.StatusConflict {
		return isRetryableStatus(resp.StatusCode)
	}

	head, err := io.ReadAll(io.LimitReader(resp.Body, transport.MaxErrorBody))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), resp.Body), resp.Body}

	if err != nil {
		return false
	}

	peeked := *resp
	peeked.Body = io.NopCloser(bytes.NewReader(head))

	return decodeProblem(&peeked).Slug() == slugIdempotencyInProgress
}

// isWrite reports whether a method changes something, and so needs an
// Idempotency-Key before it is safe to send again.
func isWrite(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodHead:
		return false
	default:
		return true
	}
}

// parseRetryAfter decodes a Retry-After header in either of its RFC 9110
// forms: delta-seconds or an HTTP-date. It returns 0 when absent, malformed,
// or already in the past.
//
// The Musher API emits Retry-After only when a cloud-provider adapter supplies
// one, never on its own 429s, so this is an optimization and never a
// requirement.
func parseRetryAfter(header string, now time.Time) time.Duration {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return 0
	}

	if seconds, err := strconv.Atoi(trimmed); err == nil {
		if seconds <= 0 {
			return 0
		}

		// More than a duration holds must not turn into a short one.
		const most = math.MaxInt64 / int(time.Second)

		return time.Duration(min(seconds, most)) * time.Second
	}

	when := parseHTTPDate(trimmed)
	if when == nil {
		return 0
	}

	delta := when.Sub(now)
	if delta <= 0 {
		return 0
	}

	return delta
}
