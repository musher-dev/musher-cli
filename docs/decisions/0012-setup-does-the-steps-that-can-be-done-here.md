---
title: Setup does the steps that can be done here
date: 2027-01-02
status: proposed
deciders: ["@justinmerrell"]
---

# 0012 — Setup does the steps that can be done here

## Context

An agent is ready once it runs and every required step of its setup is done (pelorus decision 0278). `musher deploy`
says what is left, and `musher agent host` starts one with its keys. Nothing here did a step afterwards: a key that was
missing or had expired was given in the Console. Pelorus 0278 asks the CLI for a command that does the steps.

## Decision

- **`musher agent setup <agent>`** lists every step with how it stands, for an agent that Musher runs and for a
  self-hosted one, and then does the ones it can.
- **Today that is a hosted agent's keys.** It gives one that is missing, and replaces one that does not work. A key is
  given as for `host`: by `--key`, by `--key-file` or at a prompt, and never as an argument.
- **Musher works the list out.** The CLI reads it before and after, and decides for no step whether it is done.
- **It asks before it gives a key**, because an agent that runs restarts once for each. With no key to give it changes
  nothing, so it asks nothing and needs no `--yes`.
- **Keys go one at a time.** If one is refused, the ones before it stay, and the error names them.
- **What it can't do, it says where to do**: a self-hosted agent's key where that agent runs, and an answer to an
  agent's request on its page in the Console.
- **It exits with 0 while steps are left.** Listing them is what was asked for. `--json` has the counts.

## Consequences

- When the specification gains `setup` steps and `check` commands, this command is where they are answered and run.
- It is not in the slim edition. What runs there is the agent, and these are a person's steps.

## Enforcement

`internal/cli/hosted/setup_test.go`, which also holds that no output has a key's value. The contract test holds the
calls to a released platform-api.
