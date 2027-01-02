---
title: The CLI reports how an agent is, and never acts on it
date: 2026-12-26
status: proposed
deciders: ["@justinmerrell"]
---

# 0003 — The CLI reports how an agent is, and never acts on it

[0008](0008-one-command-starts-an-agent-from-its-spec.md) adds a command that starts an agent. This record stays true of
`agent report` and `agent link`. [Below](#the-spec) is what the two commands that know an agent's spec send of it.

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
3. **A report holds versions, times, counts, sizes and words from closed sets.** No field can hold a prompt, code, a path, a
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
   nothing into its folder, and replaces nobody's sign-in. It sends the agent's name, title and slug to ask for the
   approval, and then the spec. Point 3 is about reports, and stays true of them. `agent report` has no spec, and sends
   none.

### What the agent reaches

`agent access-report update` sends a file that the agent wrote about itself: the services it reaches, which do not work, and
what access would help it. Points 3 and 7 are about the reports that go out by themselves. This one goes out once, when the
agent asks for it.

- **Another file is not sent.** The command refuses anything but an object with the lists `services` and `suggestions`, so
  a file with settings that was named by mistake stays here. What an entry holds is Musher's to check.
- **No credential.** The help says so, and Musher refuses a report with text that looks like one.
- **What Musher finds is shown, with its place in the file.** That is unlike the spec: for this report Musher promises to
  say where, and never to repeat the text. A file that this command refuses itself is not repeated either.

### The spec

`agent link` and `agent run` send the agent's spec, so that people can read on Musher what an agent runs with and what it ran
with before. Both follow these rules:

- **The whole file, byte for byte**, as it was when it passed the check here. A changed copy would not be what the agent
  runs with, and its digest would not be the file's.
- **A person is told before the first time.** `agent link` says it on every start, and `agent run` once for each agent on
  a machine. Musher shows the text to members of the organization, and a spec may hold what nobody meant to show.
- **Only as the agent.** Before a key that was given for this run sends the file, it sends an empty document. Musher
  refuses that to an agent as not valid and to anybody else as forbidden. A person's key so sends nothing of the file.
- **Only when Musher does not have it.** The digest of the newest text there is compared first. An agent's own key may not
  read that, so it sends the file each time, and Musher keeps nothing twice.
- **The file is the original**, until a person moves the spec into Musher. Nothing is read back, and what Musher keeps changes
  neither the agent nor what it may do.
- **A spec that is kept in Musher is not trouble.** An agent that is signed in reads who keeps its spec first, and then sends
  nothing. Its key may not read that: Musher answers the file with 409 `management-locked`, and keeps nothing of it. The
  command says so once, also for the same text, that the agent here still runs with its file, and how to start it from
  Musher. It does not try again in that run, and
  reports as always. Any other 409 is said as a problem. Musher checks the text before it looks who keeps the spec, so
  an empty document does not tell, and with a key the file is sent before the answer is known.
- **No answer about it ends anything.** Reports go on and the agent starts. What passes by itself is tried again after a
  later report by `agent link`, at least a minute on, which speaks of it only if it lasts, or by the next `agent run`.
  Nothing is said where the platform answers 404, which it does where an organization has this turned off.
- **No answer is repeated.** Somebody may have typed a secret into the file, so the words are the CLI's own. Of the
  problems that Musher finds, only the codes and their places in the file are shown.

An agent is the one the spec is about when its slug is the same, whatever it is called now, or, as before Musher knew slugs,
when its name is. If the names agree and the slugs do not, Musher refuses the spec and the reports go on.

### The computer

Since 1 January 2027 a report also says how much CPU, memory and disk there is, and how much is in use. Musher shows it on
the agent's page.

- **What a program here may use, not what the machine has.** Where a control group of version 2 sets a limit, the figures
  are that group's: its quota, its limit, and what it uses. In a container they are the container's and never the host's.
- **Memory in use leaves out files kept only because there was room**, as the kernel counts them.
- **The disk is the one that holds the folder the reporter was started in.** What is in use is what files take, as `df`
  says, without the blocks that are kept back for the system.
- **The share of the CPU is since the last report**, so the first report of a run has none.
- **The share of the CPU is of all those vCPUs together.** A burst above a limit reads 100.
- **What cannot be read is null, and never an estimate.** A figure the platform would refuse is left out and logged,
  because it refuses the whole report for one, and an agent whose reports are refused reads as gone.

| | Linux | macOS | Windows |
| --- | --- | --- | --- |
| vCPUs | Yes, a limit counts | Yes | Yes |
| CPU in use | Yes, a limit counts | No | Yes |
| Memory, all and in use | Yes, a limit counts | Yes | Yes |
| Disk, all and in use | Yes | Yes | Yes |

macOS tells the CPU in use only to a program that links its C library, which the CLI does not. On Linux without control
groups of version 2, a limit cannot be read, so CPU and memory are null. The limit of a Windows job is not seen.

### An agent that Musher hosts

Since January 2027 the chat bridge reports too, for the Hermes or OpenClaw beside it. The rules are the same, with these
differences:

- **With the bridge's own key, to the relay.** The key says which agent it is. The report's shape is in
  `internal/healthreport`, which makes no request, so the bridge still reaches nothing of the public API.
- **Whether the harness answers is what the bridge's own connection says**, which is more than `--version` does.
- **Whether the agent was told its charter** comes from a note, `agent/charter.json` in Musher's *state* directory. `agent
  run` writes it before the harness starts and removes it after. It is not in the runtime directory because Hermes's
  image gives the harness another one than the bridge, and only the home is the same. The note has a state, a reason from
  a closed set and a time. Without one, the report leaves the charter out.
- **The files of conditions stay in the runtime directory.** Supervisors write them there already, by the rule below.
- **After "not now" it asks again within five minutes**: when Musher takes no reports of the agent (404), has it as
  stopped (409), is overloaded (429), fails (5xx) or cannot be reached. Musher mails about an agent that is silent for
  fifteen minutes, so reports have to go on sooner than that.
- **It waits for up to an hour** when the key is refused (401, 403) or the report is (413, 422), which trying again does
  not mend, and when Musher itself asks for longer: with `Retry-After`, or in its answer to a report it took.
- **It ends** when the agent is over (410), or a reporter that started later took over. The bridge goes on, so nothing
  starts the reports again before the bridge itself starts again.
- **The harness is asked for its version every fifteen minutes**, because that starts its program.
- **Chat does not depend on it.** What goes wrong with a report is said in the log, a fault of the reporter's own
  included, and the bridge goes on.

Musher takes no reports of OpenCode, so its bridge sends none.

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
- **Remembering here which text was sent.** Another machine may have sent another one since. Musher knows.
- **Leaving out parts of the spec**, such as its comments. It would not be the file any more, and would look safer than it
  is.
- **Ending `agent link` when Musher refuses the spec.** An agent that runs well would stop being reported because of a file.
- **A field for a message.** It would help a person most, and it is where a prompt or a path would leak.

## Consequences

- A session at Claude Code's question whether to trust a folder is not in `claude agents --json` yet, so it does not
  count as waiting. Its settings dialogs and an agent's own questions do.
- Codex has no command that says what its conversations are doing, nor when its sign-in ends. Whether an agent on Codex
  works or waits is `UNKNOWN`, and `agent report --help` and `agent run --help` say so.
- OpenClaw and Hermes are asked only for their version. Of an agent on either, whether it works or waits, and whether the
  harness is signed in, is `UNKNOWN`.
- The platform refuses the whole report of a kind of harness that it does not have. It has all four that this CLI reads,
  and a test holds each one to the released contract, so a new harness comes after the contract that has it.
- A usage limit and the state of a channel are known only when another program writes a file about them.
- Without `XDG_RUNTIME_DIR` the runtime directory is below `/tmp`, where another user can make it first. A file of theirs
  counts for nothing, but they can keep files from being written there.
- `MACHINE_HEALTHY` reads the machine's memory. A limit on the container the agent runs in shows in the figures, and does
  not make the condition `FALSE`.
- An API from before 57.1.0 does not know the figures and refuses the whole report. Rolling the platform back below it
  would silence every agent that reports with this CLI.
- On Windows `MACHINE_HEALTHY` does not use the figures, and is `UNKNOWN`.

## Enforcement

`internal/policy` `TestAgentHealthReachesNothingElse` and depguard's `agent_health_isolation` keep `internal/agenthealth`
from the worklist, the platform's other operations, credentials and Claude Code's files. `TestAgentReportersCallOneOperation`
lists what each file of the commands may call. `TestReportHoldsNothingPersonal` builds a report from outputs full of what must not
leave the machine. `TestRunKeepsOnThroughEveryError` holds the loop to its one end.

`TestSendAgentSpec` holds the order of what is asked before a spec is sent, `TestAPersonsKeySendsNothingOfTheSpec` a
person's key to nothing, and `TestWhyASpecIsNotTaken` every refusal to words of the CLI's own.
