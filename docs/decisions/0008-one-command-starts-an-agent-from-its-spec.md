---
title: One command starts an agent from its spec
date: 2026-12-29
status: proposed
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
9. **A document's text is data.** The command is a list of arguments and no shell reads it. The text goes in a file, so it
   is in no list of processes. The files of a run are in a folder of their own in the runtime directory, which only this
   user can read, and are removed when the harness ends.
10. **The terminal is the harness's while it runs.** It gets Ctrl-C itself, and the CLI passes on a request to stop. The CLI
    says nothing in between.
11. **Musher is told how the agent is, if it can be.** The command signs the agent in as `agent link` does, and reports
    beside the harness as `agent report` does. Failing to do so is a warning, and never keeps an agent from starting or stops
    one. Musher does not receive the spec yet.

The exit code says how the harness ended:

| Harness | Exit code |
| --- | --- |
| Ended with 0 | 0 |
| Ended with another code, which the message names | 6, a program the command ran failed |
| Was interrupted | 130 |
| Ended because this command was asked to stop | 0 |

## Alternatives considered

- **Writing the charter into the folder**, as a `CLAUDE.md` or a setting. It would change somebody's repository, and stay
  there after the agent is gone.
- **A configuration folder of the harness's for each agent.** It would hide the person's sign-in and settings.
- **Passing the text as an argument.** Every user of the machine could read it in the list of processes.
- **Turning `access` into the harness's permission rules.** They would look like enforcement, and a harness that has a shell
  can go around them.
- **A terminal of our own around the harness**, as an early version of the CLI had. It is much code, and what it could add
  is not needed to start an agent.
- **Checking the whole of a desk's document.** The rules of the desk specification would have to be written and vendored for
  a file of which four fields are read. Those four are checked, and so are the names of the fields around them.

## Consequences

- Nothing makes an agent keep to its charter. It is told, and its credentials bound it.
- Claude Code keeps the text a conversation began with, so one that is resumed would go on without the charter. The command
  turns that off when it is started with a conversation to resume. It cannot for one that is opened from inside Claude Code.
- An agent that another starts, such as a subagent, is told only what its harness tells it.
- A new field of the agent specification fails a test until somebody says what it does here.
- The first version prints the plan and needs `--dry-run`. It says so, and starts nothing.

## Enforcement

`internal/policy` `TestPlansArePure` lists all that the two packages may import. `TestSavedPlans` compares the plan of each
example agent with a saved one, and `TestEveryFieldIsAccountedFor` walks the agent schema. `TestBriefingIsTheSpecifications`
holds the briefing to the vendored schema. `TestClaudeCodeRefusesToRunUntold` lists the arguments that are refused.
