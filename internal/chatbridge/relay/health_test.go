package relay_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

func TestWhatARefusedReportMeans(t *testing.T) {
	t.Parallel()

	for status, want := range map[int]int{
		http.StatusUnauthorized:          clierrors.ExitAuth,
		http.StatusForbidden:             clierrors.ExitAuth,
		http.StatusNotFound:              clierrors.ExitGeneral,
		http.StatusConflict:              clierrors.ExitGeneral,
		http.StatusGone:                  clierrors.ExitSuperseded,
		http.StatusRequestEntityTooLarge: clierrors.ExitInvalidSpec,
		http.StatusUnprocessableEntity:   clierrors.ExitInvalidSpec,
		http.StatusTooManyRequests:       clierrors.ExitRateLimited,
		http.StatusInternalServerError:   clierrors.ExitGeneral,
		http.StatusServiceUnavailable:    clierrors.ExitGeneral,
	} {
		b := newBench(t, func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: status, Header: http.Header{"Retry-After": {"90"}},
				Body: io.NopCloser(strings.NewReader(`{"type":"x/other","detail":"` + secretText + `"}`)),
			}, nil
		})

		_, err := b.ReportHealth(t.Context(), &healthreport.AgentHealthReport{})

		var refused *clierrors.CLIError
		if !errors.As(err, &refused) || refused.Code != want {
			t.Errorf("%d: %v, want the exit code %d", status, err, want)

			continue
		}

		if strings.Contains(err.Error(), secretText) {
			t.Errorf("%d: it has the text of the answer: %v", status, err)
		}

		var asked interface{ AskedToWait() time.Duration }
		if !errors.As(err, &asked) || asked.AskedToWait() != 90*time.Second {
			t.Errorf("%d: it does not say how long to wait", status)
		}
	}
}

func TestAReportThatNobodyAnswersIsGivenUp(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := newBench(t, func(request *http.Request) (*http.Response, error) {
			<-request.Context().Done()

			return nil, request.Context().Err()
		})
		started := time.Now()

		_, err := b.ReportHealth(t.Context(), &healthreport.AgentHealthReport{})

		var refused *clierrors.CLIError
		if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &refused) || refused.Code != clierrors.ExitNetwork {
			t.Errorf("got %v", err)
		}

		if took := time.Since(started); took != 30*time.Second {
			t.Errorf("it took %v", took)
		}
	})
}

func TestAReportIsTakenWhateverTheAnswerSays(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]int{`{"nextReportAfterSeconds":300}`: 300, "": 0, "<html>": 0} {
		receipt, err := newBench(t, bridgetest.Text(text)).ReportHealth(t.Context(), &healthreport.AgentHealthReport{})
		if err != nil || receipt.NextReportAfterSeconds != want {
			t.Errorf("%q: %+v, %v", text, receipt, err)
		}
	}
}
