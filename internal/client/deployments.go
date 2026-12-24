package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client/stream"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Stable route templates used in logs and errors. They never contain user data.
const (
	routeOrgDeployments   = "/v1/organizations/{org}/deployments"
	routeDeploymentByName = "/v1/organizations/{org}/deployments:byName"
	routeDeployBlueprint  = "/v1/organizations/{org}/deployments:deployBlueprint"
	routeDeployment       = "/v1/deployments/{id}"
	routeDeploymentAction = "/v1/deployments/{id}:{action}"
	routeDeploymentUpdate = "/v1/deployments/{id}:update"
	routeDeploymentRepl   = "/v1/deployments/{id}/replicas"
	routeDeploymentActs   = "/v1/deployments/{id}/activity"
	routeDeploymentLogs   = "/v1/deployments/{id}/log-entries"
)

// Lifecycle actions accepted by POST /v1/deployments/{id}:{action}.
//
// These are plain strings, not a Go enum: the platform's action vocabulary is
// additive, and a new verb must not break the build at every switch.
const (
	ActionRedeploy = "redeploy"
	ActionRetry    = "retry"
	ActionSuspend  = "suspend"
	ActionResume   = "resume"
	ActionCancel   = "cancel"
	ActionRestart  = "restart"
	ActionRollback = "rollback"
)

// Log streams accepted by the log-entries and log-tail routes.
const (
	// LogStreamRuntime is the workload's own output.
	LogStreamRuntime = "RUNTIME"
	// LogStreamSystem is the platform's account of the workload.
	LogStreamSystem = "SYSTEM"
	// LogStreamBuild is image build output.
	LogStreamBuild = "BUILD"
)

// logSeverityRanks orders the platform's severity vocabulary.
var logSeverityRanks = map[string]int{
	"TRACE": 0,
	"DEBUG": 1,
	"INFO":  2,
	"WARN":  3,
	// The platform's own words for WARN and FATAL.
	"WARNING":  3,
	"ERROR":    4,
	"FATAL":    5,
	"CRITICAL": 5,
}

// LogSeverityRank orders a log severity for minimum-severity filters. Unknown
// values rank above everything, so a new severity is never silently filtered
// away.
func LogSeverityRank(value string) int {
	rank, ok := logSeverityRanks[strings.ToUpper(strings.TrimSpace(value))]
	if !ok {
		return len(logSeverityRanks)
	}

	return rank
}

// APITime is a timestamp that decodes leniently.
//
// A deploy must never fail because one timestamp arrived in an unexpected
// shape. These values are only ever rendered as ages or omitted, so an
// unparsable input degrades to the zero time rather than to a decode error
// that aborts the whole command.
type APITime struct {
	time.Time
}

// timeLayouts are tried in order when decoding an APITime.
var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
}

// UnmarshalJSON decodes an RFC 3339 string, tolerating null, "" and a handful
// of naive-datetime spellings. It never returns an error.
func (t *APITime) UnmarshalJSON(data []byte) error {
	text := strings.Trim(strings.TrimSpace(string(data)), `"`)
	t.Time = time.Time{}

	if text == "" || text == "null" {
		return nil
	}

	for _, layout := range timeLayouts {
		if parsed, err := time.Parse(layout, text); err == nil {
			t.Time = parsed

			break
		}
	}

	return nil
}

// MarshalJSON emits RFC 3339, or null for the zero time.
func (t APITime) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}

	out, err := json.Marshal(t.Format(time.RFC3339Nano))
	if err != nil {
		return nil, repoerrors.Errorf("encode timestamp: %w", err)
	}

	return out, nil
}

// DeploymentMetadata identifies a deployment.
type DeploymentMetadata struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	OrganizationID string  `json:"organizationId,omitempty"`
	CreatedAt      APITime `json:"createdAt,omitzero"`
	UpdatedAt      APITime `json:"updatedAt,omitzero"`
	RowVersion     int     `json:"rowVersion,omitempty"`
}

