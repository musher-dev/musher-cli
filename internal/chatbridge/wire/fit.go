package wire

import (
	"slices"
	"sort"
	"unicode/utf8"
)

// Shortened ends a text that had to be cut, so that whoever reads it knows that there
// was more.
const Shortened = "\n\n… [shortened: too long to send in full]"

// Fit is the envelope in at most room bytes of JSON. It reports false when no cut
// makes it fit, and then the envelope is as it was.
//
// The text of a reply is shortened. A history keeps its newest messages, and as much
// of the one before them as fits. A list of threads keeps its first ones, which are the
// newest. Both stay as large as fits on purpose. The relay cuts them again, for a
// smaller limit of its own, and that is what tells a member that there is more: the
// contract has no word for it that the bridge could send.
func (e *Envelope) Fit(room int) (Envelope, bool) {
	over := size(e) - room
	if over <= 0 {
		return *e, true
	}

	fitted := *e

	switch event := e.Event.(type) {
	case *MessageDelta:
		text, ok := shorten(event.Text, size(event.Text)-over)
		fitted.Event = &MessageDelta{event.Turn, text}

		return e.or(&fitted, ok)
	case *MessageSnapshot:
		text, ok := shorten(event.Text, size(event.Text)-over)
		fitted.Event = &MessageSnapshot{event.Turn, text}

		return e.or(&fitted, ok)
	case *TurnCompleted:
		if event.Text == nil {
			return *e, false
		}

		text, ok := shorten(*event.Text, size(*event.Text)-over)
		fitted.Event = &TurnCompleted{event.Turn, &text, event.Usage}

		return e.or(&fitted, ok)
	case *CommandResult:
		return e.fitResult(event, room)
	default:
		return *e, false
	}
}

func (e *Envelope) or(fitted *Envelope, ok bool) (Envelope, bool) {
	if !ok {
		return *e, false
	}

	return *fitted, true
}

func (e *Envelope) fitResult(result *CommandResult, room int) (Envelope, bool) {
	if result.Result == nil || (len(result.Result.Messages) == 0 && len(result.Result.Threads) == 0) {
		return *e, false
	}

	outcome, cut := *result.Result, *result
	cut.Result = &outcome
	fitted := Envelope{Seq: e.Seq, At: e.At, Event: &cut}

	if messages := outcome.Messages; len(messages) > 0 {
		outcome.Messages = []ThreadMessage{}
		outcome.Messages = newest(messages, room-size(&fitted))

		return e.or(&fitted, len(outcome.Messages) > 0)
	}

	threads := outcome.Threads
	outcome.Threads = []ThreadSummary{}
	left := room - size(&fitted)

	for index := range threads {
		if left -= size(threads[index]) + 1; left < 0 { // and its comma
			break
		}

		outcome.Threads = threads[:index+1]
	}

	return e.or(&fitted, len(outcome.Threads) > 0)
}

// newest are the last messages that fit in left bytes, in their order.
func newest(messages []ThreadMessage, left int) []ThreadMessage {
	var kept []ThreadMessage

	for _, row := range slices.Backward(messages) {
		cost := size(row) + 1 // and its comma
		if cost > left {
			if text, ok := shorten(row.Text, size(row.Text)-(cost-left)); ok {
				row.Text = text
				kept = append(kept, row)
			}

			break
		}

		kept = append(kept, row)
		left -= cost
	}

	slices.Reverse(kept)

	return kept
}

// shorten is the start of text and the mark, in at most room bytes of JSON. It reports
// false when not even one character fits. It never cuts a character.
func shorten(text string, room int) (string, bool) {
	left := room - size(Shortened)

	// Each byte of text is at least one of JSON.
	longest := min(len(text), max(left, 0))
	end := sort.Search(longest, func(at int) bool { return size(text[:startOf(text, at+1)]) > left })
	end = startOf(text, end)

	return text[:end] + Shortened, end > 0
}

// startOf is the start of the character that the byte at is in.
func startOf(text string, at int) int {
	for at > 0 && at < len(text) && !utf8.RuneStart(text[at]) {
		at--
	}

	return at
}

// size is how many bytes of JSON a value is. What cannot be encoded has none, and is
// found when it is sent.
func size(value any) int {
	if envelope, ok := value.(*Envelope); ok {
		text, err := envelope.Encode()
		if err != nil {
			return 0
		}

		return len(text)
	}

	text, err := encode(value)
	if err != nil {
		return 0
	}

	return len(text)
}
