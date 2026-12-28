package openclaw

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// delta is text of a turn in the thread t.
func delta(from *client, turnID, text string) {
	from.event("chat", fmt.Sprintf(`{"runId":%q,"sessionKey":"t","state":"delta","deltaText":%q}`, turnID, text))
}

func final(from *client, turnID string) {
	from.event("chat", fmt.Sprintf(`{"runId":%q,"sessionKey":"t","state":"final","message":{"content":"done"}}`, turnID))
}

// starts answers each message with a turn that has said something.
func starts() func(from *client, asked call) map[string]any {
	number := 0

	return func(from *client, asked call) map[string]any {
		if asked.Method != "chat.send" {
			return good(map[string]any{})
		}

		number++
		turnID := fmt.Sprintf("run-%d", number)

		time.AfterFunc(time.Millisecond, func() { delta(from, turnID, "so far") })

		return good(map[string]any{"runId": turnID})
	}
}

func (d *driven) send(text string) {
	d.fake.t.Helper()

	if _, err := d.Send(d.fake.t.Context(), "t", text, commandID); err != nil {
		d.fake.t.Fatal(err)
	}
}

func isUnavailable(err error) bool {
	var known *wire.CommandError

	return errors.As(err, &known) && known.Code == wire.HarnessUnavailable
}

func TestTheRelayHearsWhenOpenClawDiesAndComesBack(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		die  func(f *fake)
		most time.Duration
		says string
	}{
		"ended":   {func(f *fake) { f.goDown(errRefused) }, 0, "OpenClaw closed the connection"},
		"hanging": {func(f *fake) { f.with(func() { f.hangs, f.down = true, errRefused }) }, 40 * time.Second, "OpenClaw stopped answering"},
	} {
		dir := home(t, "t")

		synctest.Test(t, func(t *testing.T) {
			f := &fake{t: t, down: errRefused, answer: starts()}
			d := drive(t, dir, f)

			defer d.running()()

			time.Sleep(time.Minute)

			if d.Ready() || len(d.kinds()) != 0 {
				t.Errorf("%s: ready before OpenClaw is", name)
			}

			if _, err := d.Send(t.Context(), "t", "a", commandID); !isUnavailable(err) {
				t.Errorf("%s: a message to nobody: %v", name, err)
			}

			f.goDown(nil)
			time.Sleep(7 * time.Second) // five, and a fifth more

			if got := d.kinds(); !d.Ready() || !slices.Equal(got, []string{"connected"}) {
				t.Errorf("%s: sent %q", name, got)
			}

			d.send("a")
			time.Sleep(time.Second)
			test.die(f)
			time.Sleep(test.most + 100*time.Millisecond)

			want := []string{"connected", "TurnStarted", "MessageDelta", "run-1: " + test.says, "harness-unavailable"}
			if got := d.kinds(); d.Ready() || !slices.Equal(got, want) {
				t.Errorf("%s: sent %q, want %q", name, got, want)
			}

			f.with(func() { f.hangs = false })
			f.goDown(nil)
			time.Sleep(7 * time.Second)

			if got := d.kinds(); !d.Ready() || !slices.Equal(got, append(want, "connected")) {
				t.Errorf("%s: sent %q", name, got)
			}

			wantSaid(t, f, "OpenClaw is not ready: nothing answers on its port", "Connected to OpenClaw", "OpenClaw is not ready: "+test.says, "Connected to OpenClaw")
		})
	}
}

// TestAColdOpenClaw is one that takes connections long before it lets anyone in.
func TestAColdOpenClaw(t *testing.T) {
	t.Parallel()

	dir := home(t)

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t, down: errRefused}
		began := time.Now()
		f.admit = func() map[string]any {
			if time.Since(began) < time.Minute {
				return starting()
			}

			return good(map[string]any{})
		}
		d := drive(t, dir, f)

		defer d.running()()

		time.Sleep(30 * time.Second)
		f.goDown(nil)
		time.Sleep(40 * time.Second)

		if !d.Ready() || f.tried() > 25 {
			t.Errorf("ready: %v, after %d tries", d.Ready(), f.tried())
		}

		wantSaid(t, f, "OpenClaw is not ready: nothing answers", "OpenClaw is not ready: UNAVAILABLE starting", "Connected")
	})
}

