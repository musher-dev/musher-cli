# Musher CLI: notes for agents

@README.md

The line above is a Claude Code import. Another agent opens [README.md](README.md) itself. The README says what the CLI
does, and this file holds only what limits a change.

- How it is put together, and what may import what: [docs/engineering/architecture.md](docs/engineering/architecture.md).
- How a command is named and behaves: [docs/engineering/command-conventions.md](docs/engineering/command-conventions.md).
- Why it is this way: [docs/decisions/](docs/decisions/README.md).
- Every other page: [docs/README.md](docs/README.md).

## What this is

**IS**: a client. It works out what is meant here, sends it to the platform and shows what comes of it.
**IS NOT**: a control plane. Policy and the state of a deployment are the platform's alone. Never implement them again here.
**ALSO**: the keeper of a desk's local worklist. That state is this machine's and its rules are the specification's
(desk v2 §13), so it is no copy of a platform state machine.

## Platform (read this before changing `internal/client`)

The platform removed the bundle registry (ADR 0062). `/v1/bundles/*`, `/v1/namespaces/*/bundles/*` and the OCI proxy
answer 404. Do not bring the bundle, hub, cache or harness commands back: `task check:contracts` asserts they stay gone.

Domain model: **Organization → Environment → Blueprint (Components) → Deployment → Replicas**. There is no `Application`:
a Deployment *is* the app. A Release is one version a deployment ran, and exists only inside it.

- **Auth**: `Authorization: Bearer mush_{8}.{43}`, or a browser sign-in's access token. `GET /v1/organizations` says who
  is signed in. `/v1/publisher/me` and `/v1/runner/me` are gone. `/agent/v1/*` belongs to the host agent, not to us.
- **API keys are accepted on write routes**, as a signed-in session is.
- **Errors are RFC 9457** `application/problem+json`. The stable token is the last part of `type`.
- **Every image tag is accepted** (COMP-SRC-002). The CLI checks only the *grammar* of a reference and **warns** about
  floating tags (`latest`, `main`) and bare references. Never refuse one the platform accepts.
- **Deploy speaks the v2 documents.** `musher deploy --image` compiles its flags into a component and a blueprint
  (`internal/workflow/compile.go`), has the component validated before any write, and then converges by natural key: the
  slug of the component and blueprint, and the name of the deployment. An unchanged deploy writes nothing.
- **A `.musher/` project deploys the documents as written.** `internal/workflow/project.go` works on raw documents, never
  on the client's structs, which would drop a field they do not know. The component file named after the project keeps
  the project's slug, so an app deployed before projects is updated and not duplicated.
- **Nothing runs from a `musher.yaml` (`kind: App`).** Every command refuses one and names `musher init`, which converts it
  (`workflow.ConvertApp`). `convert_test.go` compares the result with `testdata/published`, recorded before that deploy was
  removed. Never regenerate those. The one difference is the readiness probe `compile.go` adds, because the platform
  refuses a public HTTP-family endpoint without one (`ERR_READINESS_REQUIRED`).
- **`musher init` only adds.** It writes `config.yaml` last, because that file makes the others a project, so an
  interrupted run can be repeated. It never replaces a file without `--force`, nor writes through a symbolic link.
- **An event stream takes a ticket**: mint one signed in, then stream with `?ticket=` and **no** Authorization header. A
  ticket works once and lasts 10 seconds, so every reconnect mints a new one. Heartbeats are bare `: ping` *comments*.
  These routes are not in the OpenAPI document, so they cannot be generated.
- **Every write carries an `Idempotency-Key`**, so the client retries writes as it does reads. A key made for each run
  cannot make a second run safe. That comes from natural keys: read before writing, accept a 409, and adopt the
  `componentId` or `blueprintId` that a `resource-conflict` names.
- **The client's types are written by hand.** `contract_test.go` holds them to a released platform-api. A new route joins
  `OPERATIONS` in `scripts/public_contract.py` and the table in that test.

## Builds (read this before changing `internal/build`)

`musher build` and `musher deploy` build **on this machine** and push to the person's own registry. The platform can build
a `git` source itself where that is switched on, and it refuses an `upload` source
(`GIT_SOURCE_UNSUPPORTED`, `UPLOAD_SOURCE_UNSUPPORTED`). Only runner mode builds for it.

- The recipe is `spec.workload.build` of a component, and `spec.images` of the project's config says where each image goes.
  The recipe is **never sent**: the platform gets `source.image: repo:tag@sha256:…` and no `build`.
- A recipe is **never guessed at build time** (COMP-BUILD-007). `musher init` detects one and *writes* it.
- Only `internal/build` may import BuildKit, pack, Docker or go-containerregistry. Drivers sit behind `core.Builder`, so a
  driver that builds elsewhere can replace them without changing the commands. Code that only describes a build, or is
  given a builder, imports `internal/build/core`: importing `internal/build` links the whole engine.
