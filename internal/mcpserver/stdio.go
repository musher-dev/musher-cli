package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// lastAnswers is how long calls may still take once the client has closed its
// end. A change waits at most 15 seconds for other processes.
const lastAnswers = 30 * time.Second

// cancelNotice is the message with which a client gives up on a call.
const cancelNotice = "notifications/cancelled" //nolint:misspell // the protocol spells it so

// calls are the calls a client is waiting for.
//
// The SDK cancels what it is working on when its input ends, so a client that
// sends a call and closes stdin would get no answer and not know whether the
// change was made. calls keeps the end of the input back until every call that
// was read has its answer. It watches the bytes, and not the SDK's connection,
// because the SDK expects methods of its own on that.
type calls struct {
	mu      sync.Mutex
	waiting map[string]int
	broken  bool
	changed chan struct{}
}

func newCalls() *calls {
	return &calls{waiting: map[string]int{}, changed: make(chan struct{})}
}

// message is what tells a call, an answer and a cancellation apart.
type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		RequestID json.RawMessage `json:"requestId"`
	} `json:"params"`
}

// note counts the messages of one line. A line that is no message is the SDK's
// to refuse.
func (c *calls) note(line []byte) {
	line = bytes.TrimSpace(line)

	var messages []json.RawMessage
	if !bytes.HasPrefix(line, []byte("[")) || json.Unmarshal(line, &messages) != nil {
		messages = []json.RawMessage{line}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	for _, raw := range messages {
		// Params of another shape fail to decode, after ID and Method did.
		var each message
		if err := json.Unmarshal(raw, &each); err != nil && each.Method == "" {
			continue
		}

		switch id := sameID(each.ID); {
		case each.Method == cancelNotice:
			delete(c.waiting, sameID(each.Params.RequestID)) // it may get no answer
		case id == "":
		case each.Method != "":
			c.waiting[id]++
		case c.waiting[id] > 1:
			c.waiting[id]--
		default:
			delete(c.waiting, id)
		}
	}

	c.wake()
}

// sameID spells an ID one way: a client may write 1.0 where the SDK answers 1. It
// is empty when there is none.
func sameID(raw json.RawMessage) string {
	var id any
	if json.Unmarshal(raw, &id) != nil || id == nil {
		return ""
	}

	return fmt.Sprintf("%T %v", id, id)
}

// giveUp says that no answer can reach the client any more.
func (c *calls) giveUp() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.broken = true
	c.wake()
}

func (c *calls) wake() {
	close(c.changed)
	c.changed = make(chan struct{})
}

func (c *calls) unanswered() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return len(c.waiting)
}

// settle waits until every call has its answer, or none can come.
func (c *calls) settle(stopped <-chan struct{}, patience time.Duration) {
	timeout := time.NewTimer(patience)
	defer timeout.Stop()

	for {
		c.mu.Lock()
		done, changed := c.broken || len(c.waiting) == 0, c.changed
		c.mu.Unlock()

		if done {
			return
		}

		select {
		case <-changed:
		case <-stopped:
			return
		case <-timeout.C:
			return
		}
	}
}

// input is the client's messages. Its end comes when the calls have settled.
type input struct {
	from     io.Reader
	calls    *calls
	patience time.Duration
	// done is closed when the server is told to stop.
	done <-chan struct{}
	line []byte
}

// Read implements io.Reader.
func (i *input) Read(buffer []byte) (int, error) {
	count, err := i.from.Read(buffer)
	i.line = append(i.line, buffer[:count]...)

	for {
		line, rest, whole := bytes.Cut(i.line, []byte("\n"))
		if !whole {
			break
		}

		i.calls.note(line)
		i.line = rest
	}

	if !errors.Is(err, io.EOF) {
		return count, err //nolint:wrapcheck // a reader hands on the error it got
	}

	if len(i.line) > 0 {
		i.calls.note(i.line) // the last line needs no newline
		i.line = nil
	}

	if count > 0 {
		return count, nil // the end comes with the next read, once these are read
	}

	i.calls.settle(i.done, i.patience)

	return 0, io.EOF
}

// Close implements io.Closer. The stream is not the session's to close.
func (*input) Close() error { return nil }

// output is the server's messages, each of which the SDK writes whole.
type output struct {
	into  io.Writer
	calls *calls
}

// Write implements io.Writer.
func (o *output) Write(message []byte) (int, error) {
	count, err := o.into.Write(message)
	if err != nil {
		o.calls.giveUp()

		return count, err //nolint:wrapcheck // a writer hands on the error it got
	}

	o.calls.note(message)

	return count, nil
}

// Close implements io.Closer. The stream is not the session's to close.
func (*output) Close() error { return nil }
