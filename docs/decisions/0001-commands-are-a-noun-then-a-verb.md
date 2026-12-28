---
title: Commands are a noun, then a verb, from a closed vocabulary
date: 2026-12-24
status: proposed
deciders: ["@justinmerrell"]
---

# 0001 — Commands are a noun, then a verb, from a closed vocabulary

## Context

`musher` 0.5.0 has about 20 commands and no naming rule. `musher list`, `status` and `logs` silently mean deployments,
while `auth` and `config` put the noun first. The public API has 562 operations, and people should be able to do most of
them from the CLI. A name chosen now will be copied many times, and each one is hard to change once scripts use it.

A mechanical noun-verb rule already fits the API: it names all of its operations with seven collisions, and 91% need at
most two nouns. The trouble is the number of nouns, 109 at the root, and verbs that say one thing in several ways.

Cloudflare's CLI shows what happens without enforcement: its commands drifted between `info`, `get` and `describe`, and
Cloudflare set out to replace it.

## Decision

1. **A command is `musher <noun> [<noun>] <verb> [name]`.** Typing a noun lists everything you can do to it, which is
   how people find a command among hundreds.
2. **Nouns are singular**, as in the API's model and in `gh` and `docker`. One form means nobody has to remember which.
3. **`get` reads one thing.** It is the API's own word, and it pairs with `list`, which reads many.
4. **One positional argument**, the thing acted on. With two, people have to remember the order. Parents are flags.
5. **Root shortcuts are closed**: `deploy`, `status` and `logs`. The last two are exactly `deployment status` and
   `deployment logs`. Every further shortcut would claim a word for one noun, as `list` did.
6. **The words are a registry**, `contracts/cli/vocabulary.json`. A verb outside the standard eight needs a written
   reason. `contracts/cli/coverage.json` says what the CLI does about each API operation.
7. **A clean break.** `list` and `ls` become `deployment list`, and `config profile active` becomes `config profile get`,
   with no alias. The old names fail with exit code 64 and say what to type. The CLI is before 1.0, so this is the
   cheapest time.

[The command conventions](../engineering/command-conventions.md) hold the full rules.

## Alternatives considered

- **Verb-noun, as in kubectl** (`musher get deployments`). It suits a tool whose few verbs work alike on every resource.
  Ours differ: a deployment rolls back and a domain is verified. Help would also be a list of verbs, each with up to a
  hundred nouns under it.
- **`show` to read one thing, as in Azure.** It reads well, but the API and its MCP tools say `get`. A person who moves
  between them would have to translate.
- **Generate every command from the OpenAPI document.** It would cover everything at once. It would also give 109 root
  nouns, the API's inconsistent verbs and one command per request, where a person wants one per task: `deploy` calls more
  than 20 operations. We name commands by hand and use the document to prove that none is forgotten.
- **Keep the old names as aliases for a release.** Two names for one command have to be documented, tested and removed
  later. An error that names the new command does the same job.

## Consequences

- Scripts that run `musher list` or `musher ls` break. The release is marked breaking, and the product docs and agent
  skills that name them change with it.
- `musher deployment list` is longer to type than `musher list`.
- `musher --help` has new headings: Project, Run and This machine, and later Configure, Discover, Organization and
  Billing, close to the Console's own.
- A new word takes a line in a registry, and a reviewer sees it as one.
- Hidden runner commands are exempt: the host agent runs them, and their names are part of its contract.

## Enforcement

`cmd/musher/command_policy_test.go` holds the command tree to both files, and proves that it refuses a banned verb, a
plural noun, three nouns, two verbs, an alias and an unmapped operation. `task contracts:check` runs it in CI.
`scripts/cli_coverage.py` stops on an API operation that no rule covers.
