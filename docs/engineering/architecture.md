# Architecture

How the CLI is put together, and what may depend on what. Read this before you add a package or a command that keeps
running. It describes only what rarely changes. For the rest, read the code it names.

## What the CLI is

`musher` is one binary with several jobs. People and programs start it, each for its own reason.

```mermaid
flowchart LR
    person([Person or CI])
    client([Agent's MCP client])
    supervisor([Machine's supervisor])
    host([Musher's host agent])
    image([Hosted agent's image])

    subgraph musher [musher, one binary]
        commands[Commands and interactive UI]
        mcp[mcp serve]
        report[agent report, agent link]
        launch[agent run]
        runner[runner]
        bridge[chat-bridge run]
    end

    person --> commands
    person --> launch
    client --> mcp
    supervisor --> report
    host --> runner
    image --> bridge

    commands --> api[(Musher API)]
    commands --> registry[(Your registry)]
    commands --> file[(Worklist file)]
    mcp --> file
    report --> api
    launch -- starts --> harness
    launch --> api
    runner --> runnerapi[(Runner API)]
    bridge --> relay[(Chat relay)]
    bridge --> harness[Agent's harness]
```

| Job | What it does | Reference |
| --- | --- | --- |
| Client | Builds, deploys and looks after apps, as commands or as the interactive UI | [Command conventions](command-conventions.md) |
| Worklist | Keeps a desk's work in a file on this machine. Agents change it over MCP, and people read it | [Desk work](desk-work.md) |
| Reporter | Tells Musher how an agent on this machine is | [Decision 0003](../decisions/0003-the-cli-reports-how-an-agent-is-and-never-acts-on-it.md) |
| Launcher | Works out how an agent is started from its spec and the desk it staffs, starts it, and tells Musher how it is | [Starting an agent](agent-run.md) |
| Chat bridge | Lets members chat with an agent that Musher hosts, from beside it | [The chat bridge](chat-bridge.md) |
| Runner | Fetches and builds source inside an isolation guest | [Runner mode](runner-mode.md), [its commands](internal-commands.md) |

It is **not a control plane**. The platform decides what a deployment is and what happens to it. The CLI sends what
somebody wants and shows what came of it. It also installs no service: whatever starts a long-running command keeps it
running.

There is no second program for the long-running jobs
([decision 0004](../decisions/0004-one-program-whose-commands-declare-how-they-run.md)).

### Editions

The program is built with one of two lists of commands
([decision 0007](../decisions/0007-a-slim-edition-for-images-in-which-agents-work.md)):

| Edition | Built with | List | Has |
| --- | --- | --- | --- |
| Full | No tag | `cmd/musher/edition_full.go` | Every command |
| Slim | `-tags slim` | `cmd/musher/slim.go` | `mcp`, `desk`, `agent`, `auth`, `version`, and the `chat-bridge` of `hosted-agent`. Not the commands with which people manage an agent that Musher runs or set up a desk. No build engine, interactive UI, self-update or runner |

- **A new root command** goes in the slim list, or its name goes in `slimLacks`. There it fails and says that the full
  edition has it. So does a command below a noun that both have, such as `agent create` or `desk create`.
- **A text that names a command the slim edition lacks** needs `buildinfo.ByEdition` where a slim command prints it.
- **Nothing else asks for the edition.** What a program does comes from what `cmd/musher` gives to `cli.NewRoot`.

## Command lifecycles

Most commands run once and answer. Some run until they are stopped, and some must not touch a person's settings. Each
command that is not ordinary says so with `meta.WithLifecycle`, in `internal/cli/meta/lifecycle.go`.

| Property | Meaning |
| --- | --- |
| `Service` | Runs until it is stopped |
| `NoConfig` | Reads no config file, profile or keyring |
| `HandsOver` | Gives its terminal to another program, so logs go to the log file and never to the terminal |
| `NoUpdates` | Starts no background update check and prints no update notice |
| `RootOK` | Gives no warning when it runs as root |

The five are independent. `agent report` is a service that reads the config, and `runner` ends by itself but reads
none. A command takes the lifecycle of the nearest parent that declares one, and with none it is ordinary.