// DeploymentSpec is the desired state of a deployment.
type DeploymentSpec struct {
	BlueprintID string `json:"blueprintId,omitempty"`
	// BlueprintVersion is the blueprint revision the deployment runs. It is
	// what lets a redeploy of an unchanged file be a no-op.
	BlueprintVersion int    `json:"blueprintVersion,omitempty"`
	EnvironmentID    string `json:"environmentId,omitempty"`
	ResolutionID     string `json:"resolutionId,omitempty"`
}

// DeploymentCondition is one entry of status.conditions.
type DeploymentCondition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// DeploymentError is the composed error the platform attaches to a failed
// deployment.
//
// Title, Detail, Remediation, Origin and IsRetryable are shipped on the wire
// precisely so a client can render them without owning a copy registry: the
// CLI maps them straight through and stays forward-compatible with error codes
// it has never heard of.
type DeploymentError struct {
	Code        string  `json:"code,omitempty"`
	Title       string  `json:"title,omitempty"`
	Detail      string  `json:"detail,omitempty"`
	Remediation string  `json:"remediation,omitempty"`
	IsRetryable bool    `json:"isRetryable,omitempty"`
	Origin      string  `json:"origin,omitempty"`
	OccurredAt  APITime `json:"occurredAt,omitzero"`
}

// Error origins. USER means the caller can fix it; PLATFORM and PROVIDER mean
// retrying or contacting support is the only recourse.
const (
	OriginUser     = "USER"
	OriginPlatform = "PLATFORM"
	OriginProvider = "PROVIDER"
)

// AllowedAction reports whether one lifecycle action is currently permitted.
type AllowedAction struct {
	Action    string `json:"action"`
	IsAllowed bool   `json:"isAllowed"`
	Reason    string `json:"reason,omitempty"`
}

// AllowedActions is the server's per-deployment action permission set.
//
// The member has shipped both as a list of {action,isAllowed} objects and as an
// object keyed by action name. Decoding accepts either, because guessing wrong
// would silently suppress every "run this to recover" hint the CLI offers.
type AllowedActions []AllowedAction

// UnmarshalJSON accepts both the array and the keyed-object representation.
func (a *AllowedActions) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*a = nil

		return nil
	}

	if strings.HasPrefix(trimmed, "[") {
		var list []AllowedAction
		if err := json.Unmarshal(data, &list); err != nil {
			return repoerrors.Errorf("decode allowedActions list: %w", err)
		}

		*a = list

		return nil
	}

	return a.unmarshalKeyed(data)
}

// unmarshalKeyed decodes the {"RETRY": {"isAllowed": true}} representation.
func (a *AllowedActions) unmarshalKeyed(data []byte) error {
	var keyed map[string]AllowedAction
	if err := json.Unmarshal(data, &keyed); err != nil {
		return repoerrors.Errorf("decode allowedActions object: %w", err)
	}

	list := make([]AllowedAction, 0, len(keyed))

	for name, entry := range keyed {
		if entry.Action == "" {
			entry.Action = name
		}

		list = append(list, entry)
	}

	*a = list

	return nil
}

// Allows reports whether action is currently permitted. Matching is
// case-insensitive so callers may pass either "retry" or "RETRY".
func (a AllowedActions) Allows(action string) bool {
	for _, entry := range a {
		if strings.EqualFold(entry.Action, action) {
			return entry.IsAllowed
		}
	}

	return false
}

// DeploymentStatus is the observed state of a deployment.
type DeploymentStatus struct {
	Phase          string                `json:"phase,omitempty"`
	Health         string                `json:"health,omitempty"`
	Readiness      string                `json:"readiness,omitempty"`
	Reason         string                `json:"reason,omitempty"`
	Conditions     []DeploymentCondition `json:"conditions,omitempty"`
	AllowedActions AllowedActions        `json:"allowedActions,omitempty"`
	Error          *DeploymentError      `json:"error,omitempty"`
	// Standing is the platform's own verdict on where the deployment stands.
	// It is nil when the response carries none: the platform answers null
	// from lifecycle actions, and an older platform omits it.
	Standing *DeploymentStanding `json:"standing,omitempty"`
	// Sources is the newest build of the git sources it is made from, or nil for a
	// deployment that has none.
	Sources *DeploymentSources `json:"sources,omitempty"`
}

