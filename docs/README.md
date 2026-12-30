# Documentation

These pages are for people who work on the CLI. How to use it is on [docs.musher.dev](https://docs.musher.dev).

## Engineering

| Page | Read it when |
| --- | --- |
| [Architecture](engineering/architecture.md) | You are new here, or you add a package or a command that keeps running |
| [Command conventions](engineering/command-conventions.md) | You add, rename or change a command |
| [Runner mode](engineering/runner-mode.md) | You change `musher runner`, or what the host agent reads from it |
| [Internal commands](engineering/internal-commands.md) | You need a flag of a hidden command. Generated from the code |
| [Desk work](engineering/desk-work.md) | You change the local worklist, or set an agent up with it |
| [Starting an agent](engineering/agent-run.md) | You change `musher agent run`, add a harness, or set a machine up to start agents |
| [The chat bridge](engineering/chat-bridge.md) | You change how members chat with a hosted agent, or make an image that starts the bridge |
| [Decisions](decisions/README.md) | You want to know why something is the way it is |

## Reference

| Page | Holds |
| --- | --- |
| [`contracts/cli/commands.json`](../contracts/cli/commands.json) | Every public command with its flags and help, the exit codes, the variables and the settings. Generated from the code. The reference on docs.musher.dev is made from it |

To set up a development environment, see [CONTRIBUTING.md](../.github/CONTRIBUTING.md). The rules that hold for every
change are in [AGENTS.md](../AGENTS.md).
