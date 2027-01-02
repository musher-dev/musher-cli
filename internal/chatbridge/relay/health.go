package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

const (
	healthPath = "/health-report"
	// mostAnswer is the most that is read of an answer to a report.
	mostAnswer = 64 << 10
)

// reporterSuperseded is the problem of a report that another reporter's outlives.
const reporterSuperseded = "agent-reporter-superseded"

// ReportHealth sends how the agent is, once. The key says which agent it is. Its errors are
// what agenthealth.Run reads: the exit code says whether and how soon it asks again.
func (r *Relay) ReportHealth(ctx context.Context, report *healthreport.AgentHealthReport) (*healthreport.AgentHealthReceipt, error) {
	sent, err := json.Marshal(report)
	if err != nil {
		return nil, repoerrors.Wrap(repoerrors.ExitGeneral, "Could not write the report", err)
	}

	ctx, cancel := context.WithTimeout(ctx, postTimeout)
	defer cancel()

	request, err := r.request(ctx, http.MethodPut, healthPath, bytes.NewReader(sent))
	if err != nil {
		return nil, err
	}

	request.Header.Set("Content-Type", "application/json")

	response, err := r.client.Do(request)
	if err != nil {
		return nil, repoerrors.Wrap(repoerrors.ExitNetwork, "Musher's relay cannot be reached", err)
	}
	defer response.Body.Close()

	// What cannot be read of an answer leaves its status to go by.
	body, _ := io.ReadAll(io.LimitReader(response.Body, mostAnswer)) //nolint:errcheck // as above

	if response.StatusCode/100 != http.StatusOK/100 {
		return nil, refusedHealth(response, body)
	}

	// An answer that cannot be read took the report all the same.
	receipt := &healthreport.AgentHealthReceipt{}
	if json.Unmarshal(body, receipt) != nil {
		receipt = &healthreport.AgentHealthReceipt{}
	}

	return receipt, nil
}

// retryAfter is how long the relay asked to be left alone, or 0. It says so in seconds.
func retryAfter(header http.Header) time.Duration {
	seconds, err := strconv.Atoi(header.Get("Retry-After"))
	if err != nil || seconds < 0 {
		return 0
	}

	return time.Duration(seconds) * time.Second
}

// refusedHealth is an answer that is none, as agenthealth.Run reads it. Nothing of its
// text is in it but the kind of problem, which is a word of Musher's.
func refusedHealth(answer *http.Response, body []byte) error {
	code, message := repoerrors.ExitGeneral, "Musher answered the report with "+strconv.Itoa(answer.StatusCode)

	switch answer.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		code, message = repoerrors.ExitAuth, "Musher does not accept the chat key"
	case http.StatusNotFound:
		// No refusal, which would be asked about an hour later. Once reports are turned on,
		// Musher takes an agent that stays silent for longer than its grace as in trouble.
		message = "Musher takes no health reports of this agent now"
	case http.StatusGone:
		code, message = repoerrors.ExitSuperseded, "The agent is over"
	case http.StatusConflict:
		// As above: a stopped agent can be started again at any time.
		message = "Musher has the agent as stopped"

		if problemOf(body) == reporterSuperseded {
			code, message = repoerrors.ExitSuperseded, "A reporter of this agent that started later took over"
		}
	case http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		code, message = repoerrors.ExitInvalidSpec, "Musher cannot read the report ("+strconv.Itoa(answer.StatusCode)+")"
	case http.StatusTooManyRequests:
		code, message = repoerrors.ExitRateLimited, "Musher was sent too many reports"
	}

	return repoerrors.Wrap(code, message, &refusal{status: answer.StatusCode, after: retryAfter(answer.Header)})
}

// refusal is an answer of the relay's that took no report.
type refusal struct {
	status int
	after  time.Duration
}

// Error implements error.
func (r *refusal) Error() string { return "the relay answered " + strconv.Itoa(r.status) }

// AskedToWait is how long the relay asked to be left alone.
func (r *refusal) AskedToWait() time.Duration { return r.after }

// problemOf is the kind of problem that an answer has, or "".
func problemOf(body []byte) string {
	var problem struct {
		Type string `json:"type"`
	}

	if json.Unmarshal(body, &problem) != nil {
		return ""
	}

	return problem.Type[strings.LastIndexByte(problem.Type, '/')+1:]
}
