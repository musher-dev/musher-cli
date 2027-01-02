---
title: Host has Musher run an agent that is there
date: 2027-01-01
status: proposed
deciders: ["@justinmerrell"]
---

# 0011 — Host has Musher run an agent that is there

## Context

`musher deploy` puts an agent's spec in force and starts nothing ([0010](0010-deploying-an-agents-folder-puts-its-spec-in-force.md)),
because starting one took several requests, and each key restarted it. platform-api 59.2 starts an agent of the
organization with its keys in one request, and 59.4 says which agents a caller may start, and which harness takes a spec
and keys. Until now the only way to have Musher run an agent here was `agent create`, which makes a second one.

## Decision

- **`musher agent host <agent>`** has Musher run an agent that a person ran until now. It is the same agent, with its name
  and its record. `create` would promise a new one, and `update` is for an agent that Musher runs already.
- **It asks Musher whether the caller may**, before it asks the person for anything. It works nothing out from roles.
- **A key's value is never an argument.** `--key NAME` takes it from the environment, `--key-file NAME=PATH` from a file or
  standard input, and in a terminal the command asks for each key that the spec needs and that was not given. A value after
  `--key NAME=` is refused, and the refusal does not repeat it.
- **Only the keys that the spec asks for are taken**, where there is a spec. Another name is most likely misspelled, and the
  agent would start without the key it needs.
- **A missing key stops nothing.** The command says which are missing, before and after. An agent is ready once its setup is
  done, and that is Musher's to say (pelorus decision 0278).
- **A harness that takes no spec is a warning, and one that takes no key refuses the keys.** The first is a choice. The
  second would throw away what the person typed.
- **It ends by saying to stop the copy the person runs.** The CLI can't stop it: it doesn't know where it is.

## Consequences

- An agent can't run it: Musher takes a start from a person, or from a key that acts as one.
- It costs money, so it asks first and needs `--yes` without a terminal, as `agent create` does.

## Enforcement

`internal/cli/hosted/host_test.go`, which also holds that no output has a key's value. The contract test holds the calls to a
released platform-api.
