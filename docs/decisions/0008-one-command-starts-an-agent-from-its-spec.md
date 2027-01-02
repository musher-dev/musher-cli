---
title: One command starts an agent from its spec
date: 2026-12-29
status: accepted
deciders: ["@justinmerrell"]
---

# 0008 — One command starts an agent from its spec

## Context

An agent's spec says who the agent is and, in its charter, what it is responsible for and what it never does. None of that
reaches the agent by itself. Whoever starts it copies the charter into the settings of a program such as Claude Code, or
forgets to, and nobody can tell which. We call such a program a harness.

[Decision 0003](0003-the-cli-reports-how-an-agent-is-and-never-acts-on-it.md) keeps the CLI from acting on an agent. That is
a promise of `agent report` and `agent link`, which run unattended beside an agent that somebody else started. It says
nothing of a person who asks the CLI to start one.

## Decision

1. **`musher agent run` starts an agent's harness in the terminal it is typed in.** It is the only command that starts one.
   `agent report` and `agent link` stay as decision 0003 has them.
2. **It starts the harness once.** When the harness ends, so does the command. It starts nothing again, as
   [decision 0004](0004-one-program-whose-commands-declare-how-they-run.md) says, and takes no instruction from Musher.
3. **What it does is worked out first, as a value.** A plan holds the command, the environment it adds, the files the
   harness reads, the warnings, and the fields of the spec that have no effect. `internal/briefing` and `internal/harness`
   make it from what they are given, and touch no file, network or program. `--dry-run` prints it and stops there.
4. **The harness is told a briefing**: who the agent is, the desk it staffs, the machine it is on, and each charter whole,
   between marks and with a label. The data behind it is the specification's (agent v2 §10.1). A fact that is not known is
   left out, and never guessed.
5. **Two charters combine by one rule, and the agent is told it.** For what the agent is responsible for, the desk's
   charter wins where the two differ. The limits of both apply, and where they differ the stricter one holds.
6. **An agent that cannot be told its charter is not started.** That is so when the spec or the desk is wrong, when a file
   cannot be written, and when an argument of the person would replace the briefing or take the session elsewhere.
7. **A document asks and never grants.** The spec chooses nothing but the harness and the model, and a model's name that
   could be read as a flag is not passed on. What it says of access, credentials and channels has no effect, and the plan
   says so for each field. The credentials the agent has decide what it can reach.
8. **The harness stays the person's.** Its sign-in, settings, configuration folder and permissions are left as they are. What
   the person types after `--` is passed on as it is.
9. **A document's text is data.** The command is a list of arguments and no shell reads it. The text goes in a file, or for
   Hermes in a variable, so it is in no list of processes. The files of a run are in a folder of their own in the runtime directory, which only this
   user can read, and are removed when the harness ends.
10. **Nobody else can put a file in the place of the briefing.** Every folder from ours down to the run's belongs to this
    user, is no link, and can be written by nobody else. Those above belong to this user or to root, and one that others
    can write in is sticky, as `/tmp` is. Anything else refuses the start. A run holds a lock beside its folder, which the
    system lets go of however the run ends. The next start removes a folder whose lock nobody holds, and follows no link
    in doing so.
11. **The terminal is the harness's while it runs.** It gets Ctrl-C itself, and the CLI says nothing in between. SIGTERM,
    and SIGHUP when the terminal goes away, are passed on once. A harness that has not ended 7 seconds later
    is killed, which leaves the CLI time for its own end within the 10 seconds a supervisor gives. `--stop-timeout` is for
    a supervisor that gives another time.
12. **Suspending the harness suspends the CLI.** A harness may stop itself alone, as one does that reads Ctrl-Z as a key.
    The CLI then stops too, so that the shell gets its terminal back, and one `fg` wakes both.
13. **The harness is told that it is briefed.** `MUSHER_AGENT_BRIEFED` in its environment holds the agent's slug, so that
    what the harness runs, such as a hook, can tell. A value that the CLI was itself started with is replaced. Nothing
    else is added, except the variables that point OpenClaw to the settings of the run and the one that tells Hermes the
    briefing, and no credential.