- The default platform is `linux/amd64`, which the compute hosts are.
- The digest deployed is the pushed **manifest** digest, never an image ID.
- From a clean checkout an image's times are the commit's (`Request.SourceDate`, `SOURCE_DATE_EPOCH` first), so that a
  rebuild keeps its digest. Put nothing in an image that varies between two builds.
- Pelorus exclusion **X-19** and bet B-08 are in tension with local builds. Keep recipes true to the specification, so
  that building on the platform stays possible.

## Runner mode (read this before changing `internal/runner`)

[docs/engineering/runner-mode.md](docs/engineering/runner-mode.md) is the reference. The host agent and the platform
depend on its environment, exit codes and documents.

- **One credential and one API**: the run attempt token (`MUSHER_API_KEY`, `mush_run_…`) and `/runner/v1`, through the
  client generated from the vendored `runner.json` (`task generate:runner-client`; `task check:runner-client` fails on
  drift). `internal/runner` must never reach `client`, `auth`, `config`, `update` or `workflow`.
- **A 401 or 404 fences**: stop and report nothing. **Never work past `deadlineAt`** or the token's expiry.
- Use the generated `...JSONBody` union types with the `WithBody` calls for `:reportFetch` and `:reportResult`. The
  generated `...JSONRequestBody` aliases marshal to `{}`.
- Builds go through `internal/build/guest`, never `internal/build`, which also links pack.
- Buildpacks run on BuildKit (`internal/build/cnb`) in OCI layout mode, and the runner pushes the layout. No registry
  credential is ever inside the build, and no cache crosses builds.

## Local worklist (read this before changing `internal/deskwork`)

[docs/engineering/desk-work.md](docs/engineering/desk-work.md) is the reference.

- **Every rule is in `deskwork.Service`.** Tools and commands call it and add none. It passes the specification's cases in the
  vendored specifications pack: change the specification first, then move the pin.
- **People read and agents write.** Never add a command that edits a worklist.
- **No network and no sign-in**, not even through another package. `musher desk work sync` is a program of its own
  ([decision 0006](docs/decisions/0006-the-worklist-is-local-first-and-a-separate-program-syncs-it.md)).
- **Under `musher mcp`, stdout is the protocol.** Nothing else may write to it.
- **Never edit a shipped migration** in `sqlitestore/schema.go`. Append one, also when only the item's JSON gains a field.
- **`internal/worksync` sends the list, and changes it only through `Service.Settle`.** It never replaces another writer
  without its number, never sends a refused item again by itself, and says it when a text is not sent as it is.
- An item's text may come from a stranger. A view prints it through `oneLine` or `paragraph`, and a tool's answer carries
  the data notice.

## Agents (read this before changing `internal/agenthealth`, `internal/harness` or signing in)

- **The reporter reads and never acts**, and sends only versions, times, counts and fixed words
  ([decision 0003](docs/decisions/0003-the-cli-reports-how-an-agent-is-and-never-acts-on-it.md)).
- **`agent link` and `agent run` send the agent's spec**, whole, and only as the agent. Say so before the first time, and
  never print what Musher answers about it: the file may hold a secret (decision 0003, "The spec").
- **`musher deploy` in an agent's folder sends it as a person**, and then it is in force
  ([decision 0010](docs/decisions/0010-deploying-an-agents-folder-puts-its-spec-in-force.md)). Who may is Musher's to say.
- **Supervisors depend on it.** Do not change exit codes 2, 14 and 16, how many lines it says on stderr, that it ends
  within 10 seconds of SIGTERM, or that `--help` works for `agent report` and `agent link`. `desk work sync` keeps the same.
- **`agent run` plans first.** `internal/briefing` and `internal/harness` stay pure, a document's text never reaches a shell
  or chooses a flag, and an agent that cannot be told its charter is not started
  ([decision 0008](docs/decisions/0008-one-command-starts-an-agent-from-its-spec.md), and
  [how it is built](docs/engineering/agent-run.md)). A change to what an agent is told
  shows in the saved plans: `go test ./internal/harness -update-golden`.
- **An agent's desk comes from Musher, or from `--desk`**, and is known before anything is written. Its text is a stranger's:
  `Desk.Problem` holds it to the rules of a file, and no part of it is printed as it is. Read it with
  `list_own_desk_staffings` and `read_held_desk`: an agent may lack the permission that `get_desk` needs.
- **Codex can drop a briefing and say nothing.** An agent on it starts only when Codex says that it would tell the briefing
  (`checkTold`). Before raising the version it was tried with, try resuming, a project's `.codex/config.toml` and a missing
  profile again.
