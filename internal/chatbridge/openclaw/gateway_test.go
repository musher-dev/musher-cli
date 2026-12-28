package openclaw

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// testDevice has a key that is no secret.
func testDevice() *device {
	return &device{key: ed25519.NewKeyFromSeed([]byte(strings.Repeat("a", ed25519.SeedSize)))}
}

func entering(ctx context.Context, f *fake) (*gateway, error) {
	return connect(ctx, newClient(f.carrier()), &credentials{password: password, version: "0.2.0", device: testDevice()})
}

// TestTheBridgeEntersAsTheScriptDid compares the first request with the script's, its
// signature included.
func TestTheBridgeEntersAsTheScriptDid(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t}

		opened, err := entering(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}

		defer opened.close()

		text, err := os.ReadFile(filepath.Join("testdata", "script.json"))
		if err != nil {
			t.Fatal(err)
		}

		var script struct {
			Connect call `json:"connect"`
		}
		if err := json.Unmarshal(text, &script); err != nil {
			t.Fatal(err)
		}

		if len(f.greeted) != 1 || !reflect.DeepEqual(f.greeted[0], script.Connect) {
			t.Errorf("entered with\n%v, want\n%v", f.greeted, script.Connect)
		}
	})
}

// TestThePasswordGoesNowhereElse has what a carrier could be told to do with it.
func TestThePasswordGoesNowhereElse(t *testing.T) {
	t.Parallel()

	if carrier, ok := newClient(nil).Transport.(*http.Transport); !ok || carrier.Proxy != nil {
		t.Error("a proxy may be asked")
	}

	asked := 0
	client := newClient(roundTrip(func(request *http.Request) (*http.Response, error) {
		asked++

		return &http.Response{
			StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": {"http://elsewhere.test"}}, Body: http.NoBody, Request: request,
		}, nil
	}))

	if _, err := connect(t.Context(), client, &credentials{password: password, device: testDevice()}); err == nil || asked != 1 {
		t.Errorf("asked %d times, %v", asked, err)
	}
}

type roundTrip func(request *http.Request) (*http.Response, error)

// RoundTrip implements http.RoundTripper.
func (r roundTrip) RoundTrip(request *http.Request) (*http.Response, error) { return r(request) }

func TestTheSignatureIsOfTheDevice(t *testing.T) {
	t.Parallel()

	who := testDevice()

	key, err := base64.RawURLEncoding.DecodeString(who.publicKey())
	if err != nil {
		t.Fatal(err)
	}

	signature, err := base64.RawURLEncoding.DecodeString(who.sign("n-1", 1700000000000))
	if err != nil {
		t.Fatal(err)
	}

	payload := "v3|" + who.id() + "|gateway-client|backend|operator|operator.read,operator.write,operator.approvals|1700000000000||n-1|linux|"
	if !ed25519.Verify(key, []byte(payload), signature) {
		t.Error("the signature is of something else")
	}
}

func TestTheDeviceStaysTheSame(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "made", "device.json")

	first, err := openDevice(path)
	if err != nil {
		t.Fatal(err)
	}

	// Windows has no such permissions.
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v, %v", info, err)
	}

	if second, err := openDevice(path); err != nil || second.id() != first.id() {
		t.Errorf("another device, %v", err)
	}

	for _, broken := range []string{"", "{}", `{"privateKeyPem":"x"}`, `{"privateKeyPem":"-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"}`} {
		if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}

		made, err := openDevice(path)
		if err != nil || made.id() == first.id() {
			t.Errorf("%q: the same device, %v", broken, err)
		}

		if kept, err := openDevice(path); err != nil || kept.id() != made.id() {
			t.Errorf("%q: the new device is not kept, %v", broken, err)
		}
	}

	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if made, err := openDevice(filepath.Join(filepath.Dir(path), "file", "device.json")); err == nil || made == nil {
		t.Errorf("a device that cannot be kept: %v, %v", made, err)
	}
}

func TestAGatewayThatLetsNobodyIn(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		change func(f *fake)
		after  time.Duration
		says   string
	}{
		"nothing listens": {func(f *fake) { f.down = errRefused }, 0, "nothing answers on its port"},
		"no challenge":    {func(f *fake) { f.opens = func(*client) {} }, 30 * time.Second, "OpenClaw stopped answering"},
		"no answer":       {func(f *fake) { f.admit = func() map[string]any { return nil } }, time.Minute, "OpenClaw stopped answering"},
		"a wrong password": {
			func(f *fake) { f.admit = func() map[string]any { return bad("UNAUTHORIZED", "password mismatch") } },
			0, "UNAUTHORIZED password mismatch",
		},
		"closed at once": {
			func(f *fake) {
				f.opens = func(from *client) { _ = from.conn.Close(websocket.StatusServiceRestart, "private") }
			},
			0, "OpenClaw closed the connection (1012)",
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			f := &fake{t: t}
			test.change(f)

			began := time.Now()

			opened, err := entering(t.Context(), f)
			if err == nil {
				opened.close()
				t.Fatalf("%s: let in", name)
			}

			if err.Error() != test.says || time.Since(began) != test.after {
				t.Errorf("%s: %q after %s", name, err, time.Since(began))
			}
		})
	}
}

