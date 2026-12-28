package oauth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/oauth"
)

// TestRequestsNameTheProgram pins what the authorization server is told of it.
func TestRequestsNameTheProgram(t *testing.T) {
	t.Parallel()

	var got string

	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		got = req.Header.Get("User-Agent")
	}))
	t.Cleanup(server.Close)

	issuer := oauth.Server{RevocationEndpoint: server.URL}
	if err := issuer.Revoke(t.Context(), server.Client(), "token"); err != nil {
		t.Fatal(err)
	}

	if want := "musher/" + buildinfo.Version; got != want {
		t.Errorf("User-Agent = %q, want %q", got, want)
	}
}
