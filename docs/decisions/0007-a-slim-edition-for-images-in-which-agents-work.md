---
title: A slim edition, for images in which agents work
date: 2026-12-28
status: accepted
deciders: ["@justinmerrell"]
---

# 0007 — A slim edition, for images in which agents work

Amends [0004](0004-one-program-whose-commands-declare-how-they-run.md): there is still one program, and now it is built
with one of two lists of commands.

## Context

Decision 0004 left a smaller build open as a question of size, "to be decided when it is measured". It is measured now, for
linux/amd64:

| Edition | Program | Compressed |
| --- | --- | --- |
| Full | 58.1 MiB | 20.0 MiB |
| Slim | 22.4 MiB | 8.6 MiB |

Most of the difference is the build engine: BuildKit, Buildpacks and Docker's client. An agent in a container of its own
builds no images. It serves a worklist, works at a desk and reports how it is. Its image carries the engine all the same:
every machine that runs the agent downloads it, and every scan of the image reports the weaknesses of code that never runs.

Such a copy is also pinned by whoever builds the image. One that replaced itself would no longer be the one they tested.

## Decision

1. **One program and two lists of commands, chosen by a build tag.** `cmd/musher` built with the tag `slim` is the slim
   edition, and without it the full one. The packages below it are the same, and so is every command that both have.
2. **The slim edition has `mcp`, `desk`, `agent`, `auth` and `version`.** A command joins it when an agent in a container
   needs it. A noun can be in both editions with fewer commands in this one: `hosted-agent` has its `chat-bridge` here,
   and not what people manage hosted agents with.
3. **It never has the build engine, the interactive UI, self-update or runner mode.** Neither the commands nor the
   packages they need are linked. A bare `musher` prints the help.
4. **A command it lacks fails with exit code 64**, and says that this is the slim edition and that the full one has it. It
   is never taken for a typing error.
5. **It is for Linux, on amd64 and arm64.** The archive is `musher_<version>_linux_<arch>_slim.tar.gz`, beside the others
   in the release and in the same `checksums.txt`. The program inside is still called `musher`, so what starts it does not
   change with the edition.
6. **`_slim` comes after the architecture.** Copies of older versions update themselves to the first file of a release
   that ends in `_linux_amd64.tar.gz`. With `slim` anywhere before that, some of them would replace themselves with an
   edition that lacks most of their commands.
7. **Whoever pinned it updates it**, by pinning another version. It looks for no new version and mentions none.
8. **`musher version` says which edition it is**, and so does its JSON, as `edition`.

## Alternatives considered

- **Only the full edition.** Every image would go on carrying an engine it never starts, at more than twice the size.
- **A second program with a name of its own.** Decision 0004 refused one, and its reasons hold: two names to install,
  document and keep at one version. An agent's configuration would name another program in a container than on a laptop.
- **A second `main` package.** Two places would say how the program starts, reports an error and ends. The tag changes one
  file.
- **An engine that is downloaded when it is first needed.** The full edition would have to fetch and check a second
  program, and could no longer build without the network or from one file.
- **Compressing the program.** It would be as large in memory, start more slowly, and be reported by virus scanners.
- **An edition for each command.** Each would need its own archive, tests and budget, and most of the size is gone with
  the first.

## Consequences

- A change to a command that both have reaches both, and is tested in both.
- Text that both print may name a command only the full edition has. It then needs a second wording, which
  `buildinfo.ByEdition` picks.
- A release has two more files. An installer that guesses which file it wants has to prefer the one without `_slim`.
- The slim edition must be chosen by its file's name. `install.sh`, `install.ps1` and `musher update` never choose it.

## Enforcement

`TestSlimIsTheFullEditionWithoutWhatItLacks` compares the two lists, both ways. `TestSlimLinksNoEngine` reads what the
slim program really links. `TestSlimNamesOnlyWhatItHas` finds texts that name a command it lacks. The script tests run
against both programs, and `task check:size` has a limit for each.
