package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestInputEndsWhenCallsAreAnswered(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		read, answered string
		left           int
	}{
		"answered":          {`{"id":1,"method":"a"}`, `{"id":1,"result":{}}`, 0},
		"another spelling":  {`{"id":1.0,"method":"a"}`, `{"id":1,"error":{}}`, 0},
		"one of two":        {"{\"id\":1,\"method\":\"a\"}\n{\"id\":\"1\",\"method\":\"a\"}\n", `{"id":1,"result":{}}`, 1},
		"a batch":           {`[{"id":1,"method":"a"},{"id":2,"method":"a"}]`, `[{"id":1,"result":{}},{"id":2,"result":{}}]`, 0},
		"a notification":    {`{"method":"a"}`, "", 0},
		"given up":          {"{\"id\":1,\"method\":\"a\"}\n{\"method\":\"" + cancelNotice + "\",\"params\":{\"requestId\":1}}", "", 0},
		"params are a list": {`{"id":1,"method":"a","params":[1]}`, "", 1},
		"no message":        {"rubbish", "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			open := newCalls()

			// Only a call that stays unanswered is worth giving up on.
			patience := time.Minute
			if tt.left > 0 {
				patience = 500 * time.Millisecond
			}

			in := &input{from: strings.NewReader(tt.read), calls: open, patience: patience}

			go func() {
				// An answer comes after its call was read.
				for open.unanswered() == 0 && t.Context().Err() == nil {
					time.Sleep(time.Millisecond)
				}

				_, _ = (&output{into: io.Discard, calls: open}).Write([]byte(tt.answered + "\n"))
			}()

			got, err := io.ReadAll(in)
			if err != nil || string(got) != tt.read {
				t.Errorf("read %q, %v", got, err)
			}

			if left := open.unanswered(); left != tt.left {
				t.Errorf("%d unanswered, want %d", left, tt.left)
			}
		})
	}
}

func TestServeFailsWhenACallGotNoAnswer(t *testing.T) {
	t.Parallel()

	const requests = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"slow","arguments":{}}}
`

	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "slow"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		<-ctx.Done()

		return nil, nil, ctx.Err()
	})

	var out bytes.Buffer

	err := serve(t.Context(), server, strings.NewReader(requests), &out, 50*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "1 calls unanswered") {
		t.Errorf("err = %v after %s", err, out.String())
	}
}

type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestInputStopsWaitingWhenNoAnswerCanCome(t *testing.T) {
	t.Parallel()

	const call = `{"id":1,"method":"a"}`

	stopped := make(chan struct{})
	close(stopped)

	broken := newCalls()
	_, _ = (&output{into: brokenPipe{}, calls: broken}).Write([]byte("{}"))

	for name, in := range map[string]*input{
		"the server was stopped": {from: strings.NewReader(call), calls: newCalls(), patience: time.Hour, done: stopped},
		"the client is gone":     {from: strings.NewReader(call), calls: broken, patience: time.Hour},
	} {
		if _, err := io.Copy(&bytes.Buffer{}, in); err != nil || in.calls.unanswered() != 1 {
			t.Errorf("%s: %v, %d unanswered", name, err, in.calls.unanswered())
		}
	}
}
