package platform

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// AgentSpecAPI keeps the specs that agents send.
type AgentSpecAPI interface {
	SendAgentSpec(ctx context.Context, orgID, text string) (*client.AgentSpecSent, error)
	GetAgentSpec(ctx context.Context, orgID, agentID string) (*client.AgentSpec, error)
}

// ErrSpecKeptInMusher is that a person moved the spec into Musher, which takes no file for it
// any more. Nothing is wrong with the agent.
var ErrSpecKeptInMusher = errors.New("the spec is kept in Musher")

// PublishedSpec is the newest spec of an agent whose spec is kept in Musher. An agent whose
// spec is a file has its home there, and what it last sent is not run in its place.
func (s *Service) PublishedSpec(ctx context.Context, agentID string) (*client.AgentSpecDocument, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	found, err := s.api.GetAgentSpec(ctx, organization.ID, agentID)

	switch {
	case IsNotFound(err):
		return nil, clierrors.New(clierrors.ExitNotFound, "Musher keeps no specs of agents for the organization "+organization.Name).
			WithHint("Ask Musher to turn them on for it")
	case err != nil:
		return nil, Failure("Could not read the agent's spec in Musher", err)
	case found.Spec == nil:
		return nil, clierrors.New(clierrors.ExitNotFound, "The agent has no spec in Musher").
			WithHint("Write one on the agent's page and publish it")
	case found.ManagedBy != client.SpecManagedByMusher:
		return nil, clierrors.New(clierrors.ExitConflict, "The agent's spec is kept in a file, and Musher has only a copy of it").
			WithHint("Start the agent from that file, or move its spec into Musher on the agent's page")
	}

	return found.Spec, nil
}

// AgentSpec is the spec that an agent runs with.
type AgentSpec struct {
	// Text is the file, byte for byte, and SHA256 its digest in lowercase hex.
	Text   string
	SHA256 string
	// AgentID is the agent, when it is known to be the caller. Without it the caller may
	// be a person.
	AgentID string
	// Place says where a JSON Pointer leads in the file, as line:column.
	Place func(pointer string) string
	// Expertise says that the profile states the agent's expertise, which a Musher on
	// specifications before 2.21.0 does not know.
	Expertise bool
	// Before is called once Musher is known to take specs of this caller, and before the
	// text leaves this machine.
	Before func()
}

// SendAgentSpec makes Musher keep the spec of the agent that is signed in. The answer is
// new only when that added a revision: Musher may have this text already, or take no specs
// in this organization.
//
// The text goes out only as an agent. A credential that no one has looked at yet is
// first tried with an empty document, which Musher refuses a person and an agent for
// different reasons.
//
// An error says what is wrong in words of this program only. What Musher answers is about
// a document that may hold a secret, so none of it is repeated. ErrSpecKeptInMusher is no
// trouble, and no later try changes it.
func (s *Service) SendAgentSpec(ctx context.Context, spec *AgentSpec) (*client.AgentSpecSent, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	wanted, err := s.wantsAgentSpec(ctx, organization.ID, spec)
	if err != nil {
		return nil, err
	}

	if !wanted {
		return &client.AgentSpecSent{}, nil
	}

	if spec.Before != nil {
		spec.Before()
	}

	sent, err := s.api.SendAgentSpec(ctx, organization.ID, spec.Text)
	if err == nil {
		return sent, nil
	}

	if refused := specNotTaken(err, spec); refused != nil {
		return nil, refused
	}

	return &client.AgentSpecSent{}, nil
}

// wantsAgentSpec reports whether Musher takes specs of the caller and may not have this one.
// An agent's key may not read what Musher has, so then it may.
func (s *Service) wantsAgentSpec(ctx context.Context, organizationID string, spec *AgentSpec) (bool, error) {
	if spec.AgentID != "" {
		found, err := s.api.GetAgentSpec(ctx, organizationID, spec.AgentID)

		switch {
		// Also when it is the same text, which is not sent: nobody would hear that the file
		// is not the original any more.
		case err == nil && found.ManagedBy == client.SpecManagedByMusher:
			return false, ErrSpecKeptInMusher
		case err == nil:
			return found.Spec == nil || found.Spec.SHA256 != spec.SHA256, nil
		case statusOf(err) != statusForbidden:
			return false, specNotTaken(err, spec)
		}
	}

	_, err := s.api.SendAgentSpec(ctx, organizationID, "")
	if err == nil || client.ProblemOf(err).Slug() == client.SlugSpecDocumentInvalid {
		return true, nil
	}

	return false, specNotTaken(err, spec)
}

// The statuses that a spec is answered with, beside 404.
const (
	statusUnauthorized = 401
	statusForbidden    = 403
	statusConflict     = 409
	statusTooLarge     = 413
	statusInvalid      = 422
	statusTooMany      = 429
	statusTrouble      = 500
)