// DeploymentStanding is the subset of status.standing the CLI reads.
//
// Since platform-api 31 (decision 0119, "a fault is never a phase") it is the
// only place a fault shows: a first deploy whose component fails stays
// PROVISIONING with IsFailed set, and an ACTIVE deployment with a broken
// replica stays ACTIVE with Attention DEGRADED.
type DeploymentStanding struct {
	// IsFailed is true when the deployment is FAILED, or a component failed
	// while it was provisioning.
	IsFailed bool `json:"isFailed"`
	// Attention is the most urgent reason it needs attention: FAILED,
	// DEGRADED, ENDPOINT_BLOCKED, PROVISIONING_OVERDUE or STALLED_DRAFT, or ""
	// (null) when it needs none.
	Attention string `json:"attention,omitempty"`
	// BlockingNode names the node that holds the deployment, or the one it
	// failed on; "" (null) when no single node does.
	BlockingNode string `json:"blockingNode,omitempty"`
}

// Deployment is a running (or failed) instance of a blueprint.
type Deployment struct {
	Metadata DeploymentMetadata `json:"metadata"`
	Spec     DeploymentSpec     `json:"spec"`
	Status   DeploymentStatus   `json:"status"`
}

// DeployBlueprintInput is the body of :deployBlueprint.
//
// The route declares additionalProperties:false, so this type carries exactly
// the members the contract names and nothing else.
type DeployBlueprintInput struct {
	BlueprintID   string         `json:"blueprintId"`
	Revision      int            `json:"revision"`
	Name          string         `json:"name"`
	EnvironmentID string         `json:"environmentId,omitempty"`
	Replicas      int            `json:"replicas,omitempty"`
	Parameters    map[string]any `json:"parameters,omitempty"`
}

// Refresh scopes accepted by :update. IMAGES re-resolves floating image tags
// without a new blueprint revision.
const (
	RefreshVariables   = "VARIABLES"
	RefreshImages      = "IMAGES"
	RefreshCompute     = "COMPUTE"
	RefreshConnections = "CONNECTIONS"
	RefreshSources     = "SOURCES"
)

// DeploymentUpdateInput is the body of POST /v1/deployments/{id}:update.
type DeploymentUpdateInput struct {
	// Revision moves the deployment to another published blueprint revision.
	Revision int `json:"revision,omitempty"`
	// Parameters replaces parameter values.
	Parameters map[string]any `json:"parameters,omitempty"`
	// Refresh re-resolves the named scopes in place.
	Refresh []string `json:"refresh,omitempty"`
}

// deploymentActionInput is the body shared by the lifecycle actions that take
// only a reason.
type deploymentActionInput struct {
	Reason string `json:"reason,omitempty"`
}

// deploymentRollbackInput is the body of :rollback. The route declares
// additionalProperties:false and requires recordId: the resolution record an
// earlier release of the deployment made current (a release's recordId).
type deploymentRollbackInput struct {
	Reason   string `json:"reason,omitempty"`
	RecordID string `json:"recordId"`
}

// Replica is one running instance of a component.
type Replica struct {
	ID    string `json:"replicaId,omitempty"`
	Index int    `json:"replicaIndex"`
	// ActualState is what the host reports, such as RUNNING. It is empty until
	// the replica has a host; Phase then says how far it is.
	ActualState string `json:"actualState,omitempty"`
	Phase       string `json:"phase,omitempty"`
	// Health is the platform's verdict: READY, PROGRESSING, UNREADY or FAILED.
	Health   string `json:"standing,omitempty"`
	Message  string `json:"standingMessage,omitempty"`
	Restarts int    `json:"restartCount,omitempty"`
}

