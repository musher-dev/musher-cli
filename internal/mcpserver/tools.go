package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// How much of a list one answer holds.
const (
	defaultRows   = 50
	maxRows       = 200
	defaultClosed = 20
	historyEvents = 30

	// maxListBytes is how long the rows of one list may be together. Fifty with
	// the longest texts would fill an agent's context.
	maxListBytes = 32 << 10
)

// tool is one tool, and who has it.
type tool struct {
	name  string
	roles []deskwork.Role
	add   func(server *mcp.Server, current *session) error
}

func (t *tool) allows(role deskwork.Role) bool { return slices.Contains(t.roles, role) }

var (
	everyone    = []deskwork.Role{deskwork.RoleCoordinator, deskwork.RoleWorker, deskwork.RoleFeeder}
	onItem      = []deskwork.Role{deskwork.RoleCoordinator, deskwork.RoleWorker}
	coordinator = []deskwork.Role{deskwork.RoleCoordinator}
)

// tools are all the tools, in the order a client lists them. Their names begin
// with the verb, as those of Musher's hosted server do.
var tools = []*tool{
	newTool("list_work", "List work", everyone, reads,
		"List the desk's work in order, one short line for each item, with how much is in progress, ready and blocked. "+
			"Closed work is left out unless asked for, and more and moreClosed say how many items were. Use get_work for all that one item says.",
		(*session).list),
	newTool("get_work", "Get a work item", everyone, reads,
		"Read one work item whole: summary, notes, links, checks and blocks with their ids, and the generation an edit needs.",
		(*session).get),
	newTool("add_work", "Add work", everyone, changes,
		"Add a work item to the backlog. Only a title is required. Give source when the work comes from somewhere, such as "+
			"a GitHub issue: the same source again returns the item it made, with the source refreshed by a newer reading, and never a second one. "+
			"An item whose source is URGENT goes to the top.",
		(*session).addWork),
	newTool("update_work", "Update a work item", onItem, changes,
		"Change an open work item: its text, links, checks and blocks, and mark it ready. All of it happens, or none. "+
			"To change title, summary or notes, send the generation you read. A block never moves an item.",
		(*session).update),
	newTool("move_work", "Move a work item", coordinator, repeats,
		"Change where an open item stands in the order. The order alone decides what comes next.",
		(*session).move),
	newTool("take_work", "Take work", coordinator, changes,
		"Start an item, so that it is yours to answer for. Without ref, takes the next one: the first READY item that nothing "+
			"blocks. Taking an item you hold already succeeds and can change its delegate, so with ref it is safe to repeat. "+
			"Without ref, each call takes another item.",
		(*session).take),
	newTool("return_work", "Put work back", coordinator, repeats,
		"Put an item you hold back on the list, in its place, for somebody to take later. With reopen, put a closed "+
			"item back at the bottom of the backlog.",
		(*session).giveBack),
	newTool("close_work", "Close a work item", onItem, repeats,
		"End an item and say how. One in progress is ended by its holder or its delegate. COMPLETED needs every check met or dropped, and a result unless a check is met.",
		(*session).closeWork),
}

// hints is what a tool tells a client about its effects. None is destructive:
// nothing is deleted, and the log keeps every text an edit replaced. None reaches
// beyond this machine.
type hints struct{ readOnly, idempotent bool }

var (
	reads   = hints{readOnly: true, idempotent: true}
	repeats = hints{idempotent: true}
	changes = hints{}
)

// newTool describes a tool whose answer is one compact line of JSON. The answer
// is not repeated as structured content: a model would pay for it twice.
func newTool[In any](
	name, title string, roles []deskwork.Role, effect hints, description string,
	run func(current *session, ctx context.Context, input *In) (any, error),
) *tool {
	add := func(server *mcp.Server, current *session) error {
		schema, err := inputSchema[In]()
		if err != nil {
			return err
		}

		fitToRole(schema, &current.Caller)

		no := false

		mcp.AddTool(server, &mcp.Tool{
			Name: name, Title: title, Description: description, InputSchema: schema,
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint: effect.readOnly, IdempotentHint: effect.idempotent, DestructiveHint: &no, OpenWorldHint: &no,
			},
		}, func(ctx context.Context, _ *mcp.CallToolRequest, input In) (*mcp.CallToolResult, any, error) {
			answer, err := run(current, ctx, &input)
			if err != nil {
				return nil, nil, explain(err)
			}

			text, err := json.Marshal(answer)
			if err != nil {
				return nil, nil, repoerrors.Errorf("write the answer: %w", err)
			}

			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}}, nil, nil
		})

		return nil
	}

	return &tool{name: name, roles: roles, add: add}
}

