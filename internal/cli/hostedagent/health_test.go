package hostedagent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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

				before := len(server.Calls())

				time.Sleep(10 * time.Minute)

				if since := len(server.Calls()) - before; since == 0 {
					t.Error("it does not ask within ten minutes")
				}

				stop()
				<-ended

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
