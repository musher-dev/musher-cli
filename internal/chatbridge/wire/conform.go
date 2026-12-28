package wire

import (
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// The longest texts that the contract takes, in characters.
const (
	maxID      = 256
	maxLabel   = 1024
	maxSummary = 2001
)

// ellipsis ends a text that Clip cut.
const ellipsis = "…"

// Clip is text in at most limit characters and an ellipsis.
func Clip(text string, limit int) string {
	count := 0

	for at := range text {
		if count == limit {
			return text[:at] + ellipsis
		}

		count++
	}

	return text
}

// Conform is the event with what a harness said made to fit the contract. The relay
// refuses a whole batch for one field that does not. It reports false for an event
// that cannot be sent, because it names no thread or turn that the relay can take.
func Conform(event Event) (Event, bool) { return event.conform() }

// IsID reports whether the contract takes text as the id of something.
func IsID(text string) bool { return text != "" && utf8.RuneCountInString(text) <= maxID }

func optionalID(text *string) *string {
	if text == nil || !IsID(*text) {
		return nil
	}

	return text
}

func label(text *string, limit int) *string {
	if text == nil {
		return nil
	}

	cut := Clip(*text, limit-1)

	return &cut
}

func moment(text *string) *string {
	if text == nil {
		return nil
	}

	if _, err := time.Parse(time.RFC3339, *text); err != nil {
		return nil
	}

	return text
}

func count(number *int64) *int64 {
	if number == nil || *number < 0 {
		return nil
	}

	return number
}

func (p Problem) conform() Problem {
	p.Detail = Clip(p.Detail, maxLabel-1)

	return p
}

func (t Turn) isKnown() bool { return IsID(t.ThreadID) && IsID(t.TurnID) }

func (d Doing) conform() Doing {
	d.TurnID = optionalID(d.TurnID)

	return d
}

func (e *BridgeStatus) conform() (Event, bool) { return e, true }

func (e *CommandResult) conform() (Event, bool) {
	fitted := *e

	if e.Error != nil {
		problem := e.Error.conform()
		fitted.Error = &problem
	}

	if e.Result != nil {
		outcome, ok := e.Result.conform()
		if !ok {
			return Failed(e.CommandID, HarnessError, "the agent's answer has an id that Musher cannot take"), e.isAnswerable()
		}

		fitted.Result = outcome
	}

	return &fitted, e.isAnswerable()
}

func (e *CommandResult) isAnswerable() bool { return uuid.Validate(e.CommandID) == nil }

func (o *Outcome) conform() (*Outcome, bool) {
	if (o.Thread != nil && !IsID(o.Thread.ID)) || (o.TurnID != "" && !IsID(o.TurnID)) {
		return nil, false
	}

	fitted := *o

	if o.Threads != nil {
		fitted.Threads = make([]ThreadSummary, 0, len(o.Threads))
	}

	for _, thread := range o.Threads {
		if IsID(thread.ID) {
			thread.Title = label(thread.Title, maxLabel)
			thread.CreatedAt, thread.UpdatedAt = moment(thread.CreatedAt), moment(thread.UpdatedAt)
			fitted.Threads = append(fitted.Threads, thread)
		}
	}

	fitted.Messages = slices.Clone(o.Messages)

	for index := range fitted.Messages {
		row := &fitted.Messages[index]
		row.ID, row.CreatedAt = optionalID(row.ID), moment(row.CreatedAt)
		row.ToolName, row.Note = label(row.ToolName, maxLabel), label(row.Note, maxLabel)
	}

	return &fitted, true
}

func (e *TurnStarted) conform() (Event, bool) {
	return e, e.isKnown() && uuid.Validate(e.CommandID) == nil
}

func (e *MessageDelta) conform() (Event, bool) { return e, e.isKnown() && e.Text != "" }

func (e *MessageSnapshot) conform() (Event, bool) { return e, e.isKnown() && e.Text != "" }

func (e *ToolStarted) conform() (Event, bool) {
	return &ToolStarted{
		Doing: e.Doing.conform(), ToolCallID: optionalID(e.ToolCallID),
		Name: label(e.Name, maxLabel), Summary: label(e.Summary, maxSummary),
	}, IsID(e.ThreadID)
}

func (e *ToolCompleted) conform() (Event, bool) {
	return &ToolCompleted{
		Doing: e.Doing.conform(), ToolCallID: optionalID(e.ToolCallID), Name: label(e.Name, maxLabel), Status: e.Status,
	}, IsID(e.ThreadID)
}

func (e *ApprovalRequested) conform() (Event, bool) {
	fitted := *e
	fitted.Doing = e.Doing.conform()
	fitted.Summary = Clip(e.Summary, maxSummary-1)
	fitted.ExpiresAt = moment(e.ExpiresAt)
	fitted.Choices = nil

	// The relay refuses a choice that is offered twice.
	for _, choice := range e.Choices {
		if !slices.Contains(fitted.Choices, choice) {
			fitted.Choices = append(fitted.Choices, choice)
		}
	}

	return &fitted, IsID(e.ThreadID) && IsID(e.ApprovalID) && len(fitted.Choices) > 0
}

func (e *ApprovalSettled) conform() (Event, bool) {
	return &ApprovalSettled{Doing: e.Doing.conform(), ApprovalID: e.ApprovalID, Choice: e.Choice},
		IsID(e.ThreadID) && IsID(e.ApprovalID)
}

func (e *TurnCompleted) conform() (Event, bool) {
	fitted := *e

	if e.Usage != nil {
		fitted.Usage = &Usage{
			InputTokens: count(e.Usage.InputTokens), OutputTokens: count(e.Usage.OutputTokens),
			CacheReadTokens: count(e.Usage.CacheReadTokens), CacheWriteTokens: count(e.Usage.CacheWriteTokens),
			ModelCalls: count(e.Usage.ModelCalls),
		}
	}

	return &fitted, e.isKnown()
}

func (e *TurnFailed) conform() (Event, bool) {
	return &TurnFailed{Turn: e.Turn, Problem: e.Problem.conform()}, e.isKnown()
}

func (e *TurnAborted) conform() (Event, bool) { return e, e.isKnown() }
