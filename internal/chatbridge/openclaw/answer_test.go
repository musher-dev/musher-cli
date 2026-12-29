package openclaw

import (
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// TestAnEndWithoutItsText has the ends in which OpenClaw leaves out the answer, because it
// has saved it already. The history then has it.
func TestAnEndWithoutItsText(t *testing.T) {
	t.Parallel()

	const (
		before = `{"role":"user","content":"a","idempotencyKey":"run-0:user"},{"role":"assistant","content":"old","__openclaw":{"runId":"run-0"}},`
		member = before + `{"role":"user","content":"b","idempotencyKey":"run-1:user"}`
		tool   = `,{"role":"assistant","content":"I look","__openclaw":{"runId":"run-1"}},{"role":"toolResult","content":"x","__openclaw":{"runId":"run-1"}}`
	)

	for name, test := range map[string]struct {
		message, history string
		want             *string
	}{
		"named":            {"", member + `,{"role":"assistant","content":[{"type":"text","text":"new"}],"__openclaw":{"runId":"run-1"}}`, new("new")},
		"not named":        {"", member + `,{"role":"assistant","content":"new"}`, new("new")},
		"after a tool":     {"", member + tool + `,{"role":"assistant","content":"new","__openclaw":{"runId":"run-1"}}`, new("new")},
		"before the next":  {"", member + `,{"role":"assistant","content":"new"},{"role":"user","content":"c"},{"role":"assistant","content":"newer"}`, new("new")},
		"empty in its end": {`,"message":{"content":[]}`, member + `,{"role":"assistant","content":"new"}`, new("new")},
		"told in its end":  {`,"message":{"content":"told"}`, member + `,{"role":"assistant","content":"new"}`, new("told")},
		"none":             {"", member, new("")},
		"none after a tool": {
			"", member + tool, new(""),
		},
		"no history": {"", "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := home(t, "t")

			synctest.Test(t, func(t *testing.T) {
				d := drive(t, dir, &fake{t: t, answer: func(from *client, asked call) map[string]any {
					if asked.Method == "chat.history" {
						if test.history == "" {
							return bad("INTERNAL", "no")
						}

						return good(json.RawMessage(`{"messages":[` + test.history + `]}`))
					}

					time.AfterFunc(time.Millisecond, func() {
						from.event("chat", `{"runId":"run-1","sessionKey":"t","state":"final"`+test.message+`}`)
					})

					return good(map[string]any{"runId": "run-1"})
				}})

				defer d.running()()

				time.Sleep(time.Second)
				d.send("b")
				time.Sleep(time.Second)

				var last wire.Event

				d.fake.with(func() { last = d.events[len(d.events)-1] })

				done, ok := last.(*wire.TurnCompleted)
				if !ok {
					t.Fatalf("sent %q", d.kinds())
				}

				if got := done.Text; (got == nil) != (test.want == nil) || loose.Value(got) != loose.Value(test.want) {
					t.Errorf("said %q (%t), want %q", loose.Value(got), got != nil, loose.Value(test.want))
				}
			})
		})
	}
}