// State is what the replica is doing, as closely as the platform knows.
func (r *Replica) State() string {
	if r.ActualState != "" {
		return r.ActualState
	}

	return r.Phase
}

// ReplicaGroup is one node of a deployment and its replicas.
type ReplicaGroup struct {
	Node        string    `json:"node,omitempty"`
	ComponentID string    `json:"componentId,omitempty"`
	Desired     int       `json:"desiredReplicas,omitempty"`
	Ready       int       `json:"readyReplicas,omitempty"`
	Replicas    []Replica `json:"instances,omitempty"`
	// StageMessage is a sentence saying how far the node's rollout is.
	StageMessage string `json:"rolloutStageMessage,omitempty"`
}

// ReplicaName names one of the group's replicas as the timeline does: node#0.
func (g *ReplicaGroup) ReplicaName(replica *Replica) string {
	return g.Node + "#" + strconv.Itoa(replica.Index)
}

// Activity is one entry of a deployment's human-readable timeline.
type Activity struct {
	ID string `json:"id,omitempty"`
	// EventKind is a dotted token naming what happened, such as
	// deployment.became_active or deployment.component_failed.
	EventKind  string        `json:"eventKind,omitempty"`
	OccurredAt APITime       `json:"occurredAt,omitzero"`
	IngestedAt APITime       `json:"ingestedAt,omitzero"`
	Actor      ActivityActor `json:"actor"`
	// Node is the Blueprint node the event is about, or "" for the whole
	// deployment.
	Node string `json:"node,omitempty"`
	// ReplicaIndex is the node's replica the event is about, or nil.
	ReplicaIndex *int `json:"replicaIndex,omitempty"`
	// Payload is the event kind's own context, such as reason or error_detail.
	Payload map[string]any `json:"payload,omitempty"`
	TraceID string         `json:"traceId,omitempty"`
}

// ActivityActor is the sanitized actor behind an activity entry.
type ActivityActor struct {
	// Kind is USER, RECONCILER, and so on.
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label,omitempty"`
}

// activityKindPrefix is dropped from an event kind when it is shown: every
// entry of a deployment's timeline is about the deployment.
const activityKindPrefix = "deployment."

// Message renders the entry as one line: what happened, to which node or
// replica, and why. The platform sends no prose of its own, only the kind and
// the payload.
func (a *Activity) Message() string {
	what := strings.TrimPrefix(a.EventKind, activityKindPrefix)
	what = strings.NewReplacer("_", " ", ".", " ").Replace(what)

	if a.Node != "" {
		subject := a.Node
		if a.ReplicaIndex != nil {
			subject += "#" + strconv.Itoa(*a.ReplicaIndex)
		}

		what += " (" + subject + ")"
	}

	if detail := a.detail(); detail != "" {
		what += ": " + detail
	}

	return what
}