// fitToRole leaves out of a worker's tools what it may not ask for, and lets it
// leave out which item it means: it has one.
func fitToRole(schema *jsonschema.Schema, caller *deskwork.Caller) {
	if caller.Role != deskwork.RoleWorker {
		return
	}

	delete(schema.Properties, "reopen")

	if ref, has := schema.Properties["ref"]; has {
		ref.Description = "The item's ref. Left out, it is yours, " + caller.Item + "."
		schema.Required = slices.DeleteFunc(schema.Required, func(name string) bool { return name == "ref" })
	}
}

// explain turns a failure into what an agent can act on. A refusal says it
// itself.
func explain(err error) error {
	if deskwork.CodeOf(err) != "" || errors.Is(err, context.Canceled) {
		return err
	}

	return repoerrors.Errorf(
		"UNAVAILABLE: The worklist could not be used, and nothing was changed: %w. "+
			"Try once more. If it fails again, go on with the work and tell a person that the worklist is not being kept", err)
}

// item is the ref a call is about: a worker's own, if it names none.
func (s *session) item(ref string) string {
	if ref == "" && s.Caller.Role == deskwork.RoleWorker {
		return s.Caller.Item
	}

	return ref
}

func (s *session) apply(ctx context.Context, actions ...deskwork.Action) (*receipt, *deskwork.Result, error) {
	result, err := s.service.Apply(ctx, s.Desk, s.Caller, actions...)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // a refusal says what failed
	}

	return newReceipt(result), result, nil
}

type listInput struct {
	Phase  deskwork.Phase `json:"phase,omitempty" jsonschema:"Only items in this phase."`
	Closed int            `json:"closed,omitempty" jsonschema:"How many of the latest closed items to add. Default 0, or 20 with phase CLOSED."`
	Limit  int            `json:"limit,omitempty" jsonschema:"The most items to list. Default 50, at most 200."`
}

func (s *session) list(ctx context.Context, input *listInput) (any, error) {
	closed := min(max(input.Closed, 0), maxRows)
	if input.Phase == deskwork.PhaseClosed && closed == 0 {
		closed = defaultClosed
	}

	// The service reads 0 as all of them, so ask for one and leave it out.
	found, err := s.service.List(ctx, s.Desk, max(closed, 1))
	if err != nil {
		return nil, err //nolint:wrapcheck // a refusal says what failed
	}

	limit := input.Limit
	if limit <= 0 {
		limit = defaultRows
	}

	limit = min(limit, maxRows)

	answer := &listing{
		Desk: s.Desk, InProgressLimit: found.Limit, Items: []row{},
		InProgress: found.Count(deskwork.PhaseInProgress), Ready: found.Count(deskwork.PhaseReady),
		Backlog: found.Count(deskwork.PhaseBacklog),
	}

	if next, waiting := found.Next(); waiting {
		answer.Next = next.Ref
	}

	if input.Phase == "" || input.Phase == deskwork.PhaseClosed {
		answer.MoreClosed = found.MoreClosed
	}

	for i := range found.Items {
		item := &found.Items[i]

		if len(item.Blocks) > 0 {
			answer.Blocked++
		}

		switch {
		case input.Phase != "" && item.Phase != input.Phase:
		case !item.IsOpen() && closed == 0:
			answer.MoreClosed++
		default:
			line := newRow(item, s.Now())
			if err := answer.add(&line, limit); err != nil {
				return nil, err
			}
		}
	}

	if len(answer.Items) > 0 {
		answer.Notice = dataNotice
	}

	return answer, nil
}

// add puts a row in the list, or counts it when the list is full.
func (l *listing) add(line *row, limit int) error {
	if l.Note != "" || len(l.Items) == limit {
		l.More++

		return nil
	}

	encoded, err := json.Marshal(line)
	if err != nil {
		return repoerrors.Errorf("write the answer: %w", err)
	}

	if l.size += len(encoded); l.size > maxListBytes {
		l.More++
		l.Note = "The list was cut to keep this answer short, and a higher limit does not help. " +
			"Ask for one phase, or for an item by its ref with get_work."

		return nil
	}

	l.Items = append(l.Items, *line)

	return nil
}

type getInput struct {
	Ref     string `json:"ref" jsonschema:"The item's ref, such as w-7k3f."`
	History bool   `json:"history,omitempty" jsonschema:"Add who did what to it and when, the latest 30."`
}

func (s *session) get(ctx context.Context, input *getInput) (any, error) {
	record, err := s.service.Get(ctx, s.Desk, s.item(input.Ref))
	if err != nil {
		return nil, err //nolint:wrapcheck // a refusal says what failed
	}

	answer := &detail{Item: record.Item, Notice: dataNotice}

	if input.History {
		for i := max(len(record.History)-historyEvents, 0); i < len(record.History); i++ {
			done := &record.History[i]
			answer.History = append(answer.History, event{At: done.At, By: done.Actor.Name, Action: done.Action})
		}
	}

	return answer, nil
}