// TestAnOpenClawThatFlapsIsAskedLessOften has one that lets the bridge in and ends at
// once.
func TestAnOpenClawThatFlapsIsAskedLessOften(t *testing.T) {
	t.Parallel()

	dir := home(t)

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t}
		d := drive(t, dir, f)
		d.saw = func(event wire.Event) {
			if status, ok := event.(*wire.BridgeStatus); ok && status.State == wire.Connected {
				f.goDown(errRefused)
				f.goDown(nil)
			}
		}

		defer d.running()()

		time.Sleep(time.Minute)

		if f.tried() < 10 || f.tried() > 20 {
			t.Errorf("%d tries in a minute", f.tried())
		}
	})
}

func TestATurnThatWasGivenUpSaysNothingMore(t *testing.T) {
	t.Parallel()

	dir := home(t, "t")

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t, answer: starts()}
		d := drive(t, dir, f)

		defer d.running()()

		time.Sleep(time.Second)
		d.send("a")
		time.Sleep(time.Second)
		f.goDown(errRefused)
		f.goDown(nil)
		time.Sleep(time.Second)

		before := len(d.kinds())
		from := f.connected()

		// Only the connection broke, and OpenClaw goes on with the turn.
		delta(from, "run-1", "more")
		from.event("agent", `{"runId":"run-1","sessionKey":"t","stream":"tool","data":{"phase":"start"}}`)
		final(from, "run-1")
		// It has a turn of its own after a restart, which goes on with the member's.
		delta(from, "run-of-openclaw", "back")
		final(from, "run-of-openclaw")
		time.Sleep(time.Second)

		if got := d.kinds()[before:]; !slices.Equal(got, []string{"MessageDelta", "TurnCompleted"}) {
			t.Errorf("sent %q", got)
		}
	})
}

func TestStoppingEndsTheTurns(t *testing.T) {
	t.Parallel()

	dir := home(t, "t")

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t}
		starting := starts()
		f.answer = func(from *client, asked call) map[string]any {
			if asked.Method == "chat.history" {
				return nil
			}

			return starting(from, asked)
		}
		d := drive(t, dir, f)
		stop := d.running()

		time.Sleep(time.Second)
		d.send("ends before")
		d.send("runs")
		time.Sleep(time.Second)
		final(f.connected(), "run-1")
		time.Sleep(time.Second)

		began := time.Now()

		stop()

		if took := time.Since(began); took > 0 {
			t.Errorf("it took %s", took)
		}

		// The first one ended by itself, and only its history is missing.
		got := d.kinds()
		slices.Sort(got[5:])

		want := []string{"connected", "TurnStarted", "TurnStarted", "MessageDelta", "MessageDelta", "TurnCompleted", "run-2: the chat bridge stopped before the turn ended"}
		if !slices.Equal(got, want) {
			t.Errorf("sent %q, want %q", got, want)
		}
	})
}

// TestATurnStartsBeforeItSpeaks has OpenClaw say something right after its answer.
func TestATurnStartsBeforeItSpeaks(t *testing.T) {
	t.Parallel()

	dir := home(t, "t")

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t}
		d := drive(t, dir, f)
		f.answer = func(from *client, asked call) map[string]any {
			if asked.Method == "chat.send" {
				time.AfterFunc(0, func() { delta(from, "r", "at once") })
			}

			return good(map[string]any{"runId": "r"})
		}

		defer d.running()()

		time.Sleep(time.Second)

		for range 50 {
			before := len(d.kinds())
			d.send("a")
			time.Sleep(time.Millisecond)

			if got := d.kinds()[before:]; len(got) != 2 {
				t.Fatalf("sent %q", got)
			}
		}
	})
}

func TestACommandWaitsForAnOpenClawThatStarts(t *testing.T) {
	t.Parallel()

	dir := home(t)

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t}
		d := drive(t, dir, f)
		served := time.Now().Add(10 * time.Second)
		f.answer = func(*client, call) map[string]any {
			if time.Now().Before(served) {
				return starting()
			}

			return good(map[string]any{"key": "k"})
		}

		defer d.running()()

		time.Sleep(time.Second)

		if id, err := d.CreateThread(t.Context()); err != nil || id != "k" || time.Now().Before(served) {
			t.Errorf("made %q, %v", id, err)
		}

		// One that never gets there. The relay waits for 30 seconds.
		served = time.Now().Add(time.Hour)
		began := time.Now()

		_, err := d.CreateThread(t.Context())
		if took := time.Since(began); !isUnavailable(err) || took < 20*time.Second || took > 21*time.Second {
			t.Errorf("gave up with %v after %s", err, took)
		}
	})
}

