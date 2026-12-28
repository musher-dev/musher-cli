# Musher CLI

## What This Is

Musher is the **deployment CLI** for the Musher platform — it authenticates,
builds images from a repository (BuildKit or Cloud Native Buildpacks), deploys
container images, and observes running deployments. Bare `musher` in a terminal
opens an interactive TUI over the same use cases.

**IS**: Intent delivery and observability. It resolves local context, submits
deployment intent, and streams progress back.
**IS NOT**: A control plane. Server-side policy and the deployment state machine
are the sole authority. The CLI never re-implements them.
**ALSO**: The keeper of a desk's local worklist (`musher mcp serve`, `musher work`).
That state is this machine's and its rules are the specification's (desk v2 §13),
so it is no copy of a platform state machine. See docs/decisions/0002.

## Platform Context (read this before changing the client)

The platform removed the bundle registry end-to-end in ADR 0062. `/v1/bundles/*`,
`/v1/namespaces/*/bundles/*`, and the OCI distribution proxy are **gone (404)**.
The bundle, hub, cache, and harness surfaces were removed from this CLI to match.
Do not reintroduce them; `task check:contracts` asserts they stay gone.

Domain model: **Organization → Environment → Blueprint (Components) → Deployment
→ Replicas**. There is no `Application` and no `Release`; a Deployment *is* the
app.

Key API facts that constrain the design:

- **Auth**: `Authorization: Bearer mush_{8}.{43}`. The identity endpoint is
  `GET /v1/organizations` — `/v1/publisher/me` and `/v1/runner/me` are removed.
  `/agent/v1/*` requires the AGENT audience and belongs to the host-agent, not us.
- **API keys are accepted on write routes.** Deployment, component and
  blueprint writes take `Authorization: Bearer mush_…` as well as a session.
- **Errors are RFC 9457** `application/problem+json`. The stable machine token is
  the trailing slug of `type`.
- **Every image tag is accepted.** Component v2 COMP-SRC-002 removed the
  server's floating-tag denylist. The CLI checks reference *grammar* only and
  merely **warns** about floating tags (`latest, main, …`) and bare refs; never
  refuse a ref the platform accepts. Deploying a digest is still recommended.
- **Deploy speaks the v2 documents.** `musher deploy --image` compiles its flags
  into a component v2 and a blueprint v2 document (`internal/workflow/compile.go`),
  validates the component remotely (`components:validate`, scope PUBLICATION)
  before any write, then converges by natural key: slug for the component and
  blueprint (`/versions/{rev}:publish`), deployment name for
  `:deployBlueprint` / `:update`. An unchanged deploy writes nothing.
- **A `.musher/` project deploys the documents as written.**
  `internal/workflow/project.go` works on raw documents, never on the client's
  structs, which would drop a field they do not know. The component file named
  after the project keeps the project's slug, so that an app deployed before
  projects is updated and not duplicated.
- **Nothing runs from a musher.yaml (`kind: App`).** Every command refuses one and
  names `musher init`, which converts it (`workflow.ConvertApp`). `convert_test.go`
  compares the result with `testdata/published`: what deploying each file
  published, recorded before that deploy was removed. Never regenerate those. The
  one difference is the readiness probe that `compile.go` now adds: the platform
  refuses a public HTTP-family endpoint without one (`ERR_READINESS_REQUIRED`).
- **`musher init` only adds.** It writes `config.yaml` last, because that file is
  what makes the others a project, so an interrupted run can be repeated. It
  never replaces a file without `--force`, nor writes through a symbolic link
  (`project.Write`).
- **SSE is a two-step ticket flow**: mint (authenticated), then stream with
  `?ticket=` and **no** Authorization header. Tickets are single-use with a
  10-second TTL, so every reconnect must re-mint. Heartbeats are bare `: ping`
  *comment* frames every 15s. These routes are `include_in_schema=False`, so they
  cannot be code-generated.
- **Every write carries an `Idempotency-Key`**, so the client retries writes as it
  does reads. Deploy does not rely on it to be run again:
  a key minted per invocation cannot make a re-run idempotent. Idempotency
  comes from natural keys (read-before-write, 409-tolerance, adopting the
  `componentId`/`blueprintId` a `resource-conflict` names).

## Builds (read this before changing `internal/build`)