// detail is the payload's most specific explanation, or "".
func (a *Activity) detail() string {
	for _, key := range []string{"error_detail", "reason", "message"} {
		if text, ok := a.Payload[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

// Activity severities, derived from the event kind.
const (
	ActivitySeverityInfo  = "INFO"
	ActivitySeverityWarn  = "WARN"
	ActivitySeverityError = "ERROR"
)

// Severity classifies the entry from its kind: a failure is an ERROR, a sign
// of trouble short of one is a WARN, and anything else is INFO.
func (a *Activity) Severity() string {
	kind := strings.ToLower(a.EventKind)

	switch {
	case strings.Contains(kind, "failed"):
		return ActivitySeverityError
	case containsAny(kind, "degraded", "failing", "unreachable", "timed_out", "exhausted", "quarantined", "severed"):
		return ActivitySeverityWarn
	default:
		return ActivitySeverityInfo
	}
}

func containsAny(text string, parts ...string) bool {
	for _, part := range parts {
		if strings.Contains(text, part) {
			return true
		}
	}

	return false
}

// LogEntry is one line of workload output.
type LogEntry struct {
	ID        string  `json:"id,omitempty"`
	Timestamp APITime `json:"occurredAt,omitzero"`
	// Stream is RUNTIME, BUILD or SYSTEM. The platform calls it the line's kind.
	Stream    string `json:"kind,omitempty"`
	Severity  string `json:"severity,omitempty"`
	Message   string `json:"message"`
	ReplicaID string `json:"replicaId,omitempty"`
	Node      string `json:"node,omitempty"`
}

// DeploymentFilter keeps only some deployments of a list. Empty keeps all.
type DeploymentFilter struct {
	EnvironmentID string
}

// ListDeployments returns one page of an organization's deployments.
func (c *Client) ListDeployments(
	ctx context.Context,
	orgID string,
	filter DeploymentFilter,
	limit int,
	cursor string,
) (*Page[Deployment], error) {
	query := pageQuery(limit, cursor)
	if filter.EnvironmentID != "" {
		query.Set("environment_id", filter.EnvironmentID)
	}

	page, _, err := do[Page[Deployment]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "deployments"},
		query:  query,
		op:     routeOrgDeployments,
	})

	return page, err
}

// GetDeploymentByName resolves a deployment by its user-assigned name.
//
// This is the natural-key read that makes `musher deploy` idempotent:
// create-vs-update is decided by looking the name up first, so re-running the
// same command converges instead of duplicating.
func (c *Client) GetDeploymentByName(ctx context.Context, orgID, name string) (*Deployment, error) {
	query := url.Values{}
	query.Set("name", name)

	deployment, _, err := do[Deployment](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "deployments:byName"},
		query:  query,
		op:     routeDeploymentByName,
	})

	return deployment, err
}

// DeployBlueprint creates a deployment from a published blueprint.
//
// The returned deployment is already PROVISIONING: there is no separate
// provisioning request to make afterwards.
func (c *Client) DeployBlueprint(
	ctx context.Context,
	orgID string,
	input DeployBlueprintInput,
) (*Deployment, error) {
	deployment, _, err := c.DeployBlueprintWithMeta(ctx, orgID, input)

	return deployment, err
}

// DeployBlueprintWithMeta is DeployBlueprint plus response correlation
// metadata, which `musher deploy` surfaces when the create itself fails.
func (c *Client) DeployBlueprintWithMeta(
	ctx context.Context,
	orgID string,
	input DeployBlueprintInput,
) (*Deployment, *ResponseMeta, error) {
	return do[Deployment](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "deployments:deployBlueprint"},
		body:   input,
		op:     routeDeployBlueprint,
	})
}

// GetDeployment reads a single deployment by id.
func (c *Client) GetDeployment(ctx context.Context, deploymentID string) (*Deployment, error) {
	deployment, _, err := do[Deployment](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "deployments", deploymentID},
		op:     routeDeployment,
	})

	return deployment, err
}

// UpdateDeployment moves a deployment to a new blueprint revision, changes
// its parameters, or refreshes it in place.
//
// This, not :redeploy, is how a new image reaches a running deployment:
// :redeploy replays the recorded resolution and cannot change what runs.
func (c *Client) UpdateDeployment(
	ctx context.Context,
	deploymentID string,
	input DeploymentUpdateInput,
) (*Deployment, error) {
	deployment, _, err := do[Deployment](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "deployments", deploymentID + ":update"},
		body:   input,
		op:     routeDeploymentUpdate,
	})

	return deployment, err
}

// DeploymentAction runs one lifecycle verb against a deployment.
//
// One method covers retry, suspend and cancel because the routes differ only in
// the verb. RollNodes covers restart and redeploy, which also take nodes.
func (c *Client) DeploymentAction(
	ctx context.Context,
	deploymentID, action, reason string,
) (*Deployment, error) {
	if action == ActionSuspend || action == ActionCancel {
		return c.deploymentAction(ctx, deploymentID, action, requiredReasonInput{Reason: reason})
	}

	return c.deploymentAction(ctx, deploymentID, action, deploymentActionInput{Reason: reason})
}

