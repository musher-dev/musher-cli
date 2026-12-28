package relay_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

// newSizedBench has a relay that refuses a body over limit, as Musher's does.
func newSizedBench(t *testing.T, limit int64) *bench {
	t.Helper()

	return newBench(t, func(request *http.Request) (*http.Response, error) {
		if request.ContentLength > limit {
			return bridgetest.Status(http.StatusRequestEntityTooLarge)(request)
		}

		return bridgetest.Status(http.StatusNoContent)(request)
	})
}

func row(number int, text string) wire.ThreadMessage {
	return wire.ThreadMessage{ID: new(fmt.Sprintf("m%d", number)), CreatedAt: new("2026-12-28T00:00:00.000Z"), Role: wire.Assistant, Text: text}
}

// only sends one event and answers what arrived, which is to be one event in one batch.
func only(t *testing.T, event wire.Event) (got map[string]any, size int, log string) {
	t.Helper()

	b := newSizedBench(t, wire.MaxBatchBytes)
	b.emit(event)
	b.Drain(t.Context())

	calls := b.server.Calls()
	if len(calls) != 1 || len(calls[0].Events(t)) != 1 {
		t.Fatalf("sent %v", b.posted())
	}

	return calls[0].Events(t)[0], len(calls[0].Body), b.log.String()
}

// members are the ids and texts of the rows of a result.
func members(t *testing.T, event map[string]any, list string) (ids, texts []string) {
	t.Helper()

	result, ok := event["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", event["error"])
	}

	for _, item := range result[list].([]any) {
		row := item.(map[string]any)
		ids = append(ids, row["id"].(string))

		if text, ok := row["text"].(string); ok {
			texts = append(texts, text)
		}
	}

	return ids, texts
}

func numbered(prefix string, from, to int) []string {
	var ids []string
	for number := from; number <= to; number++ {
		ids = append(ids, fmt.Sprintf("%s%d", prefix, number))
	}

	return ids
}

func TestALongHistoryKeepsItsNewestMessages(t *testing.T) {
	t.Parallel()

	var rows []wire.ThreadMessage
	for number := 1; number <= 200; number++ {
		rows = append(rows, row(number, fmt.Sprintf("%d %s", number, strings.Repeat("x", 4000))))
	}

	event, size, _ := only(t, answered(&wire.Outcome{Messages: rows}))

	ids, texts := members(t, event, "messages")
	if !slices.Equal(ids, numbered("m", 201-len(ids), 200)) || len(ids) < 50 {
		t.Errorf("kept %v", ids)
	}

	// The oldest one kept fills the room that is left.
	if !strings.HasSuffix(texts[0], wire.Shortened) || strings.Contains(strings.Join(texts[1:], ""), wire.Shortened) {
		t.Error("another message than the oldest was shortened")
	}

	if size < wire.MaxBatchBytes-16 {
		t.Errorf("sent %d bytes", size)
	}
}

func TestATextIsCutBetweenCharacters(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		strings.Repeat("é", 200_000), strings.Repeat("😀", 100_000), "a" + strings.Repeat("😀", 100_000),
		strings.Repeat("\"\\\n", 60_000), strings.Repeat("\u2028", 100_000),
	} {
		event, size, _ := only(t, answered(&wire.Outcome{Messages: []wire.ThreadMessage{row(1, "older"), row(2, text)}}))

		ids, texts := members(t, event, "messages")
		if !slices.Equal(ids, []string{"m2"}) {
			t.Fatalf("kept %v", ids)
		}

		start, cut := strings.CutSuffix(texts[0], wire.Shortened)
		if !cut || !strings.HasPrefix(text, start) || strings.Contains(start, "\uFFFD") {
			t.Errorf("%.6q: was cut inside a character", text)
		}

		if size <= wire.MaxBatchBytes-16 {
			t.Errorf("%.6q: sent only %d bytes", text, size)
		}
	}
}

