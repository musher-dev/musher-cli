// Package transport is what every API client of this program does alike: what it
// tells a server of itself, the TLS it asks for, how much of a refusal it reads,
// and the members of a problem document.
//
// There are three API clients, and they stay apart: internal/client for the public
// API, internal/runner for the runner API and internal/chatbridge/relay for the chat
// relay. This package makes no request and knows no API, so sharing it leads from none
// to another. What they do differently is not here, and docs/engineering/architecture.md
// lists it. internal/update reads GitHub's releases with it too, which are no API of ours.
package transport

import (
	"crypto/tls"
	"crypto/x509"
	"io"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// MaxErrorBody bounds how much is read of an answer that is not the one asked for.
// A misbehaving proxy can stream megabytes of HTML, and only the head is of use.
const MaxErrorBody = 64 << 10

// The names this program has for a server. A run in an isolation guest is told
// apart from a person's commands.
const (
	Musher       = "musher"
	MusherRunner = "musher-runner"
)

// UserAgent is what the program called name sends as its User-Agent.
func UserAgent(name string) string { return name + "/" + buildinfo.Version }

// Problem has the members of an RFC 9457 problem document that the first two clients read.
type Problem struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Detail  string `json:"detail"`
	TraceID string `json:"traceId"`
}

// TLS is the least that a connection must offer.
func TLS() *tls.Config { return &tls.Config{MinVersion: tls.VersionTLS12} }

// TLSTrusting is TLS that also trusts the certificates in bundle, which is PEM,
// beside the system's. It reports false when bundle holds none.
func TLSTrusting(bundle []byte) (cfg *tls.Config, ok bool) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}

	if !pool.AppendCertsFromPEM(bundle) {
		return nil, false
	}

	cfg = TLS()
	cfg.RootCAs = pool

	return cfg, true
}

// Drain reads what is left of a body, up to MaxErrorBody, so that its connection
// can be used again.
func Drain(body io.Reader) error {
	if _, err := io.Copy(io.Discard, io.LimitReader(body, MaxErrorBody)); err != nil {
		return repoerrors.Errorf("read the rest of an answer: %w", err)
	}

	return nil
}
