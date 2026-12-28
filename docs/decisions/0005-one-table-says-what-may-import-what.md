---
title: One table says what may import what
date: 2026-12-28
status: accepted
deciders: ["@justinmerrell"]
---

# 0005 — One table says what may import what

## Context

[The architecture](../engineering/architecture.md) has six layers. No import broke them, but only part of them was
enforced, and in two places: depguard's deny-lists in `.golangci.yml` and the tests in `internal/policy`. The two lists
had come to differ by nine packages, and one entry named a package that was gone. Nothing stopped `errors` from
importing `client`.

`cmd/musher` held every command in one package, and was to be split. Five rules about commands were tied to that path.
Code that moved out of it would have left them without anything failing.

## Decision

1. **One table, in `internal/policy/layers_test.go`, gives every package a layer and every layer what it may import.**
   What it does not allow is refused. An import between two packages of one layer is listed one by one.
2. **The table is exact.** A package it does not name fails, and so does an entry that nothing uses.
3. **A rule about commands applies to the Commands layer**, not to a path. A rule that finds nothing to check fails.
4. **Only the Commands layer imports cobra**, so a command cannot be written where those rules do not look.
5. **depguard keeps only other people's packages behind one door**, such as BuildKit behind `internal/build`.
6. **The commands have packages of their own**, one for a noun or a few small related ones, and none imports another. What they
   share is given to them, and is not looked up in a context.
7. **Only the program, `cmd/musher`, imports every noun.** It gives the root command in `internal/cli` its list of commands,
   and the home screen the builder. Another edition would be another list.

## Alternatives considered

- **depguard for all of it.** It answers sooner, in the editor. It sees direct imports only, cannot say that every package is
  covered, and its rules for paths once matched nothing for months while they read as enforcement.
- **Both.** That is what we had, and how the lists came to differ.
- **go-arch-lint or arch-go.** Either would do if we began with nothing. Here it is a second program and a second list, and the
  tests that follow a path through other packages would have to stay.

## Consequences

- An import that breaks a layer is found when the tests run, before a push, and no longer by the linter in an editor.
- The table changes with every new package. That is meant: it is where a reviewer sees that the architecture changes.
- A test file may import what it needs. The table is about what ships.

## Enforcement

`TestLayers` holds the code to the table, `TestLayersRefuse` proves that it can fail, and `TestLayersAreAsDocumented`
holds the diagram to it. `TestNounsAreApart` keeps a noun, the home screen and the root command from importing a noun.
`TestOnlyCommandsImportCobra` keeps commands where the rules about them look.