| Command | `Service` | `NoConfig` | `NoUpdates` | `RootOK` | Why |
| --- | --- | --- | --- | --- | --- |
| `mcp serve` | Yes | Yes | Yes | | An agent starts it, and stdout is the protocol |
| `agent report`, `agent link`, `desk work sync` | Yes | | Yes | | Nobody watches it, and the binary is in use |
| `agent run` | | | Yes | | The terminal is the agent's, and it `HandsOver` |
| `hosted-agent chat-bridge run` | Yes | Yes | Yes | | It has a key of its own, and the binary is in use |
| `runner` | | Yes | Yes | | It reads only the guest's environment |
| `validate` | | | Yes | | It is local work |
| `desk work list --local`, `desk work get --local` | | Yes | Yes | | It reads one file. Without the flag they are ordinary |
| `completion` | | | Yes | | A shell runs it |
| `update` | | | Yes | Yes | It is the update |
| Every other command | | | | | |

The hooks of the root command, in `internal/cli/root.go`, read the declaration and nothing else. Never test a command's
name or path there. `TestCommandPolicyLifecycle` holds the command tree to the table.

Every command, whatever it declares, gets its output writer and its logger from `internal/cli/bootstrap.go`. The same file
asks `cli/home` whether a bare `musher` opens the interactive UI.

`internal/cli` knows no command. `cmd/musher` lists the commands under the headings of the help, and gives the list, the
home screen and the update check to `cli.NewRoot`.

`deployment logs --follow`, `desk work list --local --watch` and a deploy that waits are not services. A person waits for
them, and they have their own rules for Ctrl-C.

## Layers

An arrow means "may import". Every layer may import the foundation, and none may import one above it.

```mermaid
flowchart TD
    cmd["<b>Commands</b><br/>cmd/musher, internal/cli, internal/cli/kit, internal/cli/meta,<br/>internal/cli/source, internal/cli/signin, internal/cli/clitest,<br/>internal/cli/agent, internal/cli/agentaccess, internal/cli/agentoverview, internal/cli/auth, internal/cli/catalog,<br/>internal/cli/config, internal/cli/configure, internal/cli/deployment,<br/>internal/cli/desk, internal/cli/desksetup, internal/cli/home, internal/cli/hosted, internal/cli/hostedagent,<br/>internal/cli/machine, internal/cli/mcp, internal/cli/project,<br/>internal/cli/runner, internal/cli/version"]
    front["<b>Presentation</b><br/>output, prompt, tui, doctor"]
    cases["<b>Use cases</b><br/>platform, workflow, runner,<br/>deskwork, worksync, mcpserver,<br/>agenthealth, chatbridge, briefing, harness, harnesssetup"]
    docs["<b>Documents</b><br/>project, document, valueschema,<br/>deployspec, markdown"]
    engines["<b>Engines and state</b><br/>client, build, oauth,<br/>auth, session, config, update"]
    base["<b>Foundation</b><br/>errors, env, paths, safeio, terminal,<br/>validate, observability, buildinfo, service, wording, backoff,<br/>transport, computer, rundir, healthreport"]

    cmd --> front
    cmd --> cases
    front --> engines
    cases --> docs
    cases --> engines
    docs --> base
    engines --> base
```

- **Commands** parse flags, call a use case and print. A rule about the platform does not belong in a command.
- **Use cases** take typed input and answer typed results. They print nothing and know no flags, so the interactive UI
  and the commands can call the same ones.
- **Presentation** is the only layer that writes for a person. Nothing below it may import `output` or `prompt`.

Four parts are cut off from the rest, whatever their layer allows:

| Part | Must never reach |
| --- | --- |
| `runner` | `client`, `auth`, `config`, `update`, `workflow` |
| `chatbridge` | The same |
| `deskwork`, `mcpserver` | The same, and the network |
| `agenthealth` | The worklist, credentials, the config, and any call but the one it is given |

`briefing` and `harness` only work out how an agent is started. `TestPlansArePure` lists all that they may import, so neither
opens a file, starts a program or uses the network. `cli/agent` reads the settings that a plan depends on, and asks the
harness what it would tell the agent.

Some libraries have one door. Only `build` imports BuildKit, Buildpacks and Docker. Only `mcpserver` imports the MCP
SDK, and only `deskwork/sqlitestore` imports SQLite. Of `go-selfupdate`, only the package that replaces a program may be
imported: the rest brings the clients of three forges, about 5 MB. No package of commands may import `net/http`.

