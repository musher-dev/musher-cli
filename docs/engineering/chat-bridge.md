# The chat bridge

`musher hosted-agent chat-bridge run` lets members of an organization chat with an agent that Musher hosts. It runs in the
agent's container, beside the harness that runs the agent. Read this before you change `internal/chatbridge`, or when you
make an image that starts it.

```mermaid
flowchart LR
    member([Member]) --> relay[(Musher's relay)]
    subgraph container [The agent's container]
        bridge[chat-bridge run] -- "loopback" --> harness[Harness]
    end
    bridge -- "GET /commands, a stream" --> relay
    bridge -- "POST /events, in batches" --> relay
    bridge -- "PUT /health-report, each minute" --> relay
```

The bridge opens no port, and connects only to the relay and to the harness. It ignores the proxy variables, because the
relay's key may go to the relay alone.

## Start it

```bash
musher hosted-agent chat-bridge run --harness hermes --key-file /run/secrets/chat-key
```

| Setting | Meaning |
| --- | --- |
| `--harness` | What runs the agent: `hermes`, `openclaw` or `opencode` |
| `MUSHER_CHAT_RELAY_URL` | The relay's address: `https`, with a path |
| `--key-file`, `MUSHER_CHAT_KEY_FILE` | A file that holds the relay's key. The flag wins |
| `MUSHER_CHAT_KEY` | The key itself, when no file is named |
| `HERMES_HOME` | Where Hermes keeps its files. The bridge reads the key of Hermes's API from `.env` there, keeps `musher-chat-bridge/hermes-runs.json`, and reads the agent's briefing from `.musher-agent/briefing.md` |
| `OPENCLAW_STATE_DIR` | Where OpenClaw keeps its files. The bridge keeps two of its own in `musher-chat-bridge/` there: `openclaw-device.json`, the key pair that names it to OpenClaw, and `openclaw-threads.json` |
| `OPENCLAW_GATEWAY_PASSWORD` | The password of OpenClaw's gateway |
| `OPENCODE_PASSWORD` | The password of OpenCode's server, which listens on `127.0.0.1:4096`. The bridge keeps no file for OpenCode |
| `SSL_CERT_FILE` | A bundle of certificates to trust, as for any Go program |

| Exit code | Meaning | Start it again |
| --- | --- | --- |
| 0 | Chat is off: there is no address or no key, or the relay answered 410. Also when it was told to stop | No |
| 4 | A setting is wrong, or the file with the key cannot be read | No |
| 64 | The command line is wrong | No |
| Any other | It broke | Yes |

It starts before the harness does, and waits for it. When it is told to stop, it finishes the commands that run, gives
every open turn an end and sends the last events. That takes at most 10 seconds.

## It reports how the agent is

