<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://musher.dev/brand-kit/musher-lockup-horizontal-silver.svg" />
    <source media="(prefers-color-scheme: light)" srcset="https://musher.dev/brand-kit/musher-lockup-horizontal-obsidian.svg" />
    <img alt="Musher CLI" src="https://musher.dev/brand-kit/musher-lockup-horizontal-obsidian.svg" height="80" />
  </picture>
  <h3>Deploy containers to the Musher platform.</h3>

  <a href="https://github.com/musher-dev/musher-cli/actions/workflows/validate.yml"><img src="https://github.com/musher-dev/musher-cli/actions/workflows/validate.yml/badge.svg?branch=main" alt="Validate" /></a>
  <a href="https://github.com/musher-dev/musher-cli/releases"><img src="https://img.shields.io/github/v/release/musher-dev/musher-cli" alt="Release" /></a>
  <a href="https://go.dev/"><img src="https://img.shields.io/github/go-mod/go-version/musher-dev/musher-cli" alt="Go" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/github/license/musher-dev/musher-cli" alt="License" /></a>

  <p>
    <a href="https://docs.musher.dev">Documentation</a> ·
    <a href="https://discord.gg/SaVMzMgX2c">Discord</a>
  </p>
</div>

Musher is the CLI for [musher.dev](https://musher.dev). Use it to authenticate against the Musher platform and deploy containerized applications.

## Install

**macOS / Linux (or WSL):**

```bash
curl -fsSL https://get.musher.dev | sh
```

**Windows (PowerShell):**

```powershell
irm https://get.musher.dev/install.ps1 | iex
```

**From source** (requires Go 1.27.5+):

```bash
go install github.com/musher-dev/musher-cli/cmd/musher@latest
```

### Upgrading

Check the installed version with `musher version`, and upgrade with `musher update` (or re-run the install
command above). Use 0.4.1 or later: from platform-api 32.0.0, a deployment's status is derived from its replicas,
and an older CLI can wait for its 15-minute timeout on a deploy that has failed, or report success when only part
of it is serving.

## What You'll Need

- **Musher CLI** — installed above.
- **A Musher account** — sign up in the [console](https://console.musher.dev). For CI, create an API key there under **Settings › API keys**.

## Quick Start

Authenticate and check your identity:

```bash
musher auth login
musher auth status
```

Verify your setup:

```bash
musher doctor
```

Build your repository and deploy it:

```bash
musher init      # write .musher/, with an explicit build recipe
musher deploy    # build, push, and deploy by digest; prints the URL
```

Run `musher` with no arguments in a terminal to open the interactive UI:
deployments, live logs, and guided init, build, and deploy screens.

## Building from Source Code

`musher build` and `musher deploy` build images on your machine and push them
to **your own registry** (GHCR, Docker Hub, …); the platform then deploys the
image pinned by digest.

- **Dockerfile** recipes build with BuildKit — Docker Engine's built-in BuildKit,
  or a standalone `buildkitd` via `build.buildkit_host` / `MUSHER_BUILDKIT_HOST`.
- **Buildpacks** recipes build with Cloud Native Buildpacks (default builder:
  Paketo `builder-jammy-base`, pinned by digest when `musher init` writes it).
  They need a Docker daemon.
- Images default to `linux/amd64`, the platform's host architecture, so builds
  on Apple Silicon still run. Override with `--platform`.
- Push credentials come from your Docker config (`docker login <registry>`).
  For a **private** image, store a pull credential for its registry with
  `musher registry-credential create <registry> --username <account>`;
  `musher deploy` warns when one is missing.

The recipe is the `build` of a component in [`.musher/`](#a-project-in-musher). It
is used locally and never sent to the platform:

```yaml
# .musher/components/web.yaml
specVersion: v2
kind: COMPONENT
metadata:
  revision: 1
  description: Serves the web app.
spec:
  type: SERVICE
  workload:
    build:
      dockerfile: Dockerfile          # or: buildpacks: {builderImage: …}
      arguments: {NODE_ENV: production}
      secrets: {NPM_TOKEN: {input: npmToken}}   # RUN --mount=type=secret,id=NPM_TOKEN
    endpoints:
      http: {protocol: HTTP, targetPort: 8080}
    health:
      readiness: {tcp: {endpoint: http}}
  contract:
    inputs:
      npmToken: {description: Reads the npm registry., schema: {type: string}, sensitive: true}
```

Building a clean git checkout twice on the same machine gives the same digest,
so a second deploy of an unchanged commit publishes nothing. The image takes the
time of the commit in place of the current one. `SOURCE_DATE_EPOCH`, when it is
set, wins over both. The digest still changes:

- with uncommitted changes, or outside git: each build takes the current time;
- with each commit, because the image is labelled with it;
- when a base image tag has moved, or a step the machine has not cached has
  another result, as `apt-get install` can;
- when `.git` is copied into the image, which `.dockerignore` prevents.

A build never guesses a recipe: `musher init` detects one and writes it down,
so what you review is what builds.

### A project in `.musher/`

An app is a project: the component and blueprint documents that the platform
stores, kept beside the source. The formats are in the
[specifications](https://specifications.musher.dev).

```text
.musher/
  config.yaml              # the project's name, and where to push each image
  blueprint.yaml           # what runs, how large, and who can reach it
  components/web.yaml      # one file for each workload
```

`musher init` writes what is missing of it, and reports each file as `found` or
`created`:

- The recipe comes from the directory: its Dockerfile, or buildpacks without one.
  With several Dockerfiles, pass `--dockerfile`, or choose on a terminal.
- The project is named after the directory, or `--name`. A name that makes no
  valid slug is asked for, and refused without a terminal.
- `--repository` says where the image goes. It can be left out: `build` and
  `deploy` then ask for it on a terminal, and say what to add to `config.yaml`.
- With nothing to build yet, only `config.yaml` is written. Run it again once there
  is an app, or pass `--dockerfile` or `--buildpacks`.
- The app gets the compute profile `musher deploy` would pick: your `deploy.size`
  setting, or else the one Musher recommends, which takes no login to ask for.
- What `init` cannot know is left out and listed, such as the compute profile when
  you are offline or the command of a `JOB`. `musher validate` reports it
  ([what that means](docs/validate.md#a-project-that-is-not-finished)).
- `--bare` writes only `config.yaml`, for a repository of blueprints and listings.
- `--dry-run` prints the files. `--force` replaces the files `init` writes, and no
  others.

`musher build`, `musher deploy`, `musher status` and `musher logs` find the
project as `musher validate` does: the nearest `.musher/`, looking no further up
than the root of the git repository.

`musher deploy` checks the documents, and refuses an invalid project with the
lines `musher validate` prints and exit code 11, unless it is only
[not finished](docs/validate.md#a-project-that-is-not-finished). Then, for each component with a
`build` and no `source`, it builds the image from the directory that holds
`.musher/`, pushes it, and publishes the component with that digest in place of
the recipe. Last come the blueprint and the deployment.

- **Where an image goes**: `--repository`, else `spec.images` of `config.yaml`,
  else the `build.repository` setting. `--repository` needs a project that builds
  one image.
- **Names**: the component file named after the project is published under the
  project's name, and any other as `<project>-<file>`. An app deployed under
  the project's name is updated in place.
- **Revisions**: the platform numbers them. Deploying an unchanged image and
  unchanged documents publishes nothing; an image built again is unchanged only
  [from the same commit](#building-from-source-code). A `revision` in a file is not used.
- **Values**: `--env KEY=VALUE` sets the input that feeds a variable. When a
  blueprint parameter supplies that input, the value goes to the deployment and
  never into a document. `--env` and `--size` need a project with one component.
  A required parameter with no value is refused by name before anything is built.
- **Build secrets**: each is read from the environment variable named as its ID.
  It is used on this machine and not published.
- `--replicas` and `--environment` stay flags, because the documents do not hold
  them. `--port` and `--kind` are refused, because the documents do.

### Moving from `musher.yaml`

`deploy`, `build`, `status` and `logs` refuse a `musher.yaml` (`kind: App`). Run
`musher init` beside it. It writes the project with the same documents under the
same names, so the next `musher deploy` updates the app you have, and lists what
the documents cannot hold:

| In `musher.yaml` | Now |
|---|---|
| `spec.environment`, `spec.replicas` | `musher deploy --environment`, `--replicas` |
| `build.secrets` from a file, or from a variable of another name | `musher build --secret`, or a variable named as the secret's ID for `deploy` |
| `build.repository` | `spec.images` of `config.yaml` |
| comments | copy them by hand |

One thing is added. The platform refuses a public HTTP, HTTPS, WebSocket or gRPC
endpoint whose component has no readiness probe, and a `musher.yaml` could not
state one. So the component gets a probe that waits for the port to accept
connections (`health.readiness.tcp`), and the first deploy publishes one new
revision. Change it if your app has a better check, such as an HTTP path.

The file stays where it is. Check the new ones with `musher validate`, then delete
it. `--file` is gone from `build` and `deploy`: run them in the project's directory.

## Status

The Musher platform moved from a bundle registry to a deployment product. This
CLI is being rebuilt to match. The bundle and hub commands have been removed:
their backend endpoints were deleted (platform ADR 0062) and returned `404`.

The CLI covers building (`init`, `validate`, `build`), deploying (`deploy`,
`deployment list`, `status`, `logs`), authentication, configuration, and diagnostics.

## Core Concepts

- **Organization** — The billing and access-control boundary. An API key is bound
  to exactly one.
- **Environment** — An isolated execution context (for example `staging`,
  `production`) within an organization.
- **Deployment** — The deployable unit, and the app itself. It is created from a
  blueprint and runs a pinned container image.
- **Replica** — One running instance of a deployment. You scale deployments, not
  replicas.

## Commands

Commands are a noun and then a verb, such as `musher deployment list`. The
[command conventions](docs/command-conventions.md) say how they are named and how to
add one.

### Project

| Command | Description |
|---------|-------------|
| `musher init [dir]` | Write what a project's `.musher/` lacks, or convert a `musher.yaml` |
| `musher validate [path...]` | Check a project's `.musher/` documents without a network ([reference](docs/validate.md)) |
| `musher build [dir]` | Build and push the project's images; stdout is each pushed `repo:tag@sha256:…` |
| `musher deploy [name]` | Build what the project builds, and deploy it; `--image …` deploys an image that exists, `--listing …` an app from the catalog, and `--blueprint …` one of your own blueprints |

### Run

`[name]` defaults to the deployment of the project here. A command that rolls something out waits until it is done;
`--no-wait` returns at once, and `--timeout` says how long to wait.

| Command | Description |
|---------|-------------|
| `musher deployment list` | List deployments, `--limit` at a time or `--all`, and of one `--environment` |
| `musher deployment get [name]` | Show what a deployment is, where it runs, its address and its idle stop |
| `musher deployment status [name]` | Show the state of a deployment. `musher status` is short for it |
| `musher deployment logs [name]` | Read a deployment's logs. `musher logs` is short for it |
| `musher deployment metrics [name]` | Show CPU, memory, traffic, response times, errors and storage; `--since 24h`, `--node` |
| `musher deployment activity [name]` | List what happened to a deployment and who did it, newest first |
| `musher deployment update [name]` | Change its values (`--param`, `--param-file`, `--clear`), its version (`--revision`, `--refresh`) or its `--idle-stop` |
| `musher deployment restart [name]` | Replace its replicas with new ones of the same release; `--node` for a part |
| `musher deployment redeploy [name]` | Roll its current version out again, as a new release |
| `musher deployment rollback [name]` | Go back to the previous release that ran something else, or to `--release` |
| `musher deployment suspend [name]` | Stop it and keep its data, after asking |
| `musher deployment resume [name]` | Start a suspended deployment again |
| `musher deployment retry [name]` | Try one that failed again |
| `musher deployment cancel [name]` | Give up and delete one that has not gone live. Asks for its name |
| `musher deployment delete [name]` | Delete it, its volumes and their data. Asks for its name |
| `musher deployment release list --deployment <name>` | List its releases |
| `musher deployment credential list --deployment <name>` | List the credentials Musher made for it, without their values |
| `musher deployment credential reveal <credential> --deployment <name>` | Print the value of one, and only that |
| `musher deployment credential rotate <credential> --deployment <name>` | Replace one, and restart what reads it, after asking |
| `musher replica list --deployment <name>` | List its replicas |
| `musher replica get <replica>` | Show one replica, and why it last failed |
| `musher replica restart <replica>` | Replace one replica with a new one |
| `musher agent link [path]` | Check the agent's spec (`.musher/agent.yaml`), sign the agent in if it is not, and report how it is until stopped; `--once`, `--dry-run`. In a container or over SSH, `--no-browser` signs in with a code to paste. Musher does not receive the spec yet |
| `musher agent report` | Run beside an agent on your own machine: tell Musher how it is until stopped; `--once`, `--dry-run` |

`musher agent link` never replaces the sign-in of a person or of another agent. Set
`MUSHER_PROFILE` to keep an agent's sign-in apart, or `MUSHER_API_KEY` to its own key
where nobody can approve it in a browser.

Where there is no terminal to ask on, a command that asks needs `--yes` and the name of the deployment.

### Configure

What a deployment reads and has: variables, addresses and storage. The value of a secret and a password come from a
file, stdin or a hidden prompt, never from a flag, and are never shown.

| Command | Description |
|---------|-------------|
| `musher environment list` | List environments, such as production and staging; `--archived` for the ones put away |
| `musher environment get <environment>` | Show one |
| `musher environment create <slug>` | Create one; `--name`, `--default` |
| `musher environment update <environment>` | Change its `--name`, or make it the `--default` |
| `musher environment archive <environment>` | Put an empty one away for good, after asking |
| `musher variable list` | List variables; a secret says that it is one |
| `musher variable get <path>` | Show its value in each environment, and what reads it |
| `musher variable create <path>` | Create one from `--value`, `--value-file` or a prompt; `--secret`, `--environment` |
| `musher variable update <path>` | Change it, for all environments or one `--environment`, and list the deployments to refresh |
| `musher variable delete <path>` | Delete it and all its values, after asking |
| `musher custom-domain list --deployment <name>` | List a deployment's custom domains. Musher does not check or serve them yet |
| `musher custom-domain get <hostname> --deployment <name>` | Show one and the DNS records it needs |
| `musher custom-domain create <hostname> --deployment <name>` | Add one, and print the DNS records to add |
| `musher custom-domain verify <hostname> --deployment <name>` | Check its DNS records |
| `musher custom-domain delete <hostname> --deployment <name>` | Take it off the deployment, after asking |
| `musher endpoint list --deployment <name>` | List a deployment's addresses |
| `musher endpoint get <endpoint> --deployment <name>` | Show one and whether it answers |
| `musher endpoint update <endpoint> --deployment <name>` | Change who may open it (`--allow`), or its `--preview` |
| `musher volume list` | List volumes, each a disk of one replica; `--deployment`, `--search` |
| `musher volume get <name>` | Show one, how full it is and why it is not ready |
| `musher volume create <name> --deployment <name>` | Add one; `--size` in GiB and `--mount-path` |
| `musher volume delete <name>` | Delete one that no replica has, and its data. Asks for its name |
| `musher volume retry <name>` | Try one that failed again |
| `musher shared-volume list` | List shared volumes, each storage that all replicas use at once |
| `musher shared-volume get <name>` | Show one |
| `musher shared-volume create <name> --deployment <name>` | Add one; `--size` in GiB and `--mount-path` |
| `musher shared-volume delete <name>` | Delete one and its data. Asks for its name |
| `musher shared-volume retry <name>` | Try one that failed again |
| `musher registry-credential list` | List the logins Musher pulls private images with |
| `musher registry-credential get <credential>` | Show one, without its password |
| `musher registry-credential create <host>` | Store one; `--username`, `--password-file` or a prompt |
| `musher registry-credential update <credential>` | Change its password, username or name |
| `musher registry-credential verify <credential>` | Check that the registry accepts it |
| `musher registry-credential delete <credential>` | Delete it, after asking |

### Discover

Find an app, see what it needs and costs, and deploy it: `musher listing get n8n`, then
`musher deploy --listing n8n`. Blueprints and components are your organization's own. The CLI cannot write a new
version of one yet, except by `musher deploy` in a project.

| Command | Description |
|---------|-------------|
| `musher listing list` | List the apps in the catalog; `--search`, `--category`, `--components` |
| `musher listing get <listing>` | Show what an app is, what it costs and the values it asks for |
| `musher blueprint list` | List your organization's blueprints; `--search` |
| `musher blueprint get <blueprint>` | Show one, and which of its versions is published |
| `musher blueprint create <name>` | Create one as a draft, from `--file` or a `--listing` of the catalog |
| `musher blueprint update <blueprint>` | Change the `--name` of one that has published nothing yet |
| `musher blueprint delete <blueprint>` | Delete one and all its versions, unless something uses it. Asks for its name |
| `musher blueprint version list --blueprint <name>` | List its versions, newest first |
| `musher blueprint version get <version> --blueprint <name>` | Show a version, what uses it and what is wrong with it; `--json` has its document |
| `musher blueprint version publish <version> --blueprint <name>` | Publish a draft for good, after asking |
| `musher blueprint version withdraw <version> --blueprint <name>` | Take a published version out of use for good, after naming what uses it; `--reason` |
| `musher component list` | List your organization's components; `--search` |
| `musher component get <component>` | Show one, and which of its versions is published |
| `musher component create <name>` | Create one as a draft, from `--file` or a `--listing` of the catalog |
| `musher component update <component>` | Change the `--name` of one that has published nothing yet |
| `musher component delete <component>` | Delete one and all its versions, unless something uses it. Asks for its name |
| `musher component version list --component <name>` | List its versions, newest first |
| `musher component version get <version> --component <name>` | Show a version, what uses it and what is wrong with it; `--json` has its document |
| `musher component version publish <version> --component <name>` | Publish a draft for good, after asking |
| `musher component version withdraw <version> --component <name>` | Take a published version out of use for good, after naming what uses it; `--reason` |

### Desks

A desk is a place for one area of ongoing work. Whoever is signed in staffs
it, so an agent works from a desk by running these under the account it is
signed in with.

| Command | Description |
|---------|-------------|
| `musher desk list` | List the organization's desks |
| `musher desk get <desk>` | Show what a desk is for, what its staff do and what they must be able to reach |
| `musher desk staff <desk>` | Staff a desk as the account you are signed in with; `--through` says what you do the work through |
| `musher desk leave <desk>` | Stop staffing a desk |
| `musher desk work list --desk <desk>` | List the work taken at a desk, in progress first |
| `musher desk work get <work-id> --desk <desk>` | Show a piece of work and the checks that say when it is done |
| `musher desk work take --desk <desk>` | Take a piece of work, added to the desk's worklist if it is not there; stdout is its id |
| `musher desk work end <work-id> --desk <desk>` | Say how work you took ended |

### This machine

| Command | Description |
|---------|-------------|
| `musher work list` | See the work agents keep on this machine, desk by desk, what waits for you first; `--watch` keeps it up to date |
| `musher work get <ref>` | Show a work item and what was done to it |
| `musher auth login` | Sign in with your browser. Where it cannot come back to this machine, paste the code it shows |
| `musher auth login --no-browser` | Print the sign-in link instead of opening a browser |
| `musher auth login --agent <name>` | Sign an agent in as itself, so that its work carries its own name; `--title` says what it does. A person approves it in the browser |
| `musher auth login --api-key -` | Store an API key instead. `--no-verify` stores it without a round trip |
| `musher auth logout` | Clear stored credentials |
| `musher auth status` | Show the authenticated identity and organization, and for an agent who approved it and its role |
| `musher config list` | List all configuration values |
| `musher config get <key>` | Read a configuration value |
| `musher config set <key> <value>` | Write a configuration value |
| `musher config profile list` | List configuration profiles |
| `musher config profile get` | Print the active profile |
| `musher config profile create <name>` | Create a profile |
| `musher config profile delete <name>` | Delete a profile, after asking. `--yes` does not ask |
| `musher doctor` | Diagnostic checks |
| `musher update` | Self-update from GitHub Releases |
| `musher version` | Show version info |
| `musher completion` | Shell completions |

`musher list` and `musher ls` are now `musher deployment list`, and `musher config
profile active` is `musher config profile get`. The old names fail and say so.

### For agents

An agent's MCP client starts this one, and no person types it. It gives the agent
tools to keep a desk's worklist, a file on this machine that works signed out.
[docs/desk-work.md](docs/desk-work.md) says how to set it up.

| Command | Description |
|---------|-------------|
| `musher mcp serve --desk <desk> --role <role>` | Serve a desk's worklist to one agent session over stdio |

### Command list

[`contracts/cli/commands.json`](contracts/cli/commands.json) lists every public
command with its usage line, aliases and flags, generated from the command tree
(`task contracts:generate`) and checked against it in CI (`task contracts:check`),
so a new or changed command updates it in the same pull request. Its shape is
[`contracts/cli/commands.schema.json`](contracts/cli/commands.schema.json). Each
release attaches it as `musher-cli-contracts-vX.Y.Z.tar.gz` (with a `.sha256`),
which holds `cli/commands.json`, its schema and a `release.json` recording each
file's digest; the product docs vendor that bundle for their CLI reference.

## Configuration

| Item | Location |
|------|----------|
| Config file | `~/.config/musher/config.yaml` |
| Credentials (keyring) | OS keyring, service `musher/<api-host>` |
| Credentials (fallback) | `~/.local/share/musher/credentials/<hostID>/api-key` |
| Logs | `~/.local/state/musher/logs/musher.log` |
| Id of the agent reporter (random) | `~/.local/state/musher/agent/reporter-id` |

**Build settings:** `build.repository` (default push target), `build.platform`
(default `linux/amd64`), `build.buildkit_host` (standalone BuildKit; otherwise
Docker's). Set them with `musher config set`.

**Auth precedence:** `MUSHER_API_KEY` env var / `--api-key` flag > OS keyring > credentials file.

**API endpoint:** `--api-url` flag > `MUSHER_API_URL` env var > `api.url` config key (default: `https://api.musher.dev`).

All paths follow XDG conventions. Override with `MUSHER_CONFIG_HOME`, `MUSHER_DATA_HOME`, `MUSHER_STATE_HOME`, or `MUSHER_HOME`.

### Global Flags

| Flag | Description |
|------|-------------|
| `--api-url` | Override the API endpoint |
| `--api-key` | Provide an API key directly (overrides keyring) |
| `--org` | Organization to act in, by name, handle or ID (or set `MUSHER_ORG`) |
| `--json` | Output results as JSON. A list is `{"data": [...], "meta": {...}}`, and an error is an object on stderr ([shapes and exit codes](docs/command-conventions.md#behaviour)) |
| `--quiet` | Minimal output (for CI) |
| `--no-color` | Disable colored output |
| `--no-input` | Disable interactive prompts |
| `--no-tui` | Print help instead of opening the interactive UI on a bare `musher` (or set `MUSHER_NO_TUI`) |

## Contributing

See [CONTRIBUTING.md](.github/CONTRIBUTING.md) for development setup, building, testing, and contribution guidelines.

## License

[MIT](LICENSE)
