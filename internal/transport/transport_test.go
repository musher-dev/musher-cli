package transport_test

import (
	"crypto/tls"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/transport"
)

func TestUserAgent(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		transport.Musher:       "musher/" + buildinfo.Version,
		transport.MusherRunner: "musher-runner/" + buildinfo.Version,
	} {
		if got := transport.UserAgent(name); got != want {
			t.Errorf("UserAgent(%s) = %q, want %q", name, got, want)
		}
	}
}

func TestTLSTrusting(t *testing.T) {
	t.Parallel()

	server := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	if cfg, ok := transport.TLSTrusting([]byte("not a certificate")); ok || cfg != nil {
		t.Errorf("a bundle without a certificate was taken: %v", cfg)
	}

	trusting, ok := transport.TLSTrusting(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	if !ok {
		t.Fatal("the certificate was not taken")
	}

	for name, test := range map[string]struct {
		cfg    *tls.Config
		trusts bool
	}{
		"system only": {transport.TLS(), false},
		"with bundle": {trusting, true},
	} {
		if test.cfg.MinVersion != tls.VersionTLS12 {
			t.Errorf("%s: MinVersion = %x", name, test.cfg.MinVersion)
		}

		dialer := &tls.Dialer{Config: test.cfg}

		conn, err := dialer.DialContext(t.Context(), "tcp", server.Listener.Addr().String())
		if err == nil {
			_ = conn.Close()
		}

		if (err == nil) != test.trusts {
			t.Errorf("%s: %v, want trusted = %v", name, err, test.trusts)
		}
	}
}

func TestDrain(t *testing.T) {
	t.Parallel()

	body := strings.NewReader(strings.Repeat("x", transport.MaxErrorBody+7))
	if err := transport.Drain(body); err != nil || body.Len() != 7 {
		t.Errorf("Drain left %d bytes with %v, want 7", body.Len(), err)
	}

	broken := errors.New("broken")
	if err := transport.Drain(iotest.ErrReader(broken)); !errors.Is(err, broken) {
		t.Errorf("Drain = %v, want %v", err, broken)
	}
}