// serving opens a connection that is read until the test ends it.
func serving(t *testing.T, f *fake) (opened *gateway, ended <-chan error) {
	t.Helper()

	opened, err := entering(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)

	go func() { done <- opened.serve(t.Context(), func(string, loose.Object) {}) }()

	t.Cleanup(opened.close)

	return opened, done
}

func TestARequestGetsItsAnswer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t, answer: func(_ *client, asked call) map[string]any {
			switch asked.Method {
			case "slow":
				time.Sleep(time.Second)

				return good("slow")
			case "never":
				return nil
			default:
				return good("quick")
			}
		}}
		opened, _ := serving(t, f)
		slow := make(chan any)

		go func() {
			answer, _ := opened.ask(t.Context(), "slow", nil, nil)
			slow <- answer
		}()

		time.Sleep(time.Millisecond)

		seen := ""

		answer, err := opened.ask(t.Context(), "quick", nil, func(answer any) { seen, _ = answer.(string) })
		if err != nil || answer != "quick" || seen != "quick" || <-slow != "slow" {
			t.Errorf("answered %v, %v, and saw %q", answer, err, seen)
		}

		began := time.Now()

		if _, err := opened.ask(t.Context(), "never", nil, nil); err == nil || err.Error() != "never timed out" || time.Since(began) != time.Minute {
			t.Errorf("no answer: %v after %s", err, time.Since(began))
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		if _, err := opened.ask(ctx, "never", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a command that ended: %v", err)
		}

		// It ended no connection.
		if _, err := opened.ask(t.Context(), "quick", nil, nil); err != nil {
			t.Error(err)
		}
	})
}

func TestAConnectionThatEndsFailsWhatWaits(t *testing.T) {
	t.Parallel()

	large := make([]byte, maxMessage+1)

	for name, test := range map[string]struct {
		end   func(f *fake)
		after time.Duration
		says  string
	}{
		"closed":  {func(f *fake) { f.goDown(errRefused) }, 0, "OpenClaw closed the connection"},
		"hanging": {func(f *fake) { f.with(func() { f.hangs = true }) }, 40 * time.Second, "OpenClaw stopped answering"},
		"flooding": {
			func(f *fake) { go f.connected().write(large) }, 0, "OpenClaw sent a message over 32 MiB",
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			f := &fake{t: t, answer: func(*client, call) map[string]any { return nil }}
			opened, ended := serving(t, f)
			asked := make(chan error, 1)

			go func() {
				_, err := opened.ask(t.Context(), "chat.send", nil, nil)
				asked <- err
			}()

			time.Sleep(time.Millisecond)

			began := time.Now()

			test.end(f)

			if err := <-asked; err == nil || err.Error() != test.says {
				t.Errorf("%s: what waited got %v", name, err)
			}

			if err := <-ended; err == nil || err.Error() != test.says {
				t.Errorf("%s: ended with %v", name, err)
			}

			if took := time.Since(began).Round(time.Second); took != test.after {
				t.Errorf("%s: it took %s", name, took)
			}

			var known *wire.CommandError
			if _, err := opened.ask(t.Context(), "chat.send", nil, nil); !errors.As(err, &known) || known.Code != wire.HarnessUnavailable {
				t.Errorf("%s: a request after the end: %v", name, err)
			}
		})
	}
}

func TestABusyGatewayIsNotGivenUp(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t}
		_, ended := serving(t, f)

		for range 3 {
			f.with(func() { f.hangs = true })
			time.Sleep(15 * time.Second)
			f.with(func() { f.hangs = false })
			time.Sleep(20 * time.Second)
		}

		select {
		case err := <-ended:
			t.Errorf("given up: %v", err)
		default:
		}
	})
}

func TestOnlyAStartingGatewayRanNothing(t *testing.T) {
	t.Parallel()

	reason := map[string]any{"reason": "startup-sidecars"}

	for name, test := range map[string]struct {
		problem loose.Object
		want    bool
	}{
		"starting":          {loose.Object{"code": "UNAVAILABLE", "retryable": true, "details": reason}, true},
		"no reason":         {loose.Object{"code": "UNAVAILABLE", "retryable": true}, false},
		"another reason":    {loose.Object{"code": "UNAVAILABLE", "retryable": true, "details": map[string]any{"reason": "busy"}}, false},
		"not to be retried": {loose.Object{"code": "UNAVAILABLE", "retryable": false, "details": reason}, false},
		"another code":      {loose.Object{"code": "INTERNAL", "retryable": true, "details": reason}, false},
		"nothing":           {nil, false},
	} {
		if got := refusalOf(test.problem).isStarting; got != test.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