type addInput struct {
	Title   string           `json:"title" jsonschema:"What the work is, on one line of at most 200 characters."`
	Summary string           `json:"summary,omitempty" jsonschema:"What will be different, and why. At most 1,000 characters."`
	Source  *deskwork.Source `json:"source,omitempty" jsonschema:"Where the work comes from. system and externalId together name it, such as github and acme/app#12. title is its title there now. When the item exists, what you leave out stays, but a feeder gives all of it."`
	Links   []deskwork.Link  `json:"links,omitempty" jsonschema:"https links to where the details live."`
	Checks  []string         `json:"checks,omitempty" jsonschema:"Sentences that say when it is done, each one that can be shown to hold."`
	Notes   string           `json:"notes,omitempty" jsonschema:"Markdown with what the next person needs and no link holds."`
	Reopen  bool             `json:"reopen,omitempty" jsonschema:"If this source's item is closed, put it back in the backlog, at the top if the source is URGENT. The answer then says reopened."`
}

func (s *session) addWork(ctx context.Context, input *addInput) (any, error) {
	adding := &deskwork.Add{
		Title: input.Title, Summary: input.Summary, Source: input.Source, Links: input.Links,
		Notes: input.Notes, Reopen: input.Reopen,
	}

	for _, sentence := range input.Checks {
		adding.Checks = append(adding.Checks, deskwork.NewCheck{Sentence: sentence})
	}

	answer, result, err := s.apply(ctx, adding)
	if err != nil {
		return nil, err
	}

	answer.Created = &result.Created

	return answer, nil
}

type updateInput struct {
	Ref          string           `json:"ref" jsonschema:"The item's ref, such as w-7k3f."`
	Generation   *int             `json:"generation,omitempty" jsonschema:"The generation you read. Needed to change title, summary or notes."`
	Title        *string          `json:"title,omitempty" jsonschema:"Replaces the title."`
	Summary      *string          `json:"summary,omitempty" jsonschema:"Replaces the summary: what will be different, and why."`
	Standing     *string          `json:"standing,omitempty" jsonschema:"Where it stands now and what comes next, at most 500 characters. Replaces the last one."`
	Notes        *string          `json:"notes,omitempty" jsonschema:"Replaces the notes, in Markdown."`
	Links        *[]deskwork.Link `json:"links,omitempty" jsonschema:"Replaces all the links."`
	AddChecks    []string         `json:"addChecks,omitempty" jsonschema:"Sentences that say when it is done."`
	MeetChecks   []meetInput      `json:"meetChecks,omitempty" jsonschema:"Checks that now hold, each with evidence or evidenceLink."`
	DropChecks   []dropInput      `json:"dropChecks,omitempty" jsonschema:"Checks that no longer apply."`
	RewordChecks []rewordInput    `json:"rewordChecks,omitempty" jsonschema:"New sentences for checks that are still open."`
	AddBlocks    []blockInput     `json:"addBlocks,omitempty" jsonschema:"What the item waits for."`
	RemoveBlocks []string         `json:"removeBlocks,omitempty" jsonschema:"Ids of blocks it no longer waits for."`
	Ready        bool             `json:"ready,omitempty" jsonschema:"Make a BACKLOG item READY. It needs a summary and a check."`
}

type meetInput struct {
	ID           string `json:"id"`
	Evidence     string `json:"evidence,omitempty" jsonschema:"What shows it, at most 500 characters."`
	EvidenceLink string `json:"evidenceLink,omitempty" jsonschema:"An https link to what shows it."`
}

type dropInput struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type rewordInput struct {
	ID       string `json:"id"`
	Sentence string `json:"sentence"`
}

type blockInput struct {
	Reason deskwork.BlockReason `json:"reason" jsonschema:"INPUT: a person's answer. DEPENDENCY: other work. EXTERNAL: something else outside the desk."`
	Note   string               `json:"note" jsonschema:"What it waits for, at most 280 characters."`
	Link   string               `json:"link,omitempty" jsonschema:"An https link. INPUT needs one, to where a person answers."`
	Item   string               `json:"item,omitempty" jsonschema:"For DEPENDENCY, the ref of the item it waits for."`
}

