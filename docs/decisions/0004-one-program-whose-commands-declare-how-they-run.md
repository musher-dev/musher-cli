---
title: One program, whose commands declare how they run
date: 2026-12-28
status: proposed
deciders: ["@justinmerrell"]
---

# 0004 — One program, whose commands declare how they run

Amended by [0007](0007-a-slim-edition-for-images-in-which-agents-work.md): the program is also built with a shorter list
of commands.

## Context

`musher` is a tool that people run, and also software that other programs keep running: the host agent starts
`musher runner`, an MCP client starts `musher mcp serve`, and a supervisor keeps `musher agent report` going. More of the
second kind will come.

We considered a second program, `mush`, for the commands that keep running. The CLI already told the two kinds apart, but
only by checks on a command's name in four files, and the checks disagreed: `validate` skipped the search for updates and
still showed the notice.

## Decision

1. **There is one program.** A command that keeps running is a command like any other, under the noun it belongs to.
2. **A command declares how it runs**, with `meta.WithLifecycle` in `internal/cli/meta/lifecycle.go`: whether it is a
   service, reads no config, leaves updates alone, or may be run as root. These are separate properties, because they
   vary separately: the reporter reads the config and never updates, and runner mode reads none and ends by itself.
3. **What declares nothing is ordinary.** A command under another takes its parent's declaration unless it has its own.
4. **A service runs in the foreground.** The CLI installs no service and starts nothing again. The machine's own supervisor does.

## Alternatives considered

- **`mush` for what keeps running.** We found no tool that divides its programs by how long a command runs. They divide by
  privilege, by where a program is installed, or by release. A flag would also move a command from one program to the other,
  as `--follow` or `--once` does. Two programs mean two installs, two updaters and versions that disagree, as decision 0002
  says, and `mush` was the name of an earlier CLI.
- **`mush` as a second name of the same file.** Windows would need a copy, which would be updated apart from the original.
- **One value, such as `one-shot` or `service`.** It could not say what the hooks need to know.

## Consequences

- `validate` no longer shows the update notice, and `update` and `completion` no longer look for updates in the background.
- If the program is too big for where a service has to run, such as somebody else's container image, a smaller build of it can
  be published. That is a question of size, to be decided when it is measured.

## Enforcement

`TestCommandPolicyLifecycle` lists every command that declares something, and refuses a service that would update itself.