The table in `internal/policy/layers_test.go` says which layer each package is in, and it is the only place that does
([decision 0005](../decisions/0005-one-table-says-what-may-import-what.md)). `task check:policy` fails on an import the
table does not allow, on a package it does not name, on an entry nothing uses, and when the diagram above differs from
it. Other tests in `internal/policy` walk the import graph for the four parts that are cut off, so they also catch a path
through another package. depguard, in `.golangci.yml`, only keeps other people's libraries behind their one door.

`internal/policy/engine_test.go` names what may link the build engine, itself or through what it imports. The commands
`agent`, `auth`, `desk`, `hosted-agent` and `mcp`, and the worklist, never may. `internal/policy/slim_test.go` asks the go command what the
slim edition links, other people's packages included. `internal/policy/limits_test.go` names who may use
`net/http` or make a timer, each with its reason. It also limits the length of a file, a function and a package of
commands. What was longer already is in `internal/policy/testdata/baseline.tsv`, and may only shrink.

### Package map

All are under `internal/`.

| Package | Holds |
| --- | --- |
| `cli` | The root command: its flags, what runs before and after every command, and how a failure becomes a message and an exit code |
| `cli/kit` | What the commands are made with: the constructors, asking, values from a flag or a file, and following a deployment |
| `cli/meta` | What a command says about itself: its arguments, how it runs, the operations it calls, the offering it needs |
| `cli/source` | The project a command works on: finding it, reading it and saying what is wrong with it |
| `cli/config` | `musher config` |
| `cli/catalog` | `musher listing`, `musher blueprint` and `musher component` |
| `cli/configure` | `musher environment`, `variable`, `custom-domain`, `endpoint`, `volume`, `shared-volume` and `registry-credential` |
| `cli/runner` | `musher runner`, which reads only the guest's environment |
| `cli/machine` | `musher doctor`, `update` and `completion`, and looking for a new version beside other commands |
| `cli/version` | `musher version` |
| `cli/mcp` | `musher mcp`, and the worklist file it opens at the first call that needs it |
| `cli/desk` | `musher desk`, the worklist a desk keeps on the platform, and how one on this machine looks to a person |
| `cli/desksetup` | `musher desk create` and `musher desk update`, with which people set a desk up. Only the full edition has them |
| `cli/signin` | Signing in: in the browser or with a password, as a person or as an agent, and which agent a sign-in acts as |
| `cli/auth` | `musher auth`, and storing an API key |
| `cli/agent` | `musher agent` itself, and `report`, `link` and `run` for an agent on this machine |
| `cli/agentoverview` | `musher agent list` and `musher agent get`: which agents there are, and how each is |
| `cli/agentaccess` | `musher agent access-report`, which reads the one file it is given and nothing else of the machine |
| `cli/hosted` | The commands of `musher agent` that only an agent Musher runs has. Only the full edition has them |
| `cli/hostedagent` | `musher hosted-agent` and its `chat-bridge`, which an agent's image starts and which reads only its own variables |
| `cli/deployment` | `musher deployment` and `musher replica`, and their shortcuts `musher status` and `musher logs` |
| `cli/project` | `musher init`, `validate`, `build` and `deploy` |
| `cli/home` | What a bare `musher` opens: when it opens, and what each screen of `tui` shows and does. No command and no noun; the program gives it the builder |
| `cli/clitest` | What the tests of the commands share |
| `platform` | The use cases of the platform's resources, one file each: lookup, paging, waiting, what a failure means |
| `workflow` | Deploying and building a project, what `init` writes, and what a person is told when one of them fails |
| `runner` | Runner mode. `runner/api` is generated from the platform's contract |
| `deskwork` | The local worklist: every rule, in one `Service`. `sqlitestore` keeps it |
| `worksync` | `musher desk work sync`: claiming a desk's worklist on Musher, and sending it this machine's list. It knows both sides, so that `deskwork` stays free of the network and `platform` of the list |
| `mcpserver` | The worklist's MCP tools, by role |
| `chatbridge` | The chat bridge of a hosted agent: running it, and each command it gets once. `chatbridge/relay` is the client of Musher's relay, `chatbridge/wire` its contract, `chatbridge/hermes`, `chatbridge/openclaw` and `chatbridge/opencode` drive an agent, `chatbridge/loose` reads what they say, and `chatbridge/link` is what the relay and an agent's harness have in common |
| `agenthealth` | How the agent on this machine is, and the loop that reports it |
| `briefing` | What an agent is told when it is started, as data and as text |
| `harness` | How each harness is started with a briefing, one type each, and which fields of a spec have no effect |
| `harnesssetup` | How a harness is set up on this machine, as far as it decides whether an agent can be told its charter |
| `project`, `document`, `valueschema` | Finding a `.musher/` project, and checking its documents against the specifications |
| `deployspec` | Reading the retired `musher.yaml` for `init`, and checking image references |
| `markdown` | What a Markdown text uses: images, HTML, links |
| `validate` | Checks of what a person types into the configuration |
| `client` | The HTTP client of the public API, written by hand and held to the released contract. `client/stream` follows an event stream |
| `build` | Local image builds: BuildKit, Buildpacks, registries and recipe detection. `build/core` has the types and the checks of a request and links no builder; `build/guest` is the runner's engine |
| `oauth`, `auth` | Signing in with a browser, and keeping credentials |
| `session` | The credential and API client a command signs in with, and renewing a sign-in that expired |
| `config` | Settings, profiles and what overrides them |
| `update` | Self-update from GitHub Releases: choosing a release, reading it over HTTPS and holding it to its checksum. A library only puts the new program in place of the running one. That and the receipt, which says whether the copy updates itself, change under one lock |
| `output`, `prompt`, `tui`, `doctor` | Printing, asking, the interactive UI and the diagnostic checks |
| `service` | What every long-running command needs, below |
| `backoff` | How long to wait before something that failed is tried again: every policy, and its numbers |
| `computer` | What is known of this machine: its system, its size, and whether it is a container |
| `transport` | What every API client does alike: user agent, TLS, custom certificates, how much of a refusal is read |
| `healthreport` | The shape of an agent's health report and its words, for both APIs that take one. It makes no request |
| `errors`, `env`, `paths` | Exit codes, every environment variable, and where files go |
| `rundir` | A folder for one run that only this user can read, held by a lock, and the removal of dead runs' folders |
| `safeio`, `terminal`, `observability`, `buildinfo` | Safe file access, terminal detection, logs, and the build's version and edition |
| `wording` | How values and texts read on a terminal: ages, sizes, a stranger's text |
| `policy`, `testutil` | Tests of the architecture, and helpers for tests |

