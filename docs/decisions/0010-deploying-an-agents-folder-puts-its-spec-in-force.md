---
title: Deploying an agent's folder puts its spec in force
date: 2027-01-01
status: proposed
deciders: ["@justinmerrell"]
---

# 0010 — Deploying an agent's folder puts its spec in force

## Context

`agent link` and `agent run` send an agent's spec as the agent itself ([0003](0003-the-cli-reports-how-an-agent-is-and-never-acts-on-it.md)).
Musher keeps that as a copy and hands it to no agent that it runs. So an agent that is kept in a repository could not run
on Musher, and `musher deploy` found nothing to deploy in its folder. Pelorus decision 0278 lets a person send the file,
and then it is in force.

## Decision

- **`musher deploy` deploys an agent** where the project has an `agent.yaml`, and neither a blueprint nor a component. A
  project that runs something deploys that, as before, whatever it also presents.
- **It is a person's command.** It uses the sign-in or the key that is there, and never asks an agent to sign in. Musher
  refuses an agent, whichever credential it uses, and the CLI does not decide that itself.
- **The slug is the natural key.** An agent of that slug is updated. One that has no slug yet is found by its name, so a run
  that added the agent and then failed is repeated without a second one. With neither, the agent is added.
- **No agent is added where Musher takes no specs.** The CLI asks what is turned on for the organization first, because
  agents are on for everyone and their specs are not.
- **The same file again adds nothing**, because Musher says so and not because the CLI compared. A build server may run the
  command on every push.
- **It restarts nothing.** An agent that Musher runs goes on with the revision it runs, and the command says so.
- **It ends by saying what is left**: the required setup steps that Musher answers as not done. It works none out itself.
- **The rules of 0003 for a spec stand**: the whole file byte for byte, a person is told before it leaves, and no answer
  about it is repeated.
- **Flags of an app are refused**, not ignored. An agent's spec says all there is to say of it here.

## Consequences

- Musher asks a new agent for a title, and a spec may state none. The agent is then added with its expertise as its title,
  or with the word Agent.
- A member who may not add agents is told how to connect one instead.
- The command starts no agent on Musher. That needs a harness, a spend cap and the agent's keys in one request, which the
  API does not take yet.

## Enforcement

`internal/platform/agent_deploy_test.go` and `internal/cli/project/deploy_agent_test.go`. The contract test holds the calls
to a released platform-api.