// actions puts an update's parts in the order in which they can depend on one
// another: what the item says, then its checks and blocks, then READY.
func (u *updateInput) actions(ref string) []deskwork.Action {
	var steps []deskwork.Action

	if u.Generation != nil || u.Title != nil || u.Summary != nil || u.Standing != nil || u.Notes != nil || u.Links != nil {
		steps = append(steps, &deskwork.Describe{
			Ref: ref, Generation: u.Generation,
			Title: u.Title, Summary: u.Summary, Standing: u.Standing, Notes: u.Notes, Links: u.Links,
		})
	}

	for _, sentence := range u.AddChecks {
		steps = append(steps, &deskwork.AddCheck{Ref: ref, Sentence: sentence})
	}

	for _, check := range u.RewordChecks {
		steps = append(steps, &deskwork.RewordCheck{Ref: ref, CheckID: check.ID, Sentence: check.Sentence})
	}

	for _, check := range u.MeetChecks {
		steps = append(steps, &deskwork.MeetCheck{
			Ref: ref, CheckID: check.ID, Evidence: check.Evidence, EvidenceLink: check.EvidenceLink,
		})
	}

	for _, check := range u.DropChecks {
		steps = append(steps, &deskwork.DropCheck{Ref: ref, CheckID: check.ID, Reason: check.Reason})
	}

	for _, block := range u.RemoveBlocks {
		steps = append(steps, &deskwork.RemoveBlock{Ref: ref, BlockID: block})
	}

	for _, block := range u.AddBlocks {
		steps = append(steps, &deskwork.AddBlock{
			Ref: ref, Reason: block.Reason, Note: block.Note, Link: block.Link, Item: block.Item,
		})
	}

	if u.Ready {
		steps = append(steps, &deskwork.Shape{Ref: ref})
	}

	return steps
}

func (s *session) update(ctx context.Context, input *updateInput) (any, error) {
	steps := input.actions(s.item(input.Ref))
	if len(steps) == 0 {
		return nil, &deskwork.RefusalError{
			Code: deskwork.CodeInvalid, Message: "The update changes nothing", Next: "Send at least one field to change",
		}
	}

	answer, _, err := s.apply(ctx, steps...)
	if err != nil {
		return nil, err
	}

	return answer, nil
}

type moveInput struct {
	Ref    string            `json:"ref" jsonschema:"The item to move."`
	To     deskwork.Position `json:"to,omitempty" jsonschema:"To one end of the list. Give this, before or after."`
	Before string            `json:"before,omitempty" jsonschema:"The ref of the open item to put it before."`
	After  string            `json:"after,omitempty" jsonschema:"The ref of the open item to put it after."`
}

func (s *session) move(ctx context.Context, input *moveInput) (any, error) {
	answer, _, err := s.apply(ctx, &deskwork.Move{Ref: input.Ref, To: input.To, Before: input.Before, After: input.After})
	if err != nil {
		return nil, err
	}

	return answer, nil
}

type takeInput struct {
	Ref      string `json:"ref,omitempty" jsonschema:"The item to take. Left out, the next one."`
	Delegate string `json:"delegate,omitempty" jsonschema:"The name of the worker who will do it, if not you."`
}

func (s *session) take(ctx context.Context, input *takeInput) (any, error) {
	taking := &deskwork.Take{Ref: input.Ref, Next: input.Ref == ""}
	if input.Delegate != "" {
		taking.Delegate = &deskwork.Party{Name: input.Delegate}
	}

	answer, result, err := s.apply(ctx, taking)
	if err != nil {
		return nil, err
	}

	answer.AlsoHolding = result.Holding

	if result.OverLimit() {
		answer.Warning = fmt.Sprintf(
			"%d items are in progress and the desk means to have at most %d. Finish or put back one before you take more.",
			result.InProgress, result.Limit)
	}

	return answer, nil
}

type returnInput struct {
	Ref    string `json:"ref" jsonschema:"The item's ref, such as w-7k3f."`
	Reopen bool   `json:"reopen,omitempty" jsonschema:"The item is closed: reopen it."`
}

func (s *session) giveBack(ctx context.Context, input *returnInput) (any, error) {
	var action deskwork.Action = &deskwork.Return{Ref: input.Ref}
	if input.Reopen {
		action = &deskwork.Reopen{Ref: input.Ref}
	}

	answer, _, err := s.apply(ctx, action)
	if err != nil {
		return nil, err
	}

	return answer, nil
}

type closeInput struct {
	Ref     string           `json:"ref" jsonschema:"The item's ref, such as w-7k3f."`
	Outcome deskwork.Outcome `json:"outcome" jsonschema:"How it ended."`
	Result  string           `json:"result,omitempty" jsonschema:"What came of it, at most 2,000 characters."`
}

func (s *session) closeWork(ctx context.Context, input *closeInput) (any, error) {
	answer, _, err := s.apply(ctx, &deskwork.Close{Ref: s.item(input.Ref), Outcome: input.Outcome, Result: input.Result})
	if err != nil {
		return nil, err
	}

	return answer, nil
}