The CLI sends no telemetry.

## Trust

Each job has its own credential and its own API. That is what keeps a leak or a mistake in one from reaching another.

```mermaid
flowchart LR
    subgraph signedin [Signed in]
        commands[Commands and UI]
        report[Reporter]
    end
    subgraph signedout [Signed out]
        mcp[MCP server]
        work[desk work --local]
    end
    subgraph guest [Isolation guest]
        runner[Runner]
    end
    subgraph container [Hosted agent's container]
        bridge[Chat bridge]
    end

    commands -- "a person's sign-in, or an API key" --> v1[(/v1)]
    commands -- "Docker's own login" --> registry[(Your registry)]
    report -- "the agent's own sign-in or key" --> v1
    mcp --> file[(Worklist file)]
    work --> file
    runner -- "run attempt token" --> runnerv1[(/runner/v1)]
    bridge -- "the relay's key" --> relay[(Chat relay)]
    bridge -- "the harness's own key" --> harness[Agent's harness]
    runner -- "push grant" --> musherregistry[(Build's registry)]
```

- **A person's credential** is in the operating system's keyring, or in a file only they can read. `MUSHER_API_KEY` and
  `--api-key` win over both, and are never written to disk.
- **The reporter** signs in as the agent, never as a person. It can only read how the agent is
  ([decision 0003](../decisions/0003-the-cli-reports-how-an-agent-is-and-never-acts-on-it.md)).
- **The worklist** needs no credential and sends nothing anywhere. `desk work sync` is a program of its own, signed in as the
  agent ([decision 0006](../decisions/0006-the-worklist-is-local-first-and-a-separate-program-syncs-it.md)).