The platform cannot build from source yet. Component v2 specifies
`workload.source.{git,upload}` + `workload.build`, but platform-api refuses both
at admission (`GIT_SOURCE_UNSUPPORTED` / `UPLOAD_SOURCE_UNSUPPORTED`), and there
is no upload API, build worker, or Musher registry (Pelorus `SourceBuild` /
`ImageBuild` / `ImageRegistry` are `TO_BE`). So the CLI builds **locally**:

- The recipe lives in a project's component documents (`spec.workload.build`), and
  `spec.images` of its config says where each image is pushed. It is consumed
  locally and **never sent**: the server gets `source.image: repo:tag@sha256:…`
  with no `build` (v2 forbids `build` beside `image`).
- A recipe is **never inferred at build time** (COMP-BUILD-007). `musher init`
  detects and *writes* one (allowed by specifications ADR 0040 §7).
- `internal/build` is the only package allowed to import moby/buildkit,
  buildpacks/pack, docker, and go-containerregistry (depguard
  `build_engine_isolation`). Drivers sit behind `core.Builder`, so a future
  server-side driver (upload → ImageBuild) can replace them without UX changes.
- Default platform `linux/amd64`: compute hosts are x86_64.
- The digest deployed is the pushed **manifest** digest, never an image ID.
- From a clean checkout, an image's times are the commit's (`Request.SourceDate`,
  `SOURCE_DATE_EPOCH` first), so that a rebuild keeps its digest and a second
  deploy writes nothing. Put nothing in an image that varies between two builds.
