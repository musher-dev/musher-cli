package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/transport"
)

const (
	// base cannot be set: the bridge talks to a harness beside it, and to no other. The
	// port is the one that OpenCode's server has unless told otherwise.
	base = "http://127.0.0.1:4096"
	// user is the name that OpenCode's server gives to whoever knows its password.
	user = "opencode"

	callTimeout = 20 * time.Second

	// maxAnswer is how much of an answer is read. A history of 200 messages is far
	// smaller.
	maxAnswer = 64 << 20
)

// api is the server of OpenCode.
type api struct {
	password string
	client   *http.Client
}

func newAPI(password string, carrier http.RoundTripper) *api {
	if carrier == nil {
		// No proxy: the password goes to the loopback address and nowhere else.
		carrier = &http.Transport{DisableCompression: true}
	}

	return &api{password: password, client: &http.Client{
		Transport: carrier,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return repoerrors.Errorf("OpenCode may not send the bridge elsewhere")
		},
	}}
}

// open makes a request. The answer's status is a good one.
func (a *api) open(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var content io.Reader = http.NoBody

	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return nil, repoerrors.Errorf("write a request to OpenCode: %w", err)
		}

		content = bytes.NewReader(text)
	}

	made, err := http.NewRequestWithContext(ctx, method, base+path, content)
	if err != nil {
		return nil, repoerrors.Errorf("make a request to OpenCode: %w", err)
	}

	made.SetBasicAuth(user, a.password)

	if body != nil {
		made.Header.Set("Content-Type", "application/json")
	}

	response, err := a.client.Do(made)
	if err != nil {
		return nil, unreached(method, made.URL, err)
	}

	if response.StatusCode/100 == http.StatusOK/100 {
		return response, nil
	}

	defer response.Body.Close()

	_ = transport.Drain(response.Body) //nolint:errcheck // a connection that broke is made anew

	return nil, refusal(method, made.URL, response.StatusCode)
}

// unreached is why a request has no answer. One that found no server ran nothing. The
// error of a client repeats the address, which is left out.
func unreached(method string, target *url.URL, err error) error {
	var dialed *net.OpError
	if errors.As(err, &dialed) && dialed.Op == "dial" {
		return wire.Refuse(wire.HarnessUnavailable, "OpenCode does not answer on its port")
	}

	if cause := errors.Unwrap(err); cause != nil {
		err = cause
	}

	return repoerrors.Errorf("%s %s: %w", method, target.Path, err)
}

// refusal is what the status of an answer means.
func refusal(method string, target *url.URL, status int) error {
	switch status {
	case http.StatusUnauthorized:
		return errPassword
	case http.StatusNotFound:
		return wire.Refuse(wire.NotFound, "OpenCode does not have it any more")
	default:
		return wire.Refuse(wire.HarnessError, fmt.Sprintf("%s %s answered %d", method, target.Path, status))
	}
}

var errPassword = wire.Refuse(wire.HarnessUnavailable, "OpenCode does not take the password")

// isCode reports whether err is a refusal with this code.
func isCode(err error, code wire.Code) bool {
	var known *wire.CommandError

	return errors.As(err, &known) && known.Code == code
}

// call makes a request and reads its JSON. An answer that has none is empty.
func (a *api) call(ctx context.Context, method, path string, body any) (loose.Object, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	response, err := a.open(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	text, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return nil, repoerrors.Errorf("%s: %w", method, err)
	}

	if len(text) == 0 {
		return loose.Object{}, nil
	}

	answer, ok := loose.Parse(text)
	if !ok {
		return nil, wire.Refuse(wire.HarnessError, "OpenCode did not answer with JSON")
	}

	return answer, nil
}

func (a *api) get(ctx context.Context, path string) (loose.Object, error) {
	return a.call(ctx, http.MethodGet, path, nil)
}

func sessionPath(id string) string { return "/api/session/" + url.PathEscape(id) }

func inboxPath(sessionID, id string) string {
	return sessionPath(sessionID) + "/inbox/" + url.PathEscape(id)
}
