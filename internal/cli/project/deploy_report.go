package project

import (
	"fmt"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/wording"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// stepLabels turn the workflow's stable step ids into human text. The ids are
// the contract; the words are not.
var stepLabels = map[string]string{
	workflow.StepValidate:  "Checking the request",
	workflow.StepBuild:     "Building the image",
	workflow.StepPush:      "Pushing the image",
	workflow.StepResolve:   "Resolving the target",
	workflow.StepVerify:    "Validating with the platform",
	workflow.StepComponent: "Publishing the workload",
	workflow.StepBlueprint: "Publishing the blueprint",
	workflow.StepDeploy:    "Submitting the deployment",
	workflow.StepWatch:     "Waiting for the deployment",
	workflow.StepEndpoint:  "Resolving the endpoint",
}

// deployReporter renders the story of a deploy.
//
// Everything it writes goes to stderr. stdout carries the answer and nothing
// else, so `musher deploy | xargs curl` works and a CI log still reads like a
// transcript.
type deployReporter struct {
	out *output.Writer
	// timestamps prefixes each line with a wall clock, for logs nobody watches
	// live.
	timestamps bool
	// silent suppresses the narrative entirely, for --json and --quiet.
	silent bool
	now    func() time.Time
}

// newDeployReporter builds the reporter matching the writer's output mode.
func newDeployReporter(out *output.Writer) *deployReporter {
	return &deployReporter{
		out:        out,
		timestamps: !out.Terminal().IsTTY,
		silent:     out.JSON || out.Quiet,
		now:        time.Now,
	}
}

// Step renders one checklist transition.
func (d *deployReporter) Step(id, state, note string) {
	if d.silent {
		return
	}

	text := stepLabels[id]
	if text == "" {
		text = id
	}

	if note != "" {
		text += ": " + note
	}

	switch state {
	case workflow.StateDone:
		d.out.Success("%s", d.prefix()+text)
	case workflow.StateFailed:
		d.out.Failure("%s", d.prefix()+text)
	case workflow.StateSkipped:
		d.out.Muted("%s", d.prefix()+text)
	default:
		d.out.Muted("%s", d.prefix()+text)
	}
}

// Activity renders one platform timeline entry.
func (d *deployReporter) Activity(_, message string, when time.Time) {
	if d.silent || strings.TrimSpace(message) == "" {
		return
	}

	stamp := d.prefix()
	if d.timestamps && !when.IsZero() {
		stamp = when.UTC().Format(wording.StampLayout) + " "
	}

	d.out.Muted("%s", "  "+stamp+message)
}

// Note renders an out-of-band remark.
func (d *deployReporter) Note(level, format string, args ...any) {
	if d.silent {
		return
	}

	message := d.prefix() + fmt.Sprintf(format, args...)

	if level == workflow.NoteWarn {
		d.out.Warning("%s", message)

		return
	}

	d.out.Info("%s", message)
}

// prefix returns the wall-clock stamp for append-only output, or "".
func (d *deployReporter) prefix() string {
	if !d.timestamps {
		return ""
	}

	return d.now().UTC().Format(wording.StampLayout) + " "
}

// deployPayload is the single JSON object `musher deploy --json` writes.
//
// url and error are pointers rather than omitted fields so that `jq -e '.url'`
// answers the question that was asked: null means "no public endpoint", and a
// missing key would be indistinguishable from an older CLI.
type deployPayload struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	URL          *string                 `json:"url"`
	Outcome      string                  `json:"outcome"`
	Phase        string                  `json:"phase"`
	Health       string                  `json:"health"`
	Readiness    string                  `json:"readiness"`
	Detached     bool                    `json:"detached"`
	Organization string                  `json:"organization"`
	Environment  string                  `json:"environment"`
	Image        string                  `json:"image"`
	Replicas     int                     `json:"replicas"`
	Revision     int                     `json:"revision"`
	Unchanged    bool                    `json:"unchanged"`
	DurationMS   int64                   `json:"durationMs"`
	Error        *kit.DeployErrorPayload `json:"error"`
	// Components are the revisions a project's deploy pins. The key is absent
	// for any other deploy. Image is then the one component's, or empty when
	// there are several.
	Components []deployComponentPayload `json:"components,omitempty"`
}

// deployComponentPayload is one component a project's deploy published.
type deployComponentPayload struct {
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Image    string `json:"image"`
	Revision int    `json:"revision"`
}

// newDeployPayload projects a workflow result onto the JSON contract.
func newDeployPayload(result *workflow.DeployResult) deployPayload {
	payload := deployPayload{
		ID:           result.DeploymentID,
		Name:         result.Name,
		Outcome:      result.Outcome.String(),
		Phase:        result.Phase,
		Health:       result.Health,
		Readiness:    result.Readiness,
		Detached:     result.Detached,
		Organization: result.Organization,
		Environment:  result.Environment,
		Image:        result.Image,
		Replicas:     result.Replicas,
		Revision:     result.Revision,
		Unchanged:    result.Unchanged,
		DurationMS:   result.Duration.Milliseconds(),
	}

	for i := range result.Components {
		payload.Components = append(payload.Components, deployComponentPayload(result.Components[i]))
	}

	if result.URL != "" {
		url := result.URL
		payload.URL = &url
	}

	if result.Err != nil {
		payload.Error = &kit.DeployErrorPayload{
			Code:        result.Err.Code,
			Title:       result.Err.Title,
			Detail:      result.Err.Detail,
			Remediation: result.Err.Remediation,
			Origin:      result.Err.Origin,
			IsRetryable: result.Err.IsRetryable,
			CanRetry:    result.Err.CanRetry,
		}
	}

	return payload
}

// writeDeployAnswer writes the one thing stdout is allowed to carry.
//
// In JSON mode that is a single compact object on a single line, so a caller
// piping several invocations into jq gets valid JSON Lines. In human mode it is
// the URL, or nothing at all when the workload has no public endpoint —
// printing "none" would poison every shell pipeline that consumes it.
func writeDeployAnswer(out *output.Writer, result *workflow.DeployResult) error {
	if out.JSON {
		return kit.WriteJSONLine(out, newDeployPayload(result))
	}

	if result.URL != "" {
		fmt.Fprintln(out.Out, result.URL)
	}

	return nil
}