- Pelorus exclusion **X-19** (no deploy client for a team's own code until the
  CLI's deploy/build-runner/preview roles are designed together) and bet B-08
  (Musher-side builds in Firecracker guests) are in tension with local builds.
  This path is the interim image-source route; keep recipes spec-conformant so
  the remote path stays open.

## Runner Mode (read this before changing `internal/runner`)

`musher runner {fetch-source,build,self-test}` is the CLI inside an isolation
guest, run by the host agent for one attempt of a platform-owned run (hidden
from help). docs/runner-mode.md is the reference: its environment, exit codes
20-23, failure classification and the self-test document
(`contracts/runner/self-test.schema.json`).

- **Only the run attempt token** (`MUSHER_API_KEY`, `mush_run_…`) and **only
  `/runner/v1`**, through the client generated from the vendored
  `contracts/vendor/platform-api/contracts/openapi/runner.json`
  (`task generate:runner-client`; `task check:runner-client` fails on drift).
  The root command skips config loading and the update agent for the runner
  tree. `internal/runner` must never reach `internal/client`, `auth`,
  `config`, `update` or `workflow` (depguard `runner_mode_isolation` and
  `internal/policy` TestRunnerModeReachesNoV1Client).
- **401/404 fences**: stop, report nothing. **Never past `deadlineAt`** or the
  token's expiry.
- Use the generated `...JSONBody` union types with the `WithBody` calls for
  `:reportFetch`/`:reportResult`: the generated `...JSONRequestBody` aliases
  marshal to `{}`.
- Buildpacks run the CNB lifecycle on BuildKit (`internal/build/cnb`) in OCI
  layout mode; the runner pushes the layout. No registry credential is ever
  inside the build. No cross-build cache in v1.

## Local Worklist (read this before changing `internal/deskwork`)

docs/desk-work.md is the reference.

- **Every rule is in `deskwork.Service`.** Tools and commands call it and add none.
  It passes the specification's cases in `internal/deskwork/testdata`: change the
  specification first, then copy them again.
- **People read and agents write.** Never add a command that edits a worklist.
- **No network and no sign-in**, not even through another package (depguard
  `worklist_isolation`, `internal/policy` TestWorklistReachesNoNetwork).
- **Under `musher mcp`, stdout is the protocol.** Nothing else may write to it.
- **Never edit a shipped migration** in `sqlitestore/schema.go`; append one, also
  when only the item's JSON gains a field.
- Text of an item may come from a stranger. A view prints it through `oneLine` or
  `paragraph`, and a tool's answer carries the data notice.

## Directory Overview

### CLI Entry — `cmd/musher/`

- `main.go` — Entry point, version injection, error handling
- `root.go` — Root command, persistent flags, command registration
- `bootstrap.go` — Runtime configuration (logging, output modes)
- `errors.go` — CLI error rendering and health probes
- `command.go`, `confirm.go` — The constructors every resource command is made
  with: `newListCmd`, `newGetCmd`, `newActionCmd`, `newRunCmd`
- `helpers.go` — Shared helpers (API client construction, credential resolution)
- `auth.go`, `auth_login.go`, `auth_logout.go`, `auth_status.go`, `auth_agent.go`
- `agent.go`, `agent_link.go` — the reporter beside an agent, and `link`, which checks its
  spec and signs it in first. See docs/decisions/0003
- `config.go`, `config_get.go`, `config_list.go`, `config_set.go`, `config_profile.go`
- `doctor.go`, `update.go`, `version.go`, `completion.go`
- `init.go`, `build.go` — recipe detection/writing and local builds
- `deploy.go`, `deploy_app.go` (`--listing` and `--blueprint`), `deploy_report.go` —
  deploy. `parameter.go` has the `--param` and `--param-file` that `deployment update`
  takes too
- `listing.go`, `library.go` — the catalog, and an organization's blueprints and
  components, which share one implementation. The use cases are in
  `internal/platform/catalog.go`, `library.go` and `parameter.go`
- `deployment.go`, `list.go`, `status.go`, `logs.go` — `musher deployment`; root `status` and `logs` are the same commands
- `deployment_operate.go`, `deployment_update.go`, `deployment_read.go`,
  `deployment_credential.go`, `replica.go` — operate what runs. The use cases are in
  `internal/platform/operate.go`, and `rollout.go` there decides when a change is done
- `environment.go`, `variable.go`, `endpoint.go`, `custom_domain.go`, `volume.go`
  (volumes and shared volumes), `registry_credential.go` — what deployments are
  configured with. `value.go` reads a value or a password: a secret never comes from
  a flag. `configure_test.go` has the test helpers they share
- `desk.go`, `desk_work.go` — staff a desk and record its work. The caller is the
  one who staffs it, so no command names an agent. The use cases are in
  `internal/platform/desk.go`, and in `worklist.go` for its work: the flags and
  `--json` of `desk work` are older than the worklist, and that file maps them
- `work.go`, `work_view.go` — `musher work`, the local worklist as people see it.
  `mcp.go` — `musher mcp serve`, how agents change it
- `root_tui.go`, `tui_adapters.go` — TUI launch decision and service adapters

### Internal Packages — `internal/`

#### Platform/Core (must not import output/prompt)

- `auth/` — Credential storage (keyring + file fallback), profile-scoped
- `buildinfo/` — Build metadata
- `build/` — Local image builds: `core` (types, `Builder`), `buildkit`,
  `buildpacks`, `daemon`, `detect`, `registry`; doctor checks. `cnb` runs the
  buildpacks lifecycle on a standalone BuildKit (runner mode); `guest.go` is
  the runner's engine entry point
- `client/` — HTTP client for the Musher API. Its types are written by hand;
  `contract_test.go` holds them to the schemas of a released platform-api, in
  `testdata/public-contract.json`. A new route joins `OPERATIONS` in
  `scripts/public_contract.py` and the table in that test
- `deployspec/` — reads the retired `musher.yaml` for `init`; image reference checks
- `config/` — Viper-based configuration, profiles, overrides
- `env/` — Centralized environment-variable access (single source of truth)
- `deskwork/` — A desk's local worklist: its types, actions and the one `Service`
  with every rule. `sqlitestore` keeps it, and is the only importer of SQLite
- `mcpserver/` — The worklist's MCP tools, by role. The only importer of the MCP SDK
- `markdown/` — What a Markdown text uses: images, HTML, links
- `errors/` — CLIError with exit codes and hints
- `observability/` — Structured logging + telemetry
- `paths/` — XDG-style path resolution
- `safeio/` — Safe file I/O wrappers
- `terminal/` — TTY detection and capabilities
- `update/` — Self-update from GitHub Releases
- `validate/` — Input validation utilities
- `runner/` — Runner mode (inside an isolation guest): fetch-source, build,
  self-test; `runner/api` is generated from the vendored runner.json
- `platform/` — Use cases of the platform's resources, one file each: lookup,
  paging, defaults, waiting, what an API failure means. Commands and the TUI
  call the same methods; it prints nothing and knows no flags
- `workflow/` — Transport-agnostic use cases: `Deploy` (compile → validate →
  converge → watch), `Build`, scaffolding for `init`, a project's documents

#### Presentation

- `output/` — CLI output (colors, spinners, TTY detection)
- `prompt/` — Interactive prompts
- `doctor/` — Diagnostic framework (output-agnostic)
- `tui/` — Bubbletea UI: home, deployments, logs, init, build, deploy screens.
  Screens declare narrow service interfaces (adapted in `cmd/musher`); never
  store a `context.Context` in a struct (containedctx). Does not import
  `workflow`, so the build engine stays out of TUI tests.

## Stable Code Patterns

**Commands follow the naming standard** — `musher <noun> [<noun>] <verb>`, words
from `contracts/cli/vocabulary.json`, no aliases, and `calls(...)` naming the API
operations. Read docs/command-conventions.md before adding or renaming one;
`command_policy_test.go` enforces it.

**Output via context** — user-facing output goes through
`output.FromContext(cmd.Context())`.

**stdout is the answer, stderr is the story.** stdout carries only the requested
data (so `--json | jq` works); every diagnostic, spinner, and progress line goes
to stderr.

**With `--json`, stderr has nothing but the error object**, so `out.Info` and the
like are silent. A command that must talk to somebody uses `out.ForPerson()`.

**Error handling** — use `CLIError` from `internal/errors`. Wrap lower-level
errors with `clierrors.Errorf("context: %w", err)` — `fmt.Errorf` is banned by
forbidigo.

**Distinguish 401 from 403.** A credential that authenticates but lacks a
permission is valid; reporting it as a bad key sends users to rotate a working
credential.

**Config overrides, not env mutation.** `--api-url`/`--api-key`/`--profile`/`--org` flow
through `config.Overrides` into `config.LoadWithOverrides`. The API key is held
outside viper so `Config.Set` can never persist it to disk.

**Architecture boundaries** — enforced by depguard *and* `internal/policy`. Every
new `internal/` package must be added to the classification maps in
`internal/policy/policy_test.go` or the build fails. `cmd/musher` must not import
`net/http`.

**Retired config keys** are reported, never silently ignored — see
`config.RetiredKeyReason`.

## Development

```bash
task check          # All quality checks (fmt + lint + vuln + test)
task build          # Build musher binary
task dev:install    # Build with version metadata and install to GOBIN
task check:test     # Run tests only
task check:contracts # Assert the command tree (incl. that bundle/hub stay gone)
task contracts:generate # Rewrite contracts/cli/commands.json after changing a command or flag
task contracts:check # Hold the commands to that list and to the naming standard
task fmt            # Format code
```

golangci-lint must run with the pinned go1.27.5 toolchain (a newer local Go
breaks its typecheck). Docker-backed build tests are behind
`-tags integration` (`go test -tags integration ./internal/build/...`).

## Quick Reference

- **Binary**: `musher`
- **Config dir**: `~/.config/musher/` (XDG)
- **Credentials**: OS Keyring (`musher/{hostname}`, user `api-key[@profile]`),
  falls back to `~/.local/share/musher/credentials/{hostID}[/{profile}]/api-key`
- **Logs**: `~/.local/state/musher/logs/musher.log`
- **API endpoint**: `api.url` config key or `MUSHER_API_URL`
- **Auth**: `MUSHER_API_KEY` env var or `musher auth login`
  (browser sign-in in `internal/oauth`; access tokens last 10 minutes, so
  requests take a `client.Bearer` that renews them under a file lock).
  `--agent` signs an agent in as itself. Never send its name to an API that does not
  advertise it, nor keep a sign-in that turned out to act as a person: either would
  leave the agent working under someone else's name
- **Exit codes**: 0 ok, 1 general, 2 auth, 3 network, 4 config, 5 timeout,
  6 execution, 8 deploy failed, 9 permission, 10 conflict, 11 invalid spec,
  12 entitlement, 13 rate limited, 14 not found, 15 confirmation needed,
  64 usage. 7 is retired and must never be reassigned. Runner mode adds 20 failure reported, 21 fenced, 22 deadline, 23 unreported
  (self-test exits 0 whenever it wrote its results).