- **So can OpenClaw**, and it reads the briefing again for each conversation. The file keeps its name and path in every run,
  and OpenClaw is asked one thing at a time. Before raising a version it was tried with, try a new conversation, one from
  before a restart, a scheduled job, a subagent and a charter longer than its limits again.
- **Hermes drops the briefing when its `.env` names `HERMES_EPHEMERAL_SYSTEM_PROMPT`**, and its HTTP API never tells it. So
  `readHermes` looks for that name, and the chat bridge sends the briefing with every message or refuses the message. Before
  raising the version it was tried with, try `--continue`, the `.env` of a profile, `/etc/hermes` and the HTTP API again.
- **The terminal is the harness's while `agent run` has it running.** Say nothing on stderr meanwhile: it goes to the log,
  or waits until the harness ends. Do not pass Ctrl-C on, because the terminal gives it to both. Musher being away never
  keeps an agent from starting. A change to `service.Attend` needs `go test ./test/script -run TestAgentRun`, which uses a
  real terminal.
- **`auth login --agent` signs an agent in as itself.** Never send its name to an API that does not advertise it, nor keep
  a sign-in that turned out to act as a person. Either would leave the agent working under somebody else's name.
- Access tokens last 10 minutes, so a request takes a `client.Bearer`, which renews them under a file lock.

## The chat bridge (read this before changing `internal/chatbridge`)

- **It has one API and one key**, and reaches neither the public API nor a sign-in ([how it works](docs/engineering/chat-bridge.md)).
- **Never log a text of a conversation, the key, or a body.** A line has an event's number and type at most.
- **The contract decides what is sent**: `contracts/vendor/platform-api/chat-bridge.json`. One field that does not fit loses
  events, so a new one goes through `wire.Conform`.
- **Images depend on it.** Do not change exit codes 0 and 4, or that it ends within 10 seconds of SIGTERM.

## Code patterns

- **Naming**: `musher <noun> [<noun>] <verb>`, words from `contracts/cli/vocabulary.json`, no aliases, and the API
  operations named. Use the constructors in `internal/cli/kit`. `command_policy_test.go` enforces it.
- **Lifecycle**: a command that keeps running, reads no config or looks for no update declares it
  (`internal/cli/meta/lifecycle.go`). Never test a command's path in the root's hooks.
- **stdout is the answer, stderr is the story.** Print through `output.FromContext(cmd.Context())`. With `--json`, stderr
  has nothing but the error object, so `out.Info` is silent. A command that must talk to somebody uses `out.ForPerson()`.
- **Errors**: use `CLIError` from `internal/errors`, and wrap with `clierrors.Errorf("context: %w", err)`. `fmt.Errorf` is
  banned. The [exit codes](docs/engineering/command-conventions.md#exit-codes) never change meaning, and 7 is never reused.
- **401 is not 403.** A credential that signs in but lacks a permission is valid. Calling it bad sends people to replace a
  key that works.
- **Overrides, not environment changes.** `--api-url`, `--api-key`, `--profile` and `--org` go through `config.Overrides`.
  The API key stays outside the settings, so `Config.Set` can never write it to disk.
- **A config file keeps its meaning.** `internal/config/testdata/samples.json` has what each kind of file is read as. Add
  samples, and never change an answer: that breaks files customers have. After a change to the reader, run the comparison
  with viper in `test/viper`, which CI does not.
- **Secrets never come from a flag's value.** `internal/cli/kit/value.go` reads them.
- **Retired config keys are reported**, never ignored (`config.RetiredKeyReason`).
- **The interactive UI** declares narrow interfaces, which `internal/cli/home` adapts. Never store a `context.Context` in a
  struct. It does not import `workflow`, so the build engine stays out of its tests.
- **Two editions.** A new root command joins `newSlimProgram` or `slimLacks` in `cmd/musher/slim.go`. A text of a slim command
  that names one it lacks goes through `buildinfo.ByEdition`
  ([decision 0007](docs/decisions/0007-a-slim-edition-for-images-in-which-agents-work.md)).
- **A new package** gets a layer in `internal/policy/layers_test.go`, or the build fails. Widening that table is an
  architecture change: say why in the pull request.

## Development

```bash
task check              # Everything CI checks
task check:test         # Tests only
task check:policy       # The architecture's rules
task contracts:generate # Rewrite commands.json after changing a command or flag
task contracts:check    # Hold the commands to that list and to the naming standard
task fmt                # Format
```

golangci-lint, shellcheck, shfmt and actionlint are pinned in `.config/mise/config.toml`, for this machine and for CI. Run
golangci-lint with the Go version that `go.mod` pins, because a newer one breaks its type check. Tests that need Docker are
behind a tag: `go test -tags integration ./internal/build/... ./internal/runner`.
