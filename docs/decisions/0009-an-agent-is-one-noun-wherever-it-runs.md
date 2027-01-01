---
title: An agent is one noun, wherever it runs
date: 2027-01-01
status: accepted
deciders: ["@justinmerrell"]
---

# 0009 — An agent is one noun, wherever it runs

## Context

0.9.15 added `musher hosted-agent` beside `musher agent`, because the API has two resources: who an agent is, and what
Musher runs for it. A person has one agent. `agent list` already showed both kinds, `hosted-agent list` showed one of them
again, and `hosted-agent get` and `agent get` said different things of the same agent.

The product owner decided on 1 January 2027 that hosted agents merge into agents. The one thing that differs is whether
Musher runs the agent, or a person runs it and connects it.

## Decision

1. **People manage every agent with `musher agent`.** `create`, `update`, `stop`, `resume`, `restart` and `delete` move
   there from `hosted-agent`.
2. **`agent list` and `agent get` are the only ones.** `agent get` also says what an agent that Musher runs is made of, and
   what it used and cost this month.
3. **Where an agent runs is a fact about it**, shown as `RUNS ON`. A command that only Musher's own agents have refuses one
   that runs elsewhere with exit code 64, and says so.
4. **An agent is named by its slug, its name or its ID**, and by the ID of what runs it.
5. **The old names fail with exit code 64 and say what to type**, as in
   [decision 0001](0001-commands-are-a-noun-then-a-verb.md). They were out for a day.
6. **`hosted-agent chat-bridge run` keeps its name.** Images start it, no person types it, and its name is part of their
   contract.

## Alternatives considered

- **Keep two nouns, as the API has.** It tells people how Musher stores an agent, and they have to know which of two words
  theirs is.
- **A flag, such as `agent list --hosted`.** `--json` already answers `isHosted`, and nobody asked for the filter.
- **Rename `chat-bridge` too.** Every image an agent runs on would have to change on the same day.

## Consequences

- Scripts written against 0.9.15 or 0.9.16 break, and say how to mend them.
- The client still calls `/hosted-agents`. When the API has one resource, only `internal/client` changes.

## Enforcement

`contracts/cli/vocabulary.json` allows `restart`, `resume` and `stop` on `agent` and not on `hosted-agent`, and
`cmd/musher/command_policy_test.go` holds the commands to it.
