# Starting an agent

`musher agent run` starts an agent in the terminal it is typed in, from the agent's spec, an `agent.yaml`. It works out what
the agent has to be told, starts Claude Code, Codex, OpenClaw or Hermes with it, and stays until that ends. We call such a program a
harness. Read this before you change `internal/briefing`, `internal/harness` or `internal/cli/agent`, or when you set up a machine
that starts agents with it.

Why it works this way, the rules for desks and the exit codes are in
[decision 0008](../decisions/0008-one-command-starts-an-agent-from-its-spec.md). This page says how it is built and how to
work on it.

```mermaid
flowchart LR
    spec[agent.yaml] --> plan
    desk[(Desk on Musher)] --> plan
    file[desk.yaml, with --desk] --> plan
    subgraph run [musher agent run]
        plan[Plan] --> folder[Private folder, with the briefing]
        plan --> start[Start and stay]
        report[Report]
    end
    folder --> harness[Claude Code, Codex, OpenClaw or Hermes]
    start -- "gives it the terminal" --> harness
    report -- "asks how it is" --> harness
    report --> musher[(Musher API)]
```

## Try it

```bash
musher agent run agents/atlas --dry-run                      # what would be started, and what the agent would be told
musher agent run agents/atlas --no-connect                   # start it, and leave Musher out
musher agent run agents/atlas --desk desks/platform/desk.yaml --no-connect
musher agent run agents/atlas --no-connect -- -p "Who are you, and what do you never do?"
```

`--dry-run` starts nothing and writes nothing, and uses the network only to read a spec that is kept in Musher. It prints the
whole briefing, so it is the first thing to look at when an agent does not know something. `--json` goes with it.

The last command asks Claude Code one question and ends. An agent that was told its charter answers from it, which the
dry run cannot show.

Without `--no-connect` the agent signs in to Musher, which then shows how it is and may keep a copy of its spec. The first
time, a person approves that in the browser. Use an agent made for the purpose, on staging.

## Start from the spec in Musher

`musher agent run atlas` runs the newest published spec of the agent `atlas`, when that spec is kept in Musher. The first
time, a person approves the agent's sign-in in the browser. Choose the agent's organization there. The page then
finds the agent by its slug and offers to reconnect it. When it offers to connect one instead, decline: that would add a new
agent, because none in that organization has the slug.

A dry run asks nobody, and neither does a start without a terminal. They fail until the agent is signed in.

**Where somebody is signed in already, give the agent a profile of its own.** This keeps both sign-ins:

```bash
MUSHER_PROFILE=atlas musher agent run atlas
```

| What is here | What is run |
| --- | --- |
| An `agent.yaml`, `.musher/agent.yaml` or `agents/atlas/agent.yaml` about `atlas` that differs from the one in Musher | Nothing, until you name the file or add `--from-musher` |
| The same in a file or folder named just `atlas` | Nothing either, when the agent is signed in here and its spec is kept in Musher. Otherwise that file, with a warning while Musher does not answer |
| A file or folder named `atlas` that holds something else | The one in Musher, when the agent is signed in here. The command says what it ignored |
| None of these, or the same text | The one in Musher |

**In a script or a service, always add `--from-musher`.** Without it, a file left in the folder after its spec moved stops the
start as soon as somebody publishes a change in Musher. And a file named just `atlas` starts the agent with its old text
while Musher does not answer, also after a start that was refused. Line ends at the end of a file are no difference.

**Musher has to answer.** When it does not, the agent does not start, also when a supervisor starts it again after a crash. For
an agent that must come up without Musher, start it from a file, or keep a copy to start from by hand: its page offers the
`agent.yaml` as a download. Save it as `atlas.yaml` and run `musher agent run atlas.yaml`. Under that name it may be in any
folder, and it does not stop `musher agent run atlas` once it is out of date, as one in the three places above does.