// TestAStrangeMessageLosesOnlyItself sends what no OpenClaw would.
func TestAStrangeMessageLosesOnlyItself(t *testing.T) {
	t.Parallel()

	dir := home(t, "t")

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t}
		d := drive(t, dir, f)

		defer d.running()()

		time.Sleep(time.Second)

		from := f.connected()
		for _, text := range []string{
			"", "{", "null", "7", "[]", `{"type":7}`, `{"type":"event","event":{}}`, `{"type":"event","event":"chat","payload":[]}`,
			`{"type":"event","event":"agent","payload":{"stream":"tool","sessionKey":"t","data":"x"}}`,
			`{"type":"event","event":"exec.approval.requested","payload":{"id":{},"request":7}}`,
			`{"type":"res"}`, `{"type":"res","id":{},"ok":"x"}`,
		} {
			from.write([]byte(text))
		}

		delta(from, "r", "all is well")
		time.Sleep(time.Second)

		if got := d.kinds(); !slices.Equal(got, []string{"connected", "MessageDelta"}) {
			t.Errorf("sent %q", got)
		}
	})
}

func TestAChatGoesOnWithoutItsFiles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "musher-chat-bridge"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		number := 0
		f := &fake{t: t, answer: func(*client, call) map[string]any {
			number++

			return good(map[string]any{"key": fmt.Sprintf("t%d", number)})
		}}
		d := drive(t, dir, f)

		defer d.running()()

		time.Sleep(time.Second)

		for range 2 {
			id, err := d.CreateThread(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if _, err := d.Messages(t.Context(), id); err != nil {
				t.Error(err)
			}
		}

		wantSaid(t, f, "Cannot keep the key that names this bridge", "Connected", "Cannot remember the threads")
	})
}

func TestAFileThatIsDamagedKeepsWhatCanBeRead(t *testing.T) {
	t.Parallel()

	dir := home(t)

	for text, want := range map[string]bool{`["t"`: false, `{}`: false, `[7,"t",null,"t"]`: true} {
		if err := os.WriteFile(threadsFile(dir), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}

		found := openThreads(threadsFile(dir), nil)
		if found.has("t") != want || len(found.order) > 1 {
			t.Errorf("%s: %q", text, found.order)
		}
	}
}

func TestOnlyTheLastTurnsAreRemembered(t *testing.T) {
	t.Parallel()

	var seen turns

	for number := range 2 * maxEnded {
		turn := wire.Turn{ThreadID: "t", TurnID: strconv.Itoa(number)}
		seen.begin(turn)
		seen.begin(turn)

		if len(seen.open) != 1 {
			t.Fatalf("open are %v", seen.open)
		}

		seen.end(turn, true)
		seen.end(turn, false)
		seen.begin(turn)
	}

	if len(seen.open) != 0 || len(seen.ended) != maxEnded || !seen.isGivenUp(strconv.Itoa(2*maxEnded-1)) || seen.isGivenUp("0") {
		t.Errorf("%d open, %d ended", len(seen.open), len(seen.ended))
	}
}

func TestDecisionsAreMappedBothWays(t *testing.T) {
	t.Parallel()

	for _, choice := range []wire.Choice{wire.Once, wire.Always, wire.Deny} {
		if back := choiceOf(decisions[choice]); back == nil || *back != choice {
			t.Errorf("%s is %q, which is %v", choice, decisions[choice], back)
		}
	}

	for allowed, want := range map[string]string{
		"":                             "once always deny",
		"allow-once allow-always deny": "once always deny",
		"deny allow-once":              "deny once",
		"something-new":                "once deny",
	} {
		var words any

		if allowed != "" {
			list := []any{}
			for word := range strings.FieldsSeq(allowed) {
				list = append(list, word)
			}

			words = list
		}

		var got []string
		for _, choice := range choicesOf(words) {
			got = append(got, string(choice))
		}

		if strings.Join(got, " ") != want {
			t.Errorf("%q allows %q, want %q", allowed, got, want)
		}
	}
}
