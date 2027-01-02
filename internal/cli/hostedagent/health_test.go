package hostedagent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/chatbridge"
	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

// answering is a harness that answers, for what a report asks of a driver.
type answering struct{ chatbridge.Driver }

func (answering) Ready() bool { return true }

func linkTo(t *testing.T, log *bridgetest.Log, answers ...bridgetest.Answer) (link *relay.Relay, server *bridgetest.Relay) {
	t.Helper()

	server = bridgetest.NewRelay(t, answers...)

	return relay.New(&relay.Options{
		Base: bridgetest.Base, Key: bridgetest.Key, Harness: "hermes", Version: "1", Say: log.Say, Transport: server,
	}), server
}

func problem(status int, kind string, header http.Header) bridgetest.Answer {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: status, Header: header,
			Body: io.NopCloser(strings.NewReader(`{"type":"https://api.musher.dev/problems/` + kind + `","detail":"a secret"}`)),
		}, nil
	}
}

// place gives the reporter a home of its own, with a note about the charter.
func place(t *testing.T) {
	t.Helper()

	home := t.TempDir()
	t.Setenv("MUSHER_HOME", home)
	t.Setenv("PATH", t.TempDir())
	agenthealth.KeepCharterNote(t.Context(), filepath.Join(home, "state", "agent", "charter.json"), healthreport.CharterTold, "")
}

func TestTheBridgeReportsHowTheAgentIs(t *testing.T) {
	place(t)

	synctest.Test(t, func(t *testing.T) {
		log := &bridgetest.Log{}
		link, server := linkTo(t, log, bridgetest.Text(`{"inForceUntil":"2027-01-01T10:05:00Z","nextReportAfterSeconds":60}`))
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})

		go func() {
			defer close(ended)

			reportHealth(ctx, link, answering{}, "hermes", log.Say)
		}()

		time.Sleep(90 * time.Second)
		stop()
		<-ended

		calls := server.Calls()
		if len(calls) != 2 {
			t.Fatalf("%d reports in 90 seconds", len(calls))
		}

		sent := calls[0].Request
		if sent.Method != http.MethodPut || sent.URL.String() != bridgetest.Base+"/health-report" ||
			sent.Header.Get("Authorization") != "Bearer "+bridgetest.Key {
			t.Errorf("sent %s %s", sent.Method, sent.URL)
		}

		var report healthreport.AgentHealthReport
		if err := json.Unmarshal(calls[0].Body, &report); err != nil {
			t.Fatal(err)
		}

		if report.Harness.Kind != healthreport.HarnessHermes || report.Charter == nil || report.Charter.State != healthreport.CharterTold {
			t.Errorf("reported %s", calls[0].Body)
		}
	})
}

func TestMusherTakesNoReportsOfOpenCode(t *testing.T) {
	log := &bridgetest.Log{}
	link, server := linkTo(t, log)

	reportHealth(t.Context(), link, answering{}, "opencode", log.Say)

	if len(server.Calls()) != 0 || log.String() != "" {
		t.Errorf("sent %d, and said %q", len(server.Calls()), log.String())
	}
}

// TestReportsGoOnSoonAfterTheyAreTurnedOn: Musher mails about an agent that is silent for
// longer than its lease and grace, which are fifteen minutes.
func TestReportsGoOnSoonAfterTheyAreTurnedOn(t *testing.T) {
	for name, refused := range map[string]bridgetest.Answer{
		"turned off": problem(http.StatusNotFound, "not-found", nil),
		"stopped":    problem(http.StatusConflict, "resource-conflict", nil),
	} {
		t.Run(name, func(t *testing.T) {
			place(t)

			synctest.Test(t, func(t *testing.T) {
				log := &bridgetest.Log{}
				link, server := linkTo(t, log, refused)
				ctx, stop := context.WithCancel(t.Context())
				ended := make(chan struct{})

				go func() {
					defer close(ended)

					reportHealth(ctx, link, answering{}, "hermes", log.Say)
				}()

				time.Sleep(12 * time.Hour)

				stop()
				<-ended

				calls := server.Calls()
				if len(calls) < 12*60/5 {
					t.Errorf("asked %d times in 12 hours", len(calls))
				}

				for index := 1; index < len(calls); index++ {
					if wait := calls[index].At.Sub(calls[index-1].At); wait > 5*time.Minute {
						t.Errorf("it waited %v", wait)
					}
				}

				if said := log.String(); strings.Count(said, "Health reports:") != 1 || strings.Contains(said, "secret") {
					t.Errorf("said %q", said)
				}
			})
		})
	}
}

