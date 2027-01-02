package backoff

import "time"

// Request and Stream spread their waits differently, and neither the code nor its
// history says why. Both came in the same commit, whose message says "full jitter"
// of requests although their code never had it. The stream's code said only that
// jitter spreads reconnect storms. What they do is known: Request waits at least
// 70% of its step, and Stream may come back at once. Whether they should be alike
// is open, and until somebody decides, the tests hold each to its own.
var (
	// Request is for one request to the public API. When it is asked to wait for more
	// than a minute it fails instead, because somebody is waiting for the answer.
	Request = Policy{Tries: 4, Base: 250 * time.Millisecond, Max: 8 * time.Second, MaxAsked: time.Minute, Spread: Around}

	// Stream is for connecting to an event stream again. Tries counts failures in a
	// row: a connection that opened starts the count anew.
	Stream = Policy{Tries: 8, Base: 500 * time.Millisecond, Max: 30 * time.Second, Spread: Below}
)

// The runner does not spread its waits, and nothing says why. Neither Max here ever
// shortens a wait: with so few tries, none gets longer.
var (
	// RunnerCall is for one call of the runner API, log lines included. Its waits
	// add up to 31 seconds.
	RunnerCall = Policy{Tries: 6, Base: time.Second, Max: 16 * time.Second}

	// RunnerCopy is for moving a source archive: from the forge, and into storage.
	RunnerCopy = Policy{Tries: 3, Base: 2 * time.Second, Max: 8 * time.Second}
)

// The health reporter goes on until it is stopped, and waits by what went wrong. A
// refusal can be a moment's, from a platform that is being deployed, and an agent
// that is well must not go silent for that. One that lasts waits for a person, so
// asking often is no use. It waits up to an hour when Musher asks for that, and then
// reports however much more was asked, because its silence reads as an agent in
// trouble.
var (
	// Unanswered is for a report that nobody took.
	Unanswered = Policy{Base: 30 * time.Second, Max: 5 * time.Minute, MaxAsked: time.Hour, Spread: Around}

	// Refused is for a report that Musher said no to.
	Refused = Policy{Base: time.Minute, Max: time.Hour, MaxAsked: time.Hour, Spread: Around}
)

// The chat bridge goes on until it is stopped, and does not read Retry-After: the
// relay's limits are written into these. It has the numbers of the script it replaces,
// which agents still run, so that the relay meets one behavior.
var (
	// BridgeStream is for opening the stream of commands again, and for finding the
	// harness, which is asked more often.
	BridgeStream = Policy{Base: 500 * time.Millisecond, Max: 30 * time.Second, Spread: Near}

	// BridgeRefused is for a relay that refuses the key. The bridge waits a minute at
	// least.
	BridgeRefused = Policy{Base: 500 * time.Millisecond, Max: 5 * time.Minute, Spread: Near}

	// BridgeStarting is for a request that a harness refuses because it is still
	// starting. How often it is made again is up to the caller, who has a deadline.
	BridgeStarting = Policy{Base: 500 * time.Millisecond, Max: 500 * time.Millisecond}

	// BridgeEvents is for posting events that the relay did not take.
	BridgeEvents = Policy{Base: 2 * time.Second, Max: time.Minute, Spread: Near}
)

// FileInUse is for putting a file in the place of one that another program has open. What
// reads a new program, such as a virus scanner, is done within a moment. Its waits add up
// to about five seconds.
var FileInUse = Policy{Tries: 14, Base: 50 * time.Millisecond, Max: 500 * time.Millisecond}