An API key cannot read a spec, so this does not work with `MUSHER_API_KEY` or a stored key
([platform-api#3793](https://github.com/musher-dev/platform-api/issues/3793)).

## What happens, in order

| Step | Where | If it fails |
| --- | --- | --- |
| 1. Read the spec, here or in Musher, and the desk's file if there is one | `cli/agent/run.go`, `cli/agent/slug.go`, `project` | Not started |
| 2. Make the plan, without Musher. On OpenClaw, ask it first how it is set up. On Hermes, look for files that would replace the briefing | `briefing`, `harness`, `harnesssetup` | Not started |
| 3. Sign in as the agent, and read the desk it staffs. With a desk from Musher, make the plan again | `cli/agent/connect.go`, `cli/agent/desk.go` | Starts, with a warning. Not when Musher names a desk that cannot be used |
| 4. Write the briefing in a folder that only this user can read | `rundir` | Not started |
| 5. On Codex and OpenClaw, ask what the agent would be told | `cli/agent/settings.go` | Not started |
| 6. Say in one line what is started, then the warnings | `cli/agent/start.go` | |
| 7. Send the spec to Musher | `cli/agent/spec.go` | Starts |
| 8. Start the harness, and report beside it | `service`, `agenthealth` | A harness that does not start is an error. A report that fails goes to the log |
| 9. Wait, remove the folder, and end as the harness did | `service`, `rundir` | |

Two rules explain most of it. **An agent that cannot be told its charter is not started**, so steps 1, 2, 4 and 5 end the
command. **With the spec in a file, an agent starts while Musher is away too**, so steps 3, 7 and 8 only warn. Everything asked of Musher
before the start shares 15 seconds, apart from the time a person takes to approve.

## Who does what

| Package | Does |
| --- | --- |
| `briefing` | Makes what the agent is told, as data and as text: who it is, its desk, its machine and both charters |
| `harness` | Turns a briefing into a plan: the command, the variables, the files, the warnings, and the fields of the spec that change nothing. One file for each harness |
| `cli/agent` | Reads the documents and the harness's settings, asks Musher, and carries the plan out |
| `harnesssetup` | Reads how the harness is set up here, and what could replace the briefing |
| `rundir` | Keeps the files of a run in a folder of their own, and removes those of runs that died |
| `service` | Starts the harness, passes a stop on, and says how it ended |
| `agenthealth` | Asks the harness how the agent is, and reports it |

`briefing` and `harness` touch no file, network or program, and `internal/policy` holds them to that. This is why a plan can
be printed before anything happens, and compared with a saved one in a test.

## What the agent is told of its role

One of these, the first that is known (agent v2 §4 and §10.1):

| Known | The agent is told | Where it comes from |
| --- | --- | --- |
| The position it fills at its desk | "You are Atlas, Head of Platform." | Only Musher can say who fills a position. Its API does not yet, so no agent is told one today |
| Its expertise | "You are Atlas. Your expertise is Site reliability engineering." | `profile.expertise` in the spec |
| Its own title | "You are Atlas, Head of Platform." | `profile.title` in the spec, which is deprecated |

The line that says what is started has the same order. The plan lists a field that gave way to another among those with no
effect. A `desk.yaml` may list `positions`, which are checked. It never says which one the agent fills, so none is guessed,
also when there is only one.

A Musher that checks by specifications before 2.21.0 does not take a spec with `expertise`. The agent starts and is
reported all the same, the command names the field, and Musher keeps the spec it had. The next start sends it again.

## How the harnesses differ

| | Claude Code | Codex | OpenClaw | Hermes |
| --- | --- | --- | --- | --- |
| What is started | A session in this terminal | A session in this terminal | `openclaw gateway`, whose conversations are elsewhere | A session in this terminal, or `hermes gateway run` |
| Is told with | `--append-system-prompt-file` | A profile in its own folder, chosen with `--profile` | One more `AGENTS.md` in the agent's workspace, which settings of this run name | A variable. A gateway has a file too, which the chat bridge sends with each message |
| When it cannot read the briefing | Refuses to start | Says nothing. So it is asked first, in step 5 | Says nothing. So it is asked first, in step 5 | Says nothing, when its own `.env` replaces the variable. So that is looked for, in step 2 |
| Going on with an earlier conversation | Works, and the agent is told again | Refused | Works, and the agent is told again | Refused |
| Who chooses the model | The spec | The spec | The settings of OpenClaw | The settings of Hermes |
| What Musher is told | Whether it works, waits or is idle | Unknown, because Codex does not say | Nothing yet. The API knows no such harness ([platform-api#3625](https://github.com/musher-dev/platform-api/issues/3625)) | Nothing yet, as with OpenClaw |

All refuse arguments after `--` that would replace the briefing or move the session out of this terminal. The lists are
`claudeCanBeTold`, `codexCanBeTold`, `openClawCanBeTold` and `hermesCanBeTold`.

OpenClaw takes some seconds for each question, so a start on it takes 15 to 30 seconds longer than `openclaw gateway`. The
questions are asked one after the other. On a machine where OpenClaw has never run, two at once made one of them fail.
There OpenClaw also makes its own folders for state and logs when it is asked, with `--dry-run` too.

OpenClaw reads the briefing for each conversation. If somebody removes `.musher-agent` from the workspace while the agent
runs, new conversations go without the charter and nothing says so.

Hermes is told by a variable, so the briefing is in its environment and in that of what it starts. Other users cannot read
it there. In Hermes's own image, name a folder of the user that runs it in `MUSHER_RUNTIME_DIR`: the usual one there belongs
to another. No template starts a hosted agent on Hermes with this command yet.

## Start agents with it from a program

A supervisor or a container can start agents with it too. The development container of Musher's own agents runs:

```bash
musher agent run <agent>/agent.yaml --desk <desk>/desk.yaml --harness claude-code --no-connect -- <Claude Code's arguments>
```

- **It needs a terminal where the harness does**, as Claude Code and Codex do. That container uses tmux. OpenClaw's
  gateway needs none, and neither does that of Hermes.
- **It never starts anything again.** The supervisor decides that. Exit codes 4, 10, 11 and 64 mean that the agent was
  refused a start, so trying again changes nothing until a person does something. 10 means that two places disagree and a
  person has to choose: the spec here and the one in Musher, where the spec is kept, or the desk of `--desk` and those on
  Musher. 3, 5 and 13 mean that Musher did not answer, or not in time, or was asked too often: the next try may succeed.
  1 can be an error inside Musher, which may pass too.
  6 and 130 mean that it ran and ended, or that the harness could not be started.
- **Stop it with SIGTERM.** The harness gets 7 seconds, and the command ends within 10. `--stop-timeout` gives it another
  time, which has to be shorter than the supervisor's.
- **`MUSHER_AGENT_BRIEFED`** holds the agent's slug for everything the harness runs. A hook that tells sessions their
  charter can then leave this one out.
- **With `--no-connect`, `--desk` is the only way to name a desk.** `musher agent report` or `musher agent link` can then
  report the agent from a process of its own.

### In the container of a hosted agent

```bash
musher agent run <file> --allow-no-spec --harness openclaw --keep-settings --no-connect --stop-timeout 25s
```

- **Its owner keeps the settings.** With `--keep-settings` OpenClaw runs on its own `openclaw.json` alone, so its owner can
  choose a model or add a server in the Control UI while it runs. Those settings then have to name the briefing. The
  template writes these before each start:

  | Setting | Value |
  | --- | --- |
  | `hooks.internal.enabled` | `true` |
  | `hooks.internal.entries.bootstrap-extra-files` | `{"enabled": true, "paths": [".musher-agent/AGENTS.md"]}` |
  | `agents.defaults.contextInjection` | `"always"` |
  | `agents.defaults.bootstrapMaxChars` | `60000` |
  | `agents.defaults.bootstrapTotalMaxChars` | `1000000` |

- **The launcher or template must also stop when one of these writes fails**, or the agent runs without its charter.
- **Its owner can switch the charter off, until the next start.** Whoever can change the settings can remove these, and the
  next conversation then goes without. The template puts them back at every start. A setting of the agent itself, in
  `agents.entries`, wins over the defaults and is not put back.
- **The first line in the log says `told its charter` or `NOT told its charter`**, as the settings are at the start. A
  warning says why not. The agent starts all the same.
- **With more agents than one, the default one is this agent.**
- **OpenClaw finds its folders by itself.** The command names no other settings file or state folder. The image sets
  `OPENCLAW_CONFIG_PATH` and `OPENCLAW_STATE_DIR`, both on its volume. Settings that are mounted elsewhere work too.

- **The spec is a file that Musher hands over.** The command does not fetch it, so an agent starts while Musher is away, and
  a restart does not bring in a newer spec.
- **An agent may have none.** With `--allow-no-spec` a file that is empty or not there starts the harness as it starts by
  itself, and the first line in the log says so, with the path. A spec that is there and wrong starts nothing.
- **The launcher must stop the container when it cannot write the spec's file.** A write that fails can leave 0 bytes, and an
  empty file means "no spec": the agent would start without its charter. Write to another name, check that, and rename it.
- **A charter goes with its spec, for new conversations.** A killed run leaves its briefing on the volume, and the owner's
  settings still name it. A start without a spec removes it first and says so. It starts nothing when another run has that
  file or no run made it. When OpenClaw does not list its agents, it starts, and says that a charter may still be told.
  OpenClaw 2026.12.24 saves the first text of a conversation, so one that began with the charter keeps it. Start a new one.
- **Keep `--stop-timeout` below the container's own limit**, which is 30 seconds for a hosted agent. The command warns above
  that. A container that is killed first leaves the briefing behind.
- **Nobody is there to approve a sign-in**, so `--no-connect` leaves Musher out.
- **It does not run the chat connection.** The image's launcher does, beside this command, because only that keeps the key
  of the chat from the agent.
- **It starts the harness once.** The container starts it again.

`MUSHER_RUNTIME_DIR` names the folder for the briefings, when the usual one is not safe. Nobody else may be able to write
in it or above it.

## Add a harness

1. Implement `harness.Harness` in a file of its own, and add it to `harness.All`. Find out what the program does when the
   briefing is missing, replaced or part of an older conversation. If it can start without it and say nothing, give the
   plan a `Check`.
2. List the arguments that would replace the briefing or take the session elsewhere, and refuse them.
3. Say in `fields.go` which fields of the spec change nothing on it.
4. Add a reader to `agenthealth`, and to `agenthealth.ReaderOf`, so that Musher can be told how the agent is. The API has to
   know the harness's kind before it takes reports of it.
5. Save its plans, and add it to the tables here and in decision 0008, with the version you tried it with.

## Tests

| To check | Run |
| --- | --- |
| What each example agent is told, on each harness | `go test ./internal/harness`. With `-update-golden` it saves the new plans. Read the difference before you commit it |
| The briefing against the specification | `go test ./internal/briefing` |
| Desks, signing in, the spec, and what keeps an agent from starting | `go test ./internal/cli/agent` |
| The real program around a harness, in a terminal: Ctrl-C, Ctrl-Z, a stop | `go test ./test/script -run TestAgentRun` |
| A real OpenClaw: killed and started again, an old chat and a new one | `MUSHER_TEST_OPENCLAW=<folder of the openclaw program> go test ./test/script -run TestRealOpenClaw -v`, see below |

All but the last use a stand-in for the harness. CI skips the last, so run it by hand before you change how OpenClaw is told,
and before you raise the version it was tried with. Run `npm install openclaw@<version>` in an empty folder, whose
`node_modules/.bin` is the folder to name. It takes some minutes and costs nothing, because its model is a stand-in. For
Claude Code, Codex and Hermes there is no such test: try them by hand. For Hermes, run its image without a network, with a
stand-in for its model that prints what it is sent, and look for the charter there.