Beside the chat, the bridge tells Musher about once a minute how a Hermes or an OpenClaw is. `internal/cli/hostedagent/health.go`
gives `agenthealth.Run` the relay's call. What a report holds, where it learns whether the agent was told its charter, and
how long it waits after each answer are in
[decision 0003](../decisions/0003-the-cli-reports-how-an-agent-is-and-never-acts-on-it.md#an-agent-that-musher-hosts).

- The bridge and the harness need the same home, or `MUSHER_STATE_HOME`, for the note about the charter to be found.
- To ask for its version, the bridge starts the harness's program. It gets neither of Musher's keys.

## The key

The agent usually runs as the same user as the bridge, and it runs commands that strangers may influence. So the bridge
takes the key from a file as well as from the environment, never prints it, and hides itself: on Linux it is not dumpable
(`PR_SET_DUMPABLE`). The kernel then refuses other processes of the same user its `/proc/<pid>/environ`, its memory and a
debugger. `TestHideKeepsOthersOut` tries all three.

This does not cover:

- **Whatever started the bridge.** A launcher or a shell with `MUSHER_CHAT_KEY` in its own environment can still be read,
  and so can every other program that inherited the variable.
- **A file that the agent's user can read.** The bridge reads the file once, when it starts, and does not remove it.
- **The first moments**, between the start of the program and the call that hides it.
- **Root**, in the container or outside it.

The image has to deal with these. For example, it can start the bridge as another user, or have its launcher read the
key, hand it over and drop it before the agent starts.

## How it works

| Package | Does |
| --- | --- |
| `chatbridge` | Runs it: each command once, one answer for each, and how it stops. `Driver` is what a harness needs to have |
| `chatbridge/relay` | The client of the relay: the stream, the batches, and what to do when either is refused |
| `chatbridge/wire` | The contract's types, and making what a harness says fit them |
| `chatbridge/hermes` | The driver of Hermes, over HTTP |
| `chatbridge/openclaw` | The driver of OpenClaw, over its gateway's WebSocket. No other package may use the library for that |
| `chatbridge/opencode` | The driver of OpenCode 2, over HTTP |
| `chatbridge/loose` | Reading a harness's JSON, in which nothing is certain to have its type |
| `chatbridge/link` | Reading event streams, noticing a silent one, and saying trouble once |

- **The contract decides.** `contracts/vendor/platform-api/chat-bridge.json` pins it, and the tests hold every batch to it.
  The relay refuses a whole batch for one bad field, so `wire.Conform` shortens or drops what does not fit first. When a
  batch is refused all the same, it is halved until the event at fault is found, and only that one is lost.
- **A command always gets an answer**, also when its result cannot be sent. The relay does not keep a command for a bridge
  that is away.
- **A command can come again.** For 10 minutes the bridge answers it with its first result.
- **At most 256 KiB go into a batch.** A longer history keeps its newest messages, a longer reply its beginning. A text is
  never cut inside a character.
- **When the relay cannot be reached, 2000 events wait.** Then streamed text goes first, because the end of its turn
  repeats it. Results and the ends of turns are never given up.
- **A second bridge takes over.** The first one then stays away for as long as the relay asks, five minutes as a rule.
- **When the harness stops answering**, the relay hears it within about 10 seconds, and within a minute when the harness
  hangs. Turns that can no longer be followed get an end.
- **When Hermes starts anew**, it blocks a thread whose run it lost. The next message there first stops what was queued and
  discards what was lost, so that nothing old runs. A message that comes while Hermes starts waits for 20 seconds at
  most. When Hermes died in a run, it can keep the next one in the thread waiting for five minutes, because it holds the
  thread for the dead run and says nothing of it. The answer comes after that.
- **Hermes is told the charter with every message.** Its HTTP API tells the agent only what a request says. When
  `musher agent run` started Hermes, the briefing is in `.musher-agent/briefing.md` in Hermes's folder, and the bridge sends
  it as `instructions`. It refuses the message when the file cannot be read, is empty, or is gone after it was there.
- **A run of Hermes always gets an end.** One that shows no sign of work for 10 minutes is stopped and fails, unless it is
  queued behind another. When the events of a run break off, the bridge asks what became of it: it sends the end of a run
  that has ended, and goes on where the events broke off in one that has not. It never sends the message again, because
  the agent could then act twice.
- **OpenClaw tells of every session**, also of those in its own pages. The bridge passes on only those that a member
  opened, which `openclaw-threads.json` keeps across a restart.
- **When the connection to OpenClaw breaks**, the turns that ran get an end, and nothing more is said of them. OpenClaw may
  go on with one: its history has the reply. The bridge asks every 10 seconds whether the gateway still answers.
- **When OpenClaw starts**, it refuses requests for a while without running them. A command waits for that, for 20 seconds
  at most, because the relay gives it up after 30.
- **OpenClaw can end a turn without its answer**, when it has saved the answer already. The bridge then takes it from the
  history. When the history cannot be read, the text is null and not empty.
- **OpenCode has one end for all that it does without a pause.** The bridge gives each message its id, and a turn ends when
  OpenCode takes the next message. After a stop OpenCode leaves what waits, so the bridge has it go on.
- **A turn of OpenCode lasts until its agents have reported.** OpenCode runs the agents that it starts in the background,
  and answers what they find by itself. The Console shows only turns that a member began, so the bridge keeps that one open.
- **OpenCode does not repeat an event.** When its stream breaks, the bridge opens another and takes the end of each turn from
  the history. A turn that has none, and that nobody works on, was lost in a crash and fails. A message that still waited
  is taken back. When OpenCode stays away for a minute, every turn fails.
- **OpenCode asks nobody unless it has rules.** The image has to set those (`permissions` in its configuration). A member's
  “always” can allow more than the one command, so the request says what. When a member says no, the agent is told so and
  goes on, because OpenCode would else break the turn off.
- **The chat cannot show a form.** The bridge takes OpenCode's `question` tool away in its threads, and refuses any other
  form with a reason.
- **OpenCode calls its API experimental.** Before raising the version in an image, make the recordings in the driver's
  `testdata` again. They are of 2.7.0.

## Another harness

A driver implements `chatbridge.Driver` in a package of its own, and gets a word for `--harness`. Its tests replay real
recordings of the harness. They are in the `testdata` of each driver, with what the script that came before this program made of
them.
