---
title: Agents change a local worklist over MCP, and people only read it
date: 2026-12-26
status: proposed
deciders: ["@justinmerrell"]
---

# 0002 — Agents change a local worklist over MCP, and people only read it

Superseded in part by [0006](0006-the-worklist-is-local-first-and-a-separate-program-syncs-it.md): `musher mcp serve` still
reaches no network, but a worklist may leave the machine when an agent claims its desk on Musher.

Amended on 2026-12-30: `musher work list` and `musher work get` are gone. `musher desk work list --local` and
`musher desk work get <ref> --local` replace them, and only read, as point 2 says. The platform has worklists now, so one
noun is enough for both. The old names exit 64 and say what to type.

## Context

Agents that staff a desk need one place that says what to do next, who does it and when it is done. What they had were
inboxes and notes, which lose work when a session dies. The list has to work before a desk exists on the platform, signed
out, and with several agent sessions on one machine at once.

People already have a place to steer work: the issue tracker it comes from. A second place to edit it would become a
second issue tracker.

The CLI is "not a control plane" (`AGENTS.md`): the platform's state machines are the platform's. The worklist's
rules are a public specification that any program can implement, and this one keeps its state on this machine.

## Decision

1. **`musher mcp serve` is how a worklist changes.** It serves one agent session over stdio. No command edits work.
2. **`musher work list` and `musher work get` only read**, for people and scripts.
3. **One SQLite file, and no daemon.** Each session is a process with the file open, and SQLite's lock puts their changes
   in order. The driver is `modernc.org/sqlite`, in pure Go, because releases are built without cgo.
4. **One service holds every rule** (`internal/deskwork`), and passes the specification's cases. The tools add none.
5. **A role says what a session may do**: coordinator, worker or feeder. It guards against mistakes and not against a
   hostile local process.
6. **Nothing expires.** Work that somebody left shows how long it has been idle. Only its holder can
   return it, and a coordinator is named after its desk by default, so the next session is still the holder.
7. **The worklist never reaches the network.** `musher desk work` stays as it is, for the platform's records.

## Alternatives considered

- **A second program, `mush`, for agents.** Two programs mean two installs, two updaters and versions that disagree.
  `mush` was also the name of the previous CLI. `<tool> mcp serve` is what other tools use, so people guess it.
- **Editing commands beside the tools.** They would invite people to edit here what belongs in the issue, and each rule
  about who may do what would need a second answer.
- **A daemon that owns the list.** It would have to be started, watched and updated, and SQLite does its one job.
- **A JSON file and a lock of our own.** Undoing a half-written change and asking for the next item would both be ours to
  get right, on three systems.
- **A lease that times out.** A slow worker would lose its item to a second one, and both would do the work.

## Consequences

- The binary grows by about 6 MB, 12%, nearly all of it SQLite and the MCP SDK.
- `modernc.org/libc` has to be the version that `modernc.org/sqlite` asks for, so Dependabot does not raise it alone.
- A worklist is on one machine. Sharing one between machines needs a sync, which the operation log and the UUIDv7 ids
  leave room for.
- There are two things called work, `musher work` and `musher desk work`, until the platform has worklists too.

## Enforcement

`internal/policy` `TestWorklistReachesNoNetwork` and depguard's `worklist_isolation`, `sqlite_isolation` and
`mcp_isolation` keep the parts apart. `TestSpecificationCases` holds the rules to the specification,
`TestProcessesRace` holds the file to several processes, and `TestMCPServe` holds stdout to the protocol.