func statusOf(err error) int {
	var statusErr *client.HTTPStatusError
	if errors.As(err, &statusErr) {
		return statusErr.Status
	}

	return 0
}

// diagnosticCode is what the code of a diagnostic looks like. Anything else is not shown.
var diagnosticCode = regexp.MustCompile(`^ERR_[A-Z0-9_]{1,60}$`)

// maxPlaces is how many problems of a refused spec are listed.
const maxPlaces = 3

// specNotTaken is what an answer about a spec means to a person. It is nil for the answer
// that specs are not taken here: 404 is what an organization without them gets, and an
// older Musher, and neither is anything a person can do something about.
func specNotTaken(err error, spec *AgentSpec) error {
	if IsNotFound(err) {
		return nil
	}

	var statusErr *client.HTTPStatusError
	if !errors.As(err, &statusErr) {
		return specUnanswered(err)
	}

	said := &clierrors.CLIError{
		Message: "Musher did not take the spec",
		Code:    statusErr.ExitCode(),
		// Without the detail and the problem, which are Musher's words.
		Cause: &client.HTTPStatusError{
			Operation: statusErr.Operation, Status: statusErr.Status, RequestID: statusErr.RequestID,
			TraceID: statusErr.TraceID, RetryAfter: statusErr.RetryAfter,
		},
	}

	slug := client.ProblemOf(err).Slug()
	if statusErr.Status == statusConflict && slug == client.SlugManagementLocked {
		return ErrSpecKeptInMusher
	}

	switch status := statusErr.Status; {
	case slug == client.SlugAgentSlugMismatch:
		said.Message += ": its metadata.slug is not the one Musher knows this agent by"
		said.Hint = "An agent keeps its slug. Put this agent's own back in the spec, or sign in as the agent the spec is about"
	case slug == client.SlugAgentSlugTaken:
		said.Message += ": another agent of the organization has its metadata.slug"
		said.Hint = "Give this agent a slug of its own, or sign in as the other agent"
	case slug == client.SlugResourceConflict && strings.Contains(statusErr.Detail, "revisions"):
		said.Message += ": it keeps no more revisions for this agent"
		said.Hint = "It has as many as it takes, and those stay as they are"
	case slug == client.SlugResourceConflict:
		said.Message += ": it takes one only from an agent that runs outside Musher"
	case status == statusUnauthorized:
		said.Message += ": it does not accept this credential"
	case status == statusForbidden:
		said.Message = "The spec was not sent, because this credential is not the agent's own"
		said.Hint = "Set MUSHER_API_KEY to the agent's own key, or unset it to sign the agent in"
	case status == statusTooLarge:
		said.Message += ": it is larger than Musher keeps"
	case status == statusInvalid && spec.Expertise && isProfileUnknown(statusErr.Problem):
		said.Message += ": it does not know spec.profile.expertise yet"
		said.Hint = "Nothing is wrong with the spec, and the agent runs all the same. " +
			"The first start after Musher learns the field sends it again. To have it kept before that, leave the field out"
	case status == statusInvalid:
		said.Message += ", though it passed the check here" + places(statusErr.Problem, spec)
		said.Hint = "Musher may check by another release of the specification than this musher"
	case status == statusTooMany:
		said.Code = clierrors.ExitRateLimited
		said.Message += ", because it is asked too often now"
		said.Hint = statusErr.HintValue()
	case status >= statusTrouble:
		// Trouble of Musher's passes, whichever status says so.
		said.Code = clierrors.ExitNetwork
		said.Message += ", because it has trouble now"
		said.Hint = statusErr.HintValue()
	default:
	}

	return said
}

// isProfileUnknown reports whether all that Musher found is a field of the profile that it
// does not know. It gives the place of the profile, and not the field's name.
func isProfileUnknown(problem *client.Problem) bool {
	return problem != nil && len(problem.Errors) == 1 &&
		problem.Errors[0].Code == "ERR_UNKNOWN_FIELD" && strings.HasPrefix(problem.Errors[0].Pointer, "/spec/profile")
}

func specUnanswered(err error) error {
	code := transportCode(err)

	said := "Musher did not say whether it has the spec"
	if code == clierrors.ExitTimeout {
		said = "Musher did not answer about the spec in time"
	}

	return clierrors.Wrap(code, said, err)
}

// places lists where in the file Musher found problems, and which.
func places(problem *client.Problem, spec *AgentSpec) string {
	if problem == nil || spec.Place == nil {
		return ""
	}

	found := make([]string, 0, maxPlaces)

	for i := range problem.Errors {
		item := &problem.Errors[i]
		if len(found) == maxPlaces || !diagnosticCode.MatchString(item.Code) {
			continue
		}

		found = append(found, item.Code+" at "+spec.Place(item.Pointer))
	}

	if len(found) == 0 {
		return ""
	}

	return ": " + strings.Join(found, ", ")
}
