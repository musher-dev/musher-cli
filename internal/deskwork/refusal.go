package deskwork

import (
	"errors"
	"fmt"
)

// Code is the stable word for why a change was refused.
type Code string

// The refusals. All but CodeInvalid are the contract's own; that one is for a
// value the shape of an item does not allow.
const (
	CodeNotShaped    Code = "NOT_SHAPED"
	CodeAlreadyTaken Code = "ALREADY_TAKEN"
	CodeNotHolder    Code = "NOT_HOLDER"
	CodeNothingReady Code = "NOTHING_READY"
	CodeChecksOpen   Code = "CHECKS_OPEN"
	CodeResultNeeded Code = "RESULT_NEEDED"
	CodeWrongPhase   Code = "WRONG_PHASE"
	CodeCheckSettled Code = "CHECK_SETTLED"
	CodeConflict     Code = "CONFLICT"
	CodeNotFound     Code = "NOT_FOUND"
	CodeNotAllowed   Code = "NOT_ALLOWED"
	CodeInvalid      Code = "INVALID"
)

// RefusalError is a change the rules do not allow. Nothing was written.
type RefusalError struct {
	Code Code
	// Message says what is wrong, and Next what to do about it.
	Message string
	Next    string
}

// Error gives the code, the reason and the next step on one line.
func (r *RefusalError) Error() string {
	text := string(r.Code) + ": " + r.Message + "."
	if r.Next != "" {
		text += " " + r.Next + "."
	}

	return text
}

// CodeOf is the code of a refusal, or "" for any other error.
func CodeOf(err error) Code {
	var refusal *RefusalError
	if errors.As(err, &refusal) {
		return refusal.Code
	}

	return ""
}

// refuse builds a refusal. next is the step that helps, without its full stop.
func refuse(code Code, next, format string, args ...any) error {
	return &RefusalError{Code: code, Message: fmt.Sprintf(format, args...), Next: next}
}