func TestReportsEndWhenNobodyTakesThemAnyMore(t *testing.T) {
	for name, over := range map[string]bridgetest.Answer{
		"the agent is over": problem(http.StatusGone, "gone", nil),
		"another reporter":  problem(http.StatusConflict, "agent-reporter-superseded", nil),
	} {
		t.Run(name, func(t *testing.T) {
			place(t)

			log := &bridgetest.Log{}
			link, server := linkTo(t, log, over)

			reportHealth(t.Context(), link, answering{}, "hermes", log.Say)

			if len(server.Calls()) != 1 || !strings.Contains(log.String(), "ended") {
				t.Errorf("sent %d, and said %q", len(server.Calls()), log.String())
			}
		})
	}
}

// chatting is a harness that keeps in touch, and can have a fault when it is asked how it
// is by what reports.
type chatting struct {
	answering

	faulty bool
}

func (*chatting) Run(ctx context.Context) { <-ctx.Done() }

func (c *chatting) Ready() bool {
	if c.faulty && strings.Contains(string(debug.Stack()), "agenthealth") {
		panic("a fault of the reporter's")
	}

	return true
}

func (*chatting) CreateThread(context.Context) (string, error) { return "t1", nil }

// TestChatGoesOnWhateverBecomesOfAReport sends a command once a report had the time to fail.
func TestChatGoesOnWhateverBecomesOfAReport(t *testing.T) {
	hang := func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()

		return nil, request.Context().Err()
	}

	for name, test := range map[string]struct {
		report bridgetest.Answer
		faulty bool
		says   string
	}{
		"fails":   {bridgetest.Status(http.StatusInternalServerError), false, "Musher answered the report with 500"},
		"refused": {bridgetest.Status(http.StatusUnauthorized), false, "Musher does not accept the chat key"},
		"over":    {bridgetest.Status(http.StatusGone), false, "ended. The agent is over"},
		"hangs":   {hang, false, "Musher's relay cannot be reached"},
		"faulty":  {bridgetest.Status(http.StatusInternalServerError), true, "ended by a fault of this program"},
	} {
		t.Run(name, func(t *testing.T) {
			place(t)

			synctest.Test(t, func(t *testing.T) {
				commands, stream := io.Pipe()
				log := &bridgetest.Log{}
				link, server := linkTo(t, log, func(request *http.Request) (*http.Response, error) {
					switch request.Method {
					case http.MethodPut:
						return test.report(request)
					case http.MethodPost:
						return bridgetest.Status(http.StatusNoContent)(request)
					default:
						context.AfterFunc(request.Context(), func() { _ = stream.CloseWithError(request.Context().Err()) })

						return bridgetest.Stream(commands)(request)
					}
				})
				ctx, stop := context.WithCancel(t.Context())
				ended := make(chan struct{})

				go func() {
					defer close(ended)

					runBeside(ctx, link, &chatting{faulty: test.faulty}, "hermes", log.Say)
				}()

				// The stream gives up when it is silent for long, so this is less than that.
				time.Sleep(40 * time.Second)

				id := uuid.NewString()
				if _, err := io.WriteString(stream, "data: {\"commandId\":\""+id+"\",\"type\":\"thread.create\"}\n\n"); err != nil {
					t.Fatal(err)
				}

				time.Sleep(time.Second)

				answered := 0

				for _, call := range server.Calls() {
					if call.Request.Method == http.MethodPost && strings.Contains(string(call.Body), id) {
						answered++
					}
				}

				if answered != 1 {
					t.Errorf("the command was answered %d times", answered)
				}

				if said := log.String(); strings.Count(said, test.says) != 1 {
					t.Errorf("said %q", said)
				}

				stop()
				<-ended
			})
		})
	}
}