// RollbackDeployment makes an earlier resolution record of a deployment
// current again. recordID is the recordId of an earlier release of the
// deployment.
func (c *Client) RollbackDeployment(
	ctx context.Context,
	deploymentID, reason, recordID string,
) (*Deployment, error) {
	return c.deploymentAction(ctx, deploymentID, ActionRollback, deploymentRollbackInput{
		Reason:   reason,
		RecordID: recordID,
	})
}

func (c *Client) deploymentAction(
	ctx context.Context,
	deploymentID, action string,
	body any,
) (*Deployment, error) {
	deployment, _, err := do[Deployment](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "deployments", deploymentID + ":" + action},
		body:   body,
		op:     routeDeploymentAction,
	})

	return deployment, err
}

// ListReplicas returns the per-component replica groups of a deployment.
func (c *Client) ListReplicas(ctx context.Context, deploymentID string) ([]ReplicaGroup, error) {
	rollout, err := c.GetRollout(ctx, deploymentID)
	if err != nil {
		return nil, err
	}

	return rollout.Components, nil
}

// ListActivity returns one page of a deployment's timeline, newest first.
func (c *Client) ListActivity(
	ctx context.Context,
	deploymentID string,
	limit int,
	cursor string,
) (*Page[Activity], error) {
	return c.FilterActivity(ctx, deploymentID, ActivityFilter{}, limit, cursor)
}

// ListLogEntries returns the most recent log lines of a deployment, newest
// first. It reads as many pages as limit needs, and none for a limit of zero.
func (c *Client) ListLogEntries(
	ctx context.Context,
	deploymentID, logStream string,
	limit int,
) (*Page[LogEntry], error) {
	if limit <= 0 {
		return &Page[LogEntry]{}, nil
	}

	return Collect(ctx, limit, "", func(ctx context.Context, size int, cursor string) (*Page[LogEntry], error) {
		query := pageQuery(size, cursor)
		if logStream != "" {
			query.Set("stream", logStream)
		}

		page, _, err := do[Page[LogEntry]](ctx, c, request{
			method: http.MethodGet,
			path:   []string{"v1", "deployments", deploymentID, "log-entries"},
			query:  query,
			op:     routeDeploymentLogs,
		})

		return page, err
	})
}

// DeploymentEvents returns the ticket minter and stream opener for a
// deployment's server-sent event stream.
func (c *Client) DeploymentEvents(deploymentID string) (stream.Minter, stream.Opener) {
	return stream.NewDeploymentEvents(c.baseURL, c.bearer, c.streamingHTTPClient(), deploymentID)
}

// DeploymentLogs returns the ticket minter and stream opener for a
// deployment's log tail.
func (c *Client) DeploymentLogs(deploymentID string) (stream.Minter, stream.Opener) {
	return stream.NewDeploymentLogs(c.baseURL, c.bearer, c.streamingHTTPClient(), deploymentID)
}

// streamingHTTPClient derives an SSE-safe client from the configured one.
//
// It reuses the API client's transport — and so its custom CA bundle and proxy
// settings — but drops the overall timeout, which would otherwise sever every
// stream at DefaultTimeout and look like a server-side bug.
func (c *Client) streamingHTTPClient() *http.Client {
	streaming := &http.Client{Timeout: 0}

	transport, ok := c.httpClient.Transport.(*http.Transport)
	if !ok {
		return streaming
	}

	cloned := transport.Clone()
	cloned.ResponseHeaderTimeout = streamingHeaderTimeout
	// Compression buffers the stream, defeating incremental delivery.
	cloned.DisableCompression = true
	streaming.Transport = cloned

	return streaming
}

// pageQuery builds the shared limit/cursor pagination parameters.
func pageQuery(limit int, cursor string) url.Values {
	query := url.Values{}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}

	if cursor != "" {
		query.Set("cursor", cursor)
	}

	return query
}

// searchQuery is pageQuery for a list that can also be searched.
func searchQuery(search string, limit int, cursor string) url.Values {
	query := pageQuery(limit, cursor)
	if search != "" {
		query.Set("search", search)
	}

	return query
}