func TestALargeOldMessageIsShortenedAndNotLeftOut(t *testing.T) {
	t.Parallel()

	event, size, _ := only(t, answered(&wire.Outcome{Messages: []wire.ThreadMessage{
		row(1, "first"), row(2, strings.Repeat("x", 300_000)), row(3, "last"),
	}}))

	ids, texts := members(t, event, "messages")
	if !slices.Equal(ids, []string{"m2", "m3"}) || texts[1] != "last" || size < 200<<10 {
		t.Errorf("kept %v in %d bytes", ids, size)
	}
}

func TestWhatFitsIsLeftAsItIs(t *testing.T) {
	t.Parallel()

	event, _, log := only(t, answered(&wire.Outcome{Messages: []wire.ThreadMessage{row(1, strings.Repeat("x", 200_000)), row(2, "y")}}))

	if ids, texts := members(t, event, "messages"); len(ids) != 2 || len(texts[0]) != 200_000 || texts[1] != "y" || log != "" {
		t.Errorf("kept %v, logged %q", ids, log)
	}
}

func TestALongListKeepsItsFirstThreads(t *testing.T) {
	t.Parallel()

	var threads []wire.ThreadSummary
	for _, id := range numbered("t", 1, 200) {
		threads = append(threads, wire.ThreadSummary{ID: id, Title: new(strings.Repeat("題", 1000))})
	}

	event, _, _ := only(t, answered(&wire.Outcome{Threads: threads}))

	ids, _ := members(t, event, "threads")
	if len(ids) <= 50 || len(ids) >= 200 || !slices.Equal(ids, numbered("t", 1, len(ids))) {
		t.Errorf("kept %v", ids)
	}
}

func TestATextTooLongIsShortened(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("z", 400_000)

	for kind, event := range map[string]wire.Event{
		"message.delta":    &wire.MessageDelta{ThreadID: "t", TurnID: "r", Text: long},
		"message.snapshot": &wire.MessageSnapshot{ThreadID: "t", TurnID: "r", Text: long},
		"turn.completed":   &wire.TurnCompleted{ThreadID: "t", TurnID: "r", Text: &long, Usage: &wire.Usage{InputTokens: new(int64(1))}},
	} {
		got, _, log := only(t, event)

		text := got["text"].(string)
		if got["type"] != kind || !strings.HasPrefix(text, "zzz") || !strings.HasSuffix(text, wire.Shortened) {
			t.Errorf("%s: sent %.60q", kind, text)
		}

		if usage, ok := got["usage"].(map[string]any); kind == "turn.completed" && (!ok || usage["inputTokens"] != 1.0) {
			t.Errorf("%s: usage %v", kind, got["usage"])
		}

		if log != "Event 1 ("+kind+") is over the relay's 256 KiB: shortened it" {
			t.Errorf("%s: logged %.200q", kind, log)
		}
	}
}

func TestAResultThatIsRefusedAllTheSameIsAFailure(t *testing.T) {
	t.Parallel()

	b := newSizedBench(t, 1000)
	result := answered(&wire.Outcome{Messages: []wire.ThreadMessage{row(1, strings.Repeat("x", 5000))}})
	b.emit(result, aborted())
	b.Drain(t.Context())

	var taken []map[string]any

	calls := b.server.Calls()
	for index := range calls {
		if len(calls[index].Body) <= 1000 {
			taken = append(taken, calls[index].Events(t)...)
		}
	}

	if len(taken) != 2 || taken[0]["commandId"] != result.CommandID || taken[0]["seq"] != 1.0 || taken[1]["seq"] != 2.0 {
		t.Fatalf("arrived: %v", taken)
	}

	if taken[0]["error"].(map[string]any)["code"] != "harness-error" {
		t.Errorf("answered %v", taken[0])
	}
}

func TestAnIDTooLongIsAFailure(t *testing.T) {
	t.Parallel()

	event, _, _ := only(t, &wire.CommandResult{CommandID: uuid.NewString(), OK: true, Result: &wire.Outcome{TurnID: strings.Repeat("x", 300_000)}})
	if event["ok"] != false || event["error"].(map[string]any)["code"] != "harness-error" {
		t.Errorf("answered %v", event)
	}
}
