package hermes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/transport"
)

const (
	// base cannot be set: the bridge talks to a harness beside it, and to no other.
	base = "http://127.0.0.1:8642"

	callTimeout  = time.Minute
	checkTimeout = 10 * time.Second

	// maxAnswer is how much of an answer is read. A history of 200 messages is far
	// smaller.
	maxAnswer = 64 << 20
)

// api is Hermes's API server.
type api struct {
	envFile string
	client  *http.Client
}

// request is one call. A body makes it JSON.
type request struct {
	method, path, query string
	body                map[string]any
	idempotencyKey      string
	isStream            bool
}

func newAPI(envFile string, carrier http.RoundTripper) *api {
	if carrier == nil {
		// No proxy: the key goes to the loopback address and nowhere else.
		carrier = &http.Transport{DisableCompression: true}
	}

	return &api{envFile: envFile, client: &http.Client{
		Transport: carrier,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return repoerrors.Errorf("Hermes may not send the bridge elsewhere")
		},
	}}
}

// keyLine is how Hermes writes its key into its .env.
var keyLine = regexp.MustCompile(`(?m)^\s*(?:export\s+)?API_SERVER_KEY[^\S\n]*=(.*)$`)

// keyOf is the key in the text of an .env, or empty.
func keyOf(env string) string {
	found := keyLine.FindStringSubmatch(env)
	if found == nil {
		return ""
	}

	key := strings.TrimSpace(found[1])
	if last := len(key) - 1; last > 0 && key[0] == key[last] && (key[0] == '"' || key[0] == '\'') {
		key = key[1:last]
	}

	return key
}

// key is read for each request, because Hermes writes it after the bridge has started,
// and may write another.
func (a *api) key() (string, error) {
	env, err := safeio.ReadFile(a.envFile)
	if err != nil {
		return "", wire.Refuse(wire.HarnessUnavailable, "the Hermes API key cannot be read yet")
	}

	key := keyOf(string(env))
	if key == "" {
		return "", wire.Refuse(wire.HarnessUnavailable, "the Hermes API key is not written yet")
	}

	return key, nil
}

// open makes a request and answers its response, whatever the status is.
func (a *api) open(ctx context.Context, asked *request) (*http.Response, error) {
	key, err := a.key()
	if err != nil {
		return nil, err
	}

	var body io.Reader = http.NoBody

	if asked.body != nil {
		text, encodeErr := json.Marshal(asked.body)
		if encodeErr != nil {
			return nil, repoerrors.Errorf("write a request to Hermes: %w", encodeErr)
		}

		body = bytes.NewReader(text)
	}

	target := base + asked.path
	if asked.query != "" {
		target += "?" + asked.query
	}

	made, err := http.NewRequestWithContext(ctx, asked.method, target, body)
	if err != nil {
		return nil, repoerrors.Errorf("make a request to Hermes: %w", err)
	}

	made.Header.Set("Authorization", "Bearer "+key)

	if asked.isStream {
		made.Header.Set("Accept", "text/event-stream")
	} else {
		made.Header.Set("Content-Type", "application/json")
	}

	if asked.idempotencyKey != "" {
		made.Header.Set("Idempotency-Key", asked.idempotencyKey)
	}

	response, err := a.client.Do(made)
	if err == nil {
		return response, nil
	}

	var dialed *net.OpError
	if errors.As(err, &dialed) && dialed.Op == "dial" {
		return nil, wire.Refuse(wire.HarnessUnavailable, "Hermes does not answer on its port")
	}

	return nil, repoerrors.Errorf("%s %s: %w", asked.method, asked.path, unwrapped(err))
}

// unwrapped leaves out the address, which the error of a client repeats.
func unwrapped(err error) error {
	if cause := errors.Unwrap(err); cause != nil {
		return cause
	}

	return err
}

// isUnreachable reports whether no request can reach Hermes, so that nothing ran.
func isUnreachable(err error) bool {
	var known *wire.CommandError

	return errors.As(err, &known) && known.Code == wire.HarnessUnavailable
}

// call makes a request and reads its JSON.
func (a *api) call(ctx context.Context, asked *request) (object, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	response, err := a.open(ctx, asked)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	if refused := refusal(asked, response.StatusCode); refused != nil {
		_ = transport.Drain(response.Body) //nolint:errcheck // a connection that broke is made anew

		return nil, refused
	}

	text, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return nil, repoerrors.Errorf("%s %s: %w", asked.method, asked.path, err)
	}

	if len(text) == 0 {
		return object{}, nil
	}

	answer, ok := parse(text)
	if !ok {
		return nil, wire.Refuse(wire.HarnessError, asked.method+" "+asked.path+" did not answer with JSON")
	}

	return answer, nil
}

// refusal is what an answer's status means.
func refusal(asked *request, status int) error {
	if status/100 == http.StatusOK/100 {
		return nil
	}

	code := wire.HarnessError
	if status == http.StatusNotFound {
		code = wire.NotFound
	}

	return wire.Refuse(code, fmt.Sprintf("%s %s answered %d", asked.method, asked.path, status))
}

// check asks whether Hermes takes requests.
func (a *api) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	_, err := a.call(ctx, &request{method: http.MethodGet, path: "/v1/capabilities"})

	return err
}

// object is a JSON object of Hermes. What it has is up to Hermes, so each member is
// looked at before it is used, and one of another type counts as missing.
type object map[string]any

func parse(text []byte) (object, bool) {
	decoder := json.NewDecoder(bytes.NewReader(text))
	// A generation goes back as it came, and a time keeps its digits.
	decoder.UseNumber()

	var members map[string]any
	if err := decoder.Decode(&members); err != nil || members == nil {
		return nil, false
	}

	return members, true
}

// text is a member that is a text and not empty.
func (o object) text(name string) *string {
	if value, ok := o[name].(string); ok && value != "" {
		return &value
	}

	return nil
}

func (o object) object(name string) object {
	members, ok := o[name].(map[string]any)
	if !ok {
		return nil
	}

	return members
}

// rows are the objects in the first of these members that is a list.
func (o object) rows(names ...string) []object {
	for _, name := range names {
		items, ok := o[name].([]any)
		if !ok {
			continue
		}

		var rows []object

		for _, item := range items {
			if row, ok := item.(map[string]any); ok {
				rows = append(rows, row)
			}
		}

		return rows
	}

	return nil
}

// whole is a member that is a whole number.
func (o object) whole(name string) *int64 {
	number, ok := o[name].(json.Number)
	if !ok {
		return nil
	}

	if value, err := number.Int64(); err == nil {
		return &value
	}

	value, err := number.Float64()
	if err != nil || value != float64(int64(value)) {
		return nil
	}

	return new(int64(value))
}
