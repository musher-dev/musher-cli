---
title: The CLI reports how an agent is, and never acts on it
date: 2026-12-26
status: proposed
deciders: ["@justinmerrell"]
---

# 0003 — The CLI reports how an agent is, and never acts on it

[0008](0008-one-command-starts-an-agent-from-its-spec.md) adds a command that starts an agent. This record stays true of
`agent report` and `agent link`.

## Context

An agent can run on a machine Musher does not host. Musher then knows that the agent signed in, and nothing after that:
an agent that is stuck at a question, signed out of its model's provider or out of disk looks the same as one at work.
Pelorus decides what the platform makes of a report, and who is told (its decision 0250). This record is about the
program that sends it.

That program runs unattended, beside somebody's agent, on somebody's machine. What it may read and send decides whether
people can let it run there. Anthropic's terms also bar other programs from handling Claude Code's credentials.

## Decision

1. **`musher agent report` is a command in the foreground.** It reports until it is stopped. What starts it again after a
   restart is the machine's own supervisor, and the CLI installs no service.
2. **It reads and never acts.** It starts, stops and changes nothing of the agent's, and takes no instruction from an
   answer except when to report next.
3. **A report holds versions, times, counts and words from closed sets.** No field can hold a prompt, code, a path, a
   host name, an address or a secret. The reporter goes by a random id, kept in the CLI's state directory.
4. **Claude Code is asked, never opened.** `claude --version`, `claude auth status` and `claude agents --json` are all it
   uses, each for at most 10 seconds and without a shell, and only the fields it needs are decoded. Nothing under
   `~/.claude` is read. Another harness is another implementation of one small interface. Codex is asked with
   `codex --version`, `codex login status` and, where that says nobody is signed in, `codex doctor --json`.
5. **What cannot be read is `UNKNOWN`.** `claude agents` is a research preview, so a word it did not use before makes the
   state unknown. It is never an error, and never a guess.
6. **Other programs of the same user add what they know as files**, described below. The CLI passes on only the words it
   knows.
7. **One failure ends it, and no other does.** When a reporter of the same agent that started later is in force, the
   platform answers with the problem `agent-reporter-superseded`, and this one leaves with exit code 16. Any other
   trouble is said once, when it begins, and tried again with growing waits: from half a minute up to 5 minutes while
   nobody answers, and from one minute up to an hour after a refusal. A refusal can be a moment's, while the platform is
   being deployed, and must not silence an agent that is well.
8. **It is signed in as the agent**, with whatever the CLI is signed in with, and does not look for updates of itself.
9. **`musher agent link` keeps to all of this.** It reads the agent's spec, `.musher/agent.yaml`, signs the agent in when
   nobody is signed in, and then is the same reporter. It starts, stops and changes nothing of the agent's, writes
   nothing into its folder, and replaces nobody's sign-in. Musher does not receive the spec yet: of
   it, only the agent's name and title are sent, to ask for the approval.

### What another program can add

A program writes a file `agent/conditions.d/<name>.json` in Musher's runtime directory, which is `MUSHER_RUNTIME_DIR`, or
else `$XDG_RUNTIME_DIR/musher`. It writes the whole file under another name first and renames it:

```json
{
  "conditions": [
    {"type": "CHANNEL_CONNECTED", "status": "FALSE", "reason": "Disconnected", "since": "2026-12-26T14:00:00Z", "resetsAt": null}
  ],
  "validUntil": "2026-12-26T14:05:00Z"
}
```

| Field | Values |
| --- | --- |
| `type` | `HARNESS_READY`, `HARNESS_SIGNED_IN`, `WITHIN_USAGE_LIMIT`, `MACHINE_HEALTHY`, `CHANNEL_CONNECTED`, `WORK_BACKED_UP` |
| `status` | `TRUE` when all is well, `FALSE`, `UNKNOWN` |
| `reason` | Only with `FALSE`: `NotInstalled`, `NotAnswering`, `SignedOut`, `SignInExpired`, `LimitReached`, `DiskLow`, `MemoryLow`, `Disconnected`, `Overdue` |
| `since` | Since when the status has been so. A condition without it is left out |
| `resetsAt` | When it ends by itself, or null |

A file counts for nothing when it is past its `validUntil`, over 16 KiB, not a plain file, another user's, or not JSON of
this shape. Where a file and the CLI, or two files, speak of one type, the `FALSE` one is sent, or else the `TRUE` one.

## Alternatives considered

- **A daemon the CLI installs.** It would need a service for each system, and rights on a machine that is not ours.
- **Letting Musher restart or update the agent through it.** Whoever holds the platform's side would then hold the
  machine.
- **Reading Claude Code's own files.** They say more, such as when a usage limit ends. They also hold credentials and
  conversations, and their shape is nobody's promise.
- **Hooks in Claude Code that report.** They change the agent's configuration, and a session that is stuck runs none.
- **A field for a message.** It would help a person most, and it is where a prompt or a path would leak.

## Consequences

- A session at Claude Code's question whether to trust a folder is not in `claude agents --json` yet, so it does not
  count as waiting. Its settings dialogs and an agent's own questions do.
- Codex has no command that says what its conversations are doing, nor when its sign-in ends. Whether an agent on Codex
  works or waits is `UNKNOWN`.
- A harness whose reports the platform does not take yet is read, and nothing is sent. `client.TakesReportsOf` lists those it
  takes, and a test holds that to the released contract.
- A usage limit and the state of a channel are known only when another program writes a file about them.
- Without `XDG_RUNTIME_DIR` the runtime directory is below `/tmp`, where another user can make it first. A file of theirs
  counts for nothing, but they can keep files from being written there.
- Memory is the machine's. A limit on the container the agent runs in is not seen.
- On Windows the disk and the memory are not read, and `MACHINE_HEALTHY` is `UNKNOWN` there.

## Enforcement

`internal/policy` `TestAgentHealthReachesNothingElse` and depguard's `agent_health_isolation` keep `internal/agenthealth`
from the worklist, the platform's other operations, credentials and Claude Code's files. `TestAgentReportCallsOneOperation`
holds the command to one operation. `TestReportHoldsNothingPersonal` builds a report from outputs full of what must not
leave the machine. `TestRunKeepsOnThroughEveryError` holds the loop to its one end.