14. **Musher is told how the agent is, if it can be.** The command signs the agent in as `agent link` does, before the
    harness starts, and reports beside it as `agent report` does. It waits for a person only where one can approve, and
    tells them first what Musher will show and to whom. Failing is a warning, and never keeps an agent from starting or
    stops one. Musher is then sent the spec, [as decision 0003 says](0003-the-cli-reports-how-an-agent-is-and-never-acts-on-it.md#the-spec),
    after the line that says what is started.
15. **The desk is the one the agent staffs on Musher.** `--desk` names one as a file instead. The command asks as the
    agent, which needs no permission for that, and its first line says which desk it is and where it was read. See
    [below](#the-desk).
16. **Musher has 15 seconds at most**, for all it is asked before the harness starts: whom the sign-in acts as, which desk
    the agent staffs, and to keep the spec. The time a person takes to approve is not in it.

17. **A harness may be started without a spec, only when asked.** An image starts every hosted agent in one way, and some
    have no spec. With `--allow-no-spec` a file that is empty or not there starts the harness as it starts by itself:
    nothing is added, Musher is left out, and the first line says that it is told no charter. Point 6 stays for a spec
    that is there. A briefing that a killed run left for OpenClaw or Hermes is removed first, by the same rules as a run
    takes it over, so that the line is true. It speaks of new conversations there, because both save what an older one was told.
    Without the flag a missing spec starts nothing, so a wrong path cannot lose a charter unseen.
18. **OpenClaw may run on its own settings alone, only when asked.** A run's own settings cannot be changed while it runs, and
    the owner of a hosted agent could then no longer choose its model or add a server in its Control UI. With
    `--keep-settings` those settings have to name the briefing, and the run adds only its file. Whoever may change them can
    then switch the charter off. That is accepted for a hosted agent, whose template puts the settings back at every start,
    and it is not hidden: the first line says `told its charter` or `NOT told its charter`. Which revision of a charter the
    agent has is decided by the file that Musher hands over, and not by these settings. Without the flag nothing changes.

19. **An agent can be started from the spec that Musher keeps.** `musher agent run <slug>` reads the newest published
    revision of the spec of the agent that is signed in here, and runs it. It works only for a spec whose home is Musher, and
    nothing of it is written here.
    - **What is in the folder is meant first, until the spec has moved into Musher.** When a file here is about the same agent
      and differs, neither is chosen: the agent is not started, and the message names both ways. `--from-musher` is one.
    - **A file or folder named just like the agent is no exception**
      ([#351](https://github.com/musher-dev/musher-cli/issues/351)). It was a path before there were slugs, and it stays one
      for an agent whose spec is a file, for one that isn't signed in here, with `--no-connect`, and while Musher doesn't
      answer, which a warning says. Otherwise the old text would be run although the spec has moved. When it isn't the agent's spec, it is ignored,
      and the command says so. It never makes the command ask for a sign-in.
    - **Without Musher it does not start.** No copy is kept: an old one could start the agent without a limit that was added
      since, and nobody would notice. The price is that an agent started this way stays down for as long as Musher is away,
      also after a crash. The message says how to start it from a file.
    - **A newer revision counts from the next start.** The agent that runs is not told of it. The first line names the
      revision.
    - **It signs the agent in the first time**, when a person at the terminal approves it. The approval finds the agent by its
      slug, and would add one for a slug that none has, so the command says which answer to expect.
    - **An agent's key cannot do this**, because Musher lets it read no spec
      ([platform-api#3793](https://github.com/musher-dev/platform-api/issues/3793)).

### The desk

A plan is made first without Musher, so that a mistake in a document or an argument is found before anybody is asked to
approve. With a desk from Musher it is made again. Only then are the files written and the harness asked what it would tell.

| `--desk` | On Musher | What happens |
| --- | --- | --- |
| No | One desk | The agent is told that desk and its charter |
| No | None, or desks are turned off | The agent has no desk, and nothing is said of one |
| No | Nobody can say | The agent starts with its own charter, and a warning says that a desk's would be missing |
| No | More than one | Not started. A guess would leave out the limits of the others |
| No | One whose text breaks a rule | Not started, as with a file. The agent is known to have limits that it cannot be told |
| Yes | The same desk | The file is used. A warning says when its charter differs from the one on Musher |
| Yes | A different desk | Not started |
| Yes | None, or desks are turned off | The file is used |
| Yes | Nobody can say | The file is used, and a warning says that the two were not compared |

Two desks are the same when the handle on Musher is the slug in the file. A desk that a person staffs is not the agent's,
even when their key is used.

The text from Musher is held to the rules of one from a file: its lengths, no raw HTML, and no mark that would end the
charter early. It may also hold no control character except a tab and the end of a line. Musher refuses to store one, and
the check here does not rely on that. `--no-connect` reads no desk from Musher, and neither does `--dry-run`, which says so.

### How each harness is told

| | Claude Code | Codex |
| --- | --- | --- |
| The briefing | A file in the folder of the run, named by `--append-system-prompt-file` | `developer_instructions` in a profile, `$CODEX_HOME/musher-run-<id>.config.toml`, chosen with `--profile` |
| The person's own files | Untouched | Untouched. For this run the profile replaces a `developer_instructions` of their own, and the plan warns of that |
| A conversation that is resumed | Told again, with `--system-prompt-snapshot off` | Refused. Codex goes on with the text the conversation began with, and nothing turns that off |
| What else could replace it | Nothing known | `developer_instructions` in a `.codex/config.toml` of the project, or in settings that count for more |

Codex reads a profile only from its own folder, so that one file is not in the folder of the run. Its name has the run's in
it. The run notes the file before it is made, and it is removed with the run, or by the next start after a run that was
killed. The folder is held to the rule of point 10.

Codex says nothing when a profile is missing or another setting replaces the briefing. So an agent on Codex is started only
when two things are so:

- **No `.codex/config.toml` in this folder or above it names `developer_instructions`.** Codex reads that file once the
  person trusts the folder, which can also be after the start.
- **Codex itself says that it would tell the agent the whole briefing.** `codex debug prompt-input` prints what the model
  would be sent, without sending it. It starts the person's MCP servers, as the session does right after.

This was tried with Codex 0.163.0 and a stand-in for its model that kept each request.

### How OpenClaw is told

OpenClaw is a gateway whose conversations come from channels and schedules, and it has no argument that adds to what an
agent is told. The command starts `openclaw gateway` with these:

| | |
| --- | --- |
| The briefing | `.musher-agent/AGENTS.md` in the workspace of OpenClaw's one agent. The folder is made for the run and removed with it |
| What adds it | OpenClaw's own hook `bootstrap-extra-files`, turned on in an `openclaw.json` in the folder of the run |
| The person's own files | Untouched. The settings of the run include the person's `openclaw.json`, and the workspace keeps its `AGENTS.md` and `SOUL.md`, which the agent is told too |
| The person's folder | Named in `OPENCLAW_STATE_DIR`. Without it OpenClaw looks for skills, hooks, plugins and media beside its settings, which are the run's and are removed with it |
| Limits | OpenClaw cuts a long file and tells only the agent. The run raises its limits, so that the briefing is told whole |

The file is named `AGENTS.md` because OpenClaw tells a subagent only of files with such a name. It has the same path in
every run, because OpenClaw tells an older conversation of a file again when its path is new. One run at a time holds the
folder, with a lock as in point 10, and the next takes over what a killed one left.

An agent on OpenClaw is not started when OpenClaw:

- **is not set up**, or does not say how it is;
- **has more than one agent**, because which of them is this one would be a guess;
- **has its Codex plugin on**, which leaves out a file of that name. Its list of plugins says so, and its settings do
  not: a plugin that is installed is on without a word of it in them;
- **has its settings outside the folder of all else**, with `OPENCLAW_CONFIG_PATH` and no `OPENCLAW_STATE_DIR`. It then
  uses two folders, of which a run can name one. With `--keep-settings` (point 18) it names neither, and starts;
- **does not have the hook** in its settings when asked, with the variables of the run.

This was tried with OpenClaw 2026.12.19 and 2026.12.24 and a stand-in for its model that kept each request. The whole
charter was in a new conversation, the next message of the same one, an older one after a restart, a scheduled job and a
subagent. Version 2026.12.24 keeps the first text of a conversation that began without the
charter, and adds the charter as an update to it.

### How Hermes is told

Hermes has no argument and no file of settings of a run that adds to what an agent is told. It has a variable:

| | |
| --- | --- |
| In a terminal | `HERMES_EPHEMERAL_SYSTEM_PROMPT`, which Hermes adds after the person's own `SOUL.md`, and `--cli` |
| As `gateway run` | The same variable, and `.musher-agent/briefing.md` in Hermes's folder, made for the run and removed with it. One run at a time holds it, as with OpenClaw |
| The chat of a hosted agent | Hermes's HTTP API leaves the variable out. So the chat bridge reads that file before each message and sends it as the `instructions` of the request |
| The person's own files | Untouched |

**The briefing is then in the environment of Hermes and of what it starts.** Only the same user and root can read it there,
who could read the file of another harness too. A charter is no secret, and point 9 keeps it out of the list of processes.

An agent on Hermes is not started when:

- **a conversation is resumed**, with `--continue` or `--resume`. One that began without the charter goes on without it, and
  Hermes does not say which that is;
- **it is asked for its other interface**, with `--tui`, which was not tried. `--cli` is there because a person's settings
  can choose that one too;
- **its `.env` or `config.yaml` names the variable.** That counts for more than what Hermes is started with, also when it is
  empty, and Hermes says nothing. The same goes for the folder of a profile that `hermes profile use` chose, and for
  the one of an organization, `/etc/hermes`;
- **it is given another profile**, with `--profile`, because those files are then others;
- **a gateway is asked for with anything but `gateway run`**, which would not run in this terminal. A gateway also gets
  `--no-supervise` and `--external-supervisor`, without which Hermes's own image hands it to another program.

The chat bridge refuses a message when the file cannot be read, is empty, or is gone after it was there. When there never was
one, the agent was started without a spec, and is told nothing.

This was tried with Hermes Agent 1.1.0 and a stand-in for its model that kept each request. The whole charter was in a new
conversation, and in each message to the HTTP API that brought it.

The exit code says how the harness ended:

| Harness | Exit code |
| --- | --- |
| Ended with 0 | 0 |
| Ended with another code, which the message names | 6, a program the command ran failed |
| Was interrupted | 130 |
| Ended because this command was asked to stop | 0 |
| Did not end when it was asked to, and was killed | 6 |
| Was not started: it is not installed, or its briefing could not be kept safe | 4 |
| Was not started: `--desk` and Musher name different desks, or Musher names several | 10 |
| Was not started: a spec here and the one in Musher differ, or the spec is not kept in Musher | 10 |
| Was not started: the spec or the desk breaks a rule | 11 |

## Alternatives considered

- **Writing the charter into the folder**, as a `CLAUDE.md` or a setting. It would change somebody's repository, and stay
  there after the agent is gone.
- **A configuration folder of the harness's for each agent.** It would hide the person's sign-in and settings.
- **Passing the text as an argument.** Every user of the machine could read it in the list of processes.
- **Turning `access` into the harness's permission rules.** They would look like enforcement, and a harness that has a shell
  can go around them.
- **A terminal of our own around the harness**, as an early version of the CLI had. It is much code, and what it could add
  is not needed to start an agent.
- **Passing Codex the text with `-c`.** It would count for more than a project's file, but it is an argument, which every user
  of the machine can read.
- **Naming the profile after the agent, and keeping it.** What Codex saves in it would last, but two runs of one agent would
  share a file, and a charter would stay on the machine after the agent is gone.
- **Checking the whole of a desk's document.** The rules of the desk specification would have to be written and vendored for
  a file of which four fields are read. Those four are checked, and so are the names of the fields around them.

## Consequences

- Nothing makes an agent keep to its charter. It is told, and its credentials bound it.
- Claude Code keeps the text a conversation began with, so one that is resumed would go on without the charter. The command
  turns that off when it is started with a conversation to resume. It cannot for one that is opened from inside Claude Code.
- Neither can it stop `/resume` inside Codex.
- Codex saves what a person chooses during a run, such as to trust the folder or a model, in the profile. It is gone when
  the run ends. Choices made in Codex without musher last.
- An agent that another starts, such as a subagent, is told only what its harness tells it.
- OpenClaw reads the briefing for each conversation. If somebody removes the file while the gateway runs, new
  conversations go without it and nothing says so.
- Whoever calls Hermes's HTTP API without the chat bridge has to send the charter, or the agent is not told it. That
  includes pages of Hermes's own that use it. Channels such as Slack were not tried.
- Hermes reads its `.env` at the start, where it is checked. One that names the variable later counts from the next start,
  which is then refused, or earlier if Hermes reads the file again.
- OpenClaw refuses to change its settings while it runs on those of a run. They are changed without musher.
- Files that a person's own settings add with the hook's older names, `patterns` and `files`, are left out of a run, and the
  plan warns of that. Those in `paths` stay.
- A gateway that is asked to stop may want minutes to finish what its agent is doing. It gets the 7 seconds of point 11.
- A new field of the agent specification fails a test until somebody says what it does here.
- Where a group can write in the home folder, or a folder above it belongs to a third user, no agent is started until
  that is changed. The message names the folder.
- A harness that is killed may leave the terminal without echo. `reset` brings it back.
- `MUSHER_AGENT_BRIEFED` says that a briefing was given, and proves nothing: whoever starts a program can set it.

## Enforcement

`TestAgentRunFromMusher`, `TestAFileAndMusherDiffer`, `TestWhatIsHereIsMeantFirst` and `TestNotStartedFromMusher` hold point 19.

`internal/policy` `TestPlansArePure` lists all that the two packages may import. `TestSavedPlans` compares the plan of each
example agent with a saved one, and `TestEveryFieldIsAccountedFor` walks the agent schema. `TestBriefingIsTheSpecifications`
holds the briefing to the vendored schema. `TestClaudeCodeRefusesToRunUntold` and `TestCodexRefusesToRunUntold` list the arguments that are refused, and
`TestCodexIsNotStartedUntold` what else keeps an agent on Codex from starting. `TestOpenClawRefusesToRunUntold`, `TestOpenClawIsToldAllOfALongCharter`
and `TestOpenClawIsNotStartedUntold` do the same for OpenClaw, and `TestHermesRefusesToRunUntold` and `TestHermesIsNotStartedUntold` for Hermes. `TestEveryMessageBringsTheBriefing`
holds the chat bridge to it, and `TestHermesWithoutASpecIsToldNothing` point 17. `TestAgentRunWithoutASpec`, `TestASpecThatIsThereCounts` and
`TestNoSpecIsOnlyTakenWhenAsked` hold point 17, with `TestACharterEndsWithItsSpec`, which kills a run and starts again,
`TestAnEarlierCharterIsNotTold` and `TestNoCharterIsOnlySaidWhenItIsSo`. `TestOpenClawOnItsOwnSettings`, `TestOpenClawThatItsOwnerKeepsUntold` and
`TestOpenClawSaysWhatItsOwnSettingsDo` hold point 18.

`TestBothHarnessesAreToldTheDeskOnMusher`, `TestCodexIsAskedAboutTheDeskToo`, `TestADeskThatMusherDoesNotName`,
`TestADeskInAFileAndOnMusher` and `TestADeskOnMusherThatCannotBeTold` hold the table of desks, and
`TestOneBoundOverAllThatMusherIsAsked` and `TestNoAnswerAboutTheSpecKeepsAnAgent` the one limit on waiting.

`internal/rundir` tests who may write above a run and that no link is followed. `test/script` runs the real program around
a harness in a pseudo-terminal: `TestAgentRunInATerminal` for Ctrl-C and a terminal that closes, `TestAgentRunIsSuspended`
from a shell with job control, and `TestAgentRunIsApproved` for the first run. `TestTheHarnessGetsNoCredential` compares
the harness's environment with the CLI's.