- **The runner** has one token, for one attempt, and gives it to no other host ([its rules](runner-mode.md#rules)).
- **The chat bridge** has the relay's key, which it gives to the relay alone and hides from the agent beside it as far as
  it can ([what that does not cover](chat-bridge.md#the-key)).
- **A local build** pushes with the login in the person's Docker config. The CLI does not keep that login, and does not
  send the build's recipe to the platform.

The table in `internal/policy/apis_test.go` has a row for each platform API: the packages that are its client, the ones
that may use it, the file that pins its contract, and the part of the program that may call no other API. A client without
a row fails `task check:policy`, so another API begins with a reviewed row.

## Commands that keep running

A service command runs in the foreground until it gets SIGINT or SIGTERM. `internal/service` holds what such commands
share, and imports nothing of ours:

| Name | Does |
| --- | --- |
| `Context` | Ends when SIGINT or SIGTERM arrives |
| `Retry` | Says how long to wait after a failure. The waits grow, and another kind of failure starts them again |
| `Sleep` | Waits, and stops waiting when the context ends |
| `Hide` | On Linux, keeps other processes of the same user from reading this one's environment and memory |
| `Attend` | Starts one program that has the terminal and stays until it ends. Passes a request to stop on once, kills after a time, and is suspended with it |

The package prints nothing, reads no credential, restarts nothing and chooses no exit code. Those belong to the command.

To add a service command:

1. **Declare it** with `meta.WithLifecycle` and `Service`, and with `NoUpdates`, because a binary in use must not look for its replacement. Add
   `NoConfig` when it has a credential of its own.
2. **Write the loop** in a package of its own under `internal/`. Give it the calls it may make as functions, as
   `agenthealth.Run` is given `send`. It then needs no client and is easy to test.
3. **Take the context** from `service.Context`. A policy test refuses SIGTERM anywhere else. Stopping is not a failure, so exit 0. Finish within 10 seconds, because a
   supervisor often kills after that.
4. **Keep stdout for the protocol**, or leave it empty. Say trouble on stderr once, when it begins, and once when it is
   over. Never print one line for each try.
5. **Decide what ends it.** Most trouble should be tried again. Add an exit code only when a supervisor must act on it, as
   it does on 16. A code never changes its meaning.
6. **Limit what it can reach** with its entry in the layer table and a test in `internal/policy`.

Every wait that grows from one try to the next, here and elsewhere, comes from a named policy in `internal/backoff`.
`internal/policy/backoff_test.go` refuses a policy, a growing wait or an import of `math/rand` anywhere else.

Where a policy honors `Retry-After`, it never comes back earlier than asked. A request to the public API waits up to a
minute, and fails at once when more is asked, with the time in the error's hint. The health reporter waits up to an hour.
Event streams, the runner and the chat bridge do not read the header.

Other loops that try again have rules of their own, and stay apart on purpose. The runner never works past its
deadline. An event stream needs a new ticket for each connection. A deploy detaches at the first Ctrl-C and leaves
the rollout going.

## Known tangles

- **`musher desk work` reads two lists.** With `--local` it is the worklist on this machine. Otherwise it is the desk's worklist
  on the platform. An agent that claims its desk makes the second a copy of the first, and `desk work sync` keeps it up to date.
- **There are three API clients.** `client` and `chatbridge/relay` are written by hand, and `runner/api` is generated. This
  keeps runner mode and the chat bridge off `/v1`, and is not to be merged. What they do alike is in `internal/transport`, and
  the table below has what the first and the last do differently.
- **Requests and event streams spread their waits differently**, and nobody wrote down why. Both policies are in
  `internal/backoff`, and its tests hold each to its own numbers.

What differs between the public API's client and the runner's:

| | `client` | `runner` |
| --- | --- | --- |
| Request id | One for each request, kept when it is tried again | None |
| `Accept` | JSON and problem documents | None |
| `MUSHER_NETWORK_CA_CERT_FILE` | Trusted beside the system's certificates | Not read |
| Least TLS version | Asks for 1.2 | Go's default, except in the self-test |
| A refusal that is not JSON | Its first words are shown | Only the status is shown |
| Trace | From the response's headers, else the document | From the document |
| Slug of a problem type | Ignores `about:blank`, a query and a last slash | What follows the last slash |
