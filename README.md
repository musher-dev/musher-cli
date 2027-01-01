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
  <a href="https://github.com/musher-dev/musher-cli/blob/main/LICENSE"><img src="https://img.shields.io/github/license/musher-dev/musher-cli" alt="License" /></a>

  <p>
    <a href="https://docs.musher.dev">Documentation</a> ·
    <a href="https://discord.gg/SaVMzMgX2c">Discord</a>
  </p>
</div>

`musher` is the command line of [Musher](https://musher.dev). It builds the app in your folder, deploys it, and looks after
what runs.

## Install

On macOS, Linux or WSL:

```bash
curl -fsSL https://get.musher.dev | sh
```

On Windows, in PowerShell:

```powershell
irm https://get.musher.dev/install.ps1 | iex
```

A copy installed this way keeps itself up to date. `musher update` updates it at once, and
`musher config set update.auto_apply false` leaves that to you. [Install the CLI](https://docs.musher.dev/get-started/install-the-cli) has the
other ways to install it.

From source, with the Go version that `go.mod` names:

```bash
go install github.com/musher-dev/musher-cli/cmd/musher@latest
```

For an image in which an agent works there is a **slim edition**, for Linux: `musher_<version>_linux_<arch>_slim.tar.gz`
in [each release](https://github.com/musher-dev/musher-cli/releases). It has `mcp`, `desk`, `agent`,
`auth`, `version` and `hosted-agent chat-bridge`, does not build images, and never updates itself: pin its version, and check it against `checksums.txt`.

## Quick start

You need a [Musher account](https://console.musher.dev), Docker, and a container registry you can push to.

```bash
musher auth login   # sign in with your browser
musher doctor       # check the sign-in and Docker
musher init         # write .musher/, which says how the app is built and what runs
musher deploy       # build, push and deploy it, and print its URL
```

`musher` on its own opens an interactive screen, and `musher <command> --help` explains any command.

## Documentation

| Page | What it covers |
| --- | --- |
| [Deploy from source](https://docs.musher.dev/deployments/define/deploy-from-source) | Build and deploy the app in your folder, with its values and secrets |
| [Run apps from the terminal](https://docs.musher.dev/deployments/use-the-cli) | Deploy an app from the catalog, and look after what runs |
| [CLI commands](https://docs.musher.dev/reference/cli) | Commands and their flags |
| [CLI project files](https://docs.musher.dev/reference/cli-project) | The `.musher/` folder, `musher init` and `musher validate` |
| [CLI configuration](https://docs.musher.dev/reference/cli-configuration) | Settings, environment variables, files, JSON output and exit codes |
| [Move from `musher.yaml`](https://docs.musher.dev/get-started/install-the-cli#move-from-musheryaml) | Convert a project of an earlier version |

`musher agent run` starts an agent on Claude Code, Codex, OpenClaw or Hermes from its spec, an `agent.yaml`, and tells it its charter:
[starting an agent](https://github.com/musher-dev/musher-cli/blob/main/docs/engineering/agent-run.md).

An agent that keeps a worklist on this machine uses `musher mcp serve`, and people read it with
`musher desk work list --local`.
`musher desk work sync` sends it to Musher:
[desk work](https://github.com/musher-dev/musher-cli/blob/main/docs/engineering/desk-work.md).

## Command list

[`contracts/cli/commands.json`](https://github.com/musher-dev/musher-cli/blob/main/contracts/cli/commands.json) has every public command with its help and flags, and
the exit codes, environment variables and settings. It is generated from the code. Each release attaches it, with its
schema, as `musher-cli-contracts-vX.Y.Z.tar.gz`. The product docs are made from it.

## Status

The CLI is before 1.0, so a minor version can change or remove a command. The [changelog](https://github.com/musher-dev/musher-cli/blob/main/CHANGELOG.md) marks each
such change.

## Contributing

- [CONTRIBUTING.md](https://github.com/musher-dev/musher-cli/blob/main/.github/CONTRIBUTING.md): set up, build, test and send a change.
- [Architecture](https://github.com/musher-dev/musher-cli/blob/main/docs/engineering/architecture.md): how the CLI is put together.
- [Every engineering page](https://github.com/musher-dev/musher-cli/blob/main/docs/README.md).

## License

[MIT](https://github.com/musher-dev/musher-cli/blob/main/LICENSE)
