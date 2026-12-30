# Command conventions

How a `musher` command is named and how it behaves. Read this before you add or change one. The reasons are in
[decision 0001](../decisions/0001-commands-are-a-noun-then-a-verb.md).

A test enforces the naming rules.

## The grammar

```text
musher <noun> [<noun>] <verb> [name] [--flags]
```

| Command | Why it is right |
| --- | --- |
| `musher deployment list` | One noun, one verb |
| `musher deployment release list --deployment api` | A release exists only inside a deployment, so it nests. Its parent is still a flag |
| `musher volume list --deployment api` | A volume can be addressed alone, so its deployment is a flag |

| Not this | This | Because |
| --- | --- | --- |
| `musher list deployment` | `musher deployment list` | The noun comes first |
| `musher deployments list` | `musher deployment list` | Nouns are singular |
| `musher deployment show api` | `musher deployment get api` | One verb per meaning |
| `musher desk work end sales 01a2` | `musher desk work end 01a2 --desk sales` | One positional argument |

## Words

Every word comes from [`contracts/cli/vocabulary.json`](../../contracts/cli/vocabulary.json). A word that is not there
fails the test.

### Nouns

- Use the API's resource noun, singular and in kebab-case: `custom-domain`. Pelorus, Musher's domain model, owns the word.
- When a customer says something else, help text gives their word too: "spend cap, your spending limit". The registry
  keeps it as `customer`.
- Nest a noun only when the thing cannot exist or be addressed alone. Never use more than two nouns.
- A noun can be registered before a command uses it. Its `status` is then `planned`.
- `agent` is who an agent is. `hosted-agent` is the runtime that runs it. They are two nouns.

### Standard verbs

Any noun can use these. There is one verb for each meaning, whatever the API calls it.

| Verb | Meaning | The API may say |
| --- | --- | --- |
| `list` | Read many. Searching is `--search` | search |
| `get` | Read one, by name or ID | bySlug, byName, read |
| `create` | Make a new one | register, open, issue, connect |
| `update` | Change some fields and leave the rest | change, edit, rename, replace, `:setX` |
| `delete` | Destroy it | retire, unlink |
| `add`, `remove` | Put a thing into a set, or take it out. The thing itself stays | attach, invite, detach |
| `revoke` | End access that a key, link or invitation gives | DELETE on a key |

### Domain verbs

Use another verb only when no standard one tells the truth. `restart` changes no field, so it is not an `update`. Each
domain verb is registered with the nouns it works on and the reason. If it has an opposite, register the two as a pair:
`suspend` and `resume`.

### Views

`status`, `logs`, `metrics` and `activity` are the only nouns a command can end in. The list is closed.

### Root commands

- **Shortcuts:** `deploy`, `status` and `logs`, and no others. `musher status` is `musher deployment status`, and
  `musher logs` is `musher deployment logs`: the same constructor, flags and help.
- **Tools:** `init`, `validate`, `build`, `doctor`, `update`, `version` and `completion` act on this machine or the
  project here. `help` is Cobra's.

### For agents

`musher mcp serve` is started by an agent's MCP client, so its stdout is the protocol's and it skips the updater, the
update notice and `--json`. It is the only way to change a worklist: `musher desk work` with `--local` only
reads ([decision 0002](../decisions/0002-agents-change-a-local-worklist-over-mcp.md)). Do not add a command that edits one.
`musher desk work sync` sends one to Musher, and changes it only by what Musher answers.

`musher agent report` runs beside an agent with nobody watching, so it skips the updater and the update notice too, and
writes nothing to stdout. `musher agent link` checks the agent's spec, signs the agent in if it is not, sends the spec, and
then is the same reporter ([decision 0003](../decisions/0003-the-cli-reports-how-an-agent-is-and-never-acts-on-it.md)).

`musher agent run` is for a person at a terminal. It starts the harness that the agent's spec names, once, and gives it
the terminal until it ends. `--dry-run` prints how it would, and starts nothing
([decision 0008](../decisions/0008-one-command-starts-an-agent-from-its-spec.md)). What follows `--` is the harness's
own, and is no argument of the command. It reads the desk that the agent staffs from Musher first. It reports beside the
harness as `agent link` does, sends the spec before the harness starts, and says nothing meanwhile, so its warnings come before the harness starts and after it
ends.

### Banned words

| Word | Use |
| --- | --- |
| `show`, `describe`, `info`, `view` | `get` |
| `ls` | `list` |
| `destroy` | `delete` |
| `app`, `stack` | `deployment` |
| `account` | `organization` |
| `teammate` | `agent` |
| `connection` | The kind: `llm-connection`, `github-connection` and so on |

### One name each

A command has no alias. When a command is renamed, or another one replaces it, the old name goes at once, with no deprecated
copy. Add it to `MovedCommands` in `internal/cli/meta/arguments.go`, with the argument and flags that the new one needs, so
that it fails and says what to type now:

```console
$ musher list
✗ Unknown command 'list' for 'musher'
ℹ Use 'musher deployment list'
$ echo $?
64
```

### Exceptions

- **Hidden runner commands.** `musher runner ...` is run by the host agent and never typed by a person, so the standard
  does not apply to it. [Runner mode](runner-mode.md) is its reference. No other command may be hidden.
- **`config set <key> <value>`** takes two arguments. Its entry in the registry says so.
- **Tool commands** take the arguments their job needs: `validate [path...]`.

## Arguments and flags

- One positional argument at most: the thing acted on, as a name or an ID.
- Everything else is a flag, its parent included. `--deployment` defaults to the `.musher/` project here: set `OfDeployment`.
- When a name matches more than one thing, fail and list the matches. Never take the first.
- A secret comes from standard input, a file or a prompt. Never take one as a flag's value.

## Behaviour

| Topic | Rule |
| --- | --- |
| Output | Data goes to stdout and everything else to stderr |
| `--json` | One item is an object. A list is `{"data": [...], "meta": {"hasMore": true, "nextCursor": "..."}}`. Compact, on one line |
| Lists | Offer `--limit`, `--all` (every page) and `--cursor`. Say on stderr when a list is cut short; with `--json`, `meta` says it. A list the API answers in one piece has none of the three: set `Whole` |
| Errors | Say what failed and the next command to run. With `--json`, stderr has [one object](#errors-with---json) and nothing else |
| Exit codes | See [Exit codes](#exit-codes) |
| Wrong arguments | Exit 64. An unknown subcommand never prints help and exits 0 |
| Following | `--follow` streams lines. `--watch` redraws a state |
| Waiting | A change that rolls out waits until it is done. Offer `--no-wait` and `--timeout`: set `Rolls`. Read the end from the deployment and its replicas, never from the 202. After a timeout, say how to go on watching |
| Destroying | Ask on a terminal. Without one, refuse with exit 15 unless `--yes` is given. The question names the thing, where it is and what is lost. Deleting a deployment or volume asks for its name. `--yes` never goes with a deployment that only the project here names: exit 64 |
| Context | `--org`, then `MUSHER_ORG`, then the config, and with none the first organization of the credential. A command that creates in an environment takes `--environment`, then `MUSHER_ENV`, then the config, then the default one. A list shows every environment unless `--environment` is given. A change prints the organization and environment it used |

### Errors with `--json`

```json
{"error":{"code":"ERR-NOT-FOUND","exitCode":14,"message":"No deployment named api","hint":"See what exists with 'musher deployment list'"}}
```

`code` is stable, and so is `exitCode`. The other texts are for a person and may change. `cause`, `details` (a list),
`requestId` and `traceId` are there when they are known. An error with no code of its own has the one of its exit code.
`deployment logs --json` and `build --json` write an object on each line, for each log line and each image.

### Exit codes

A code, once shipped, never changes its meaning. They are defined in `internal/errors`.

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Any other failure |
| 2 | Not signed in, or the credential was refused |
| 3 | The network, or the platform could not be reached |
| 4 | Configuration |
| 5 | Timed out |
| 6 | A program the command ran failed |
| 8 | The deployment failed |
| 9 | The credential lacks the permission |
| 10 | Conflict |
| 11 | The request or document is not valid |
| 12 | The plan does not include it |
| 13 | Rate limited |
| 14 | Not found, or not visible to the credential |
| 15 | Confirmation needed |
| 16 | `agent report` or `agent link` ended: another reporter of the agent, started later, took over |
| 64 | Wrong command line |
| 130 | Interrupted |

7 is retired. 20 to 23 belong to [runner mode](runner-mode.md).

## API operations

Each command names the public API operations it calls, by `operationId`:

```go
Operations: []string{"list_organizations", "list_deployments", "list_environments"},
```

A command that calls none leaves it out. One that is not made with a constructor carries `Annotations: calls(...)`, and
leaving that out fails the test. Do not list the renewal of an
expired sign-in, which the client does by itself.

[`contracts/cli/coverage.json`](../../contracts/cli/coverage.json) says what the CLI does about every public operation:

| Status | Meaning |
| --- | --- |
| `mapped` | `command` exists and gives a person this operation |
| `planned` | `command` will. When only the area is known, there is a `group` and no `command` |
| `excluded` | No command will call it, for the `reason` given |

An operation is filed under the command whose job it is. `deploy` calls `create_component`, but that operation belongs
to `component create`.

The file is written by `scripts/cli_coverage.py` from the rules at its top. To take a newer API document, or after you
change a rule:

```bash
commit=<platform-api commit>
gh api "repos/musher-dev/platform-api/contents/platform-api/contracts/openapi/public.json?ref=$commit" \
  -H 'Accept: application/vnd.github.raw' > public.json
task contracts:coverage DOCUMENT=public.json RELEASE=X.Y.Z COMMIT=$commit
```

It stops on an operation that no rule covers, so that somebody decides what to do about it.

`task contracts:current` compares this pin, the runner's and the chat bridge's with the release production runs, which
anyone can read. It does not see a release that is not in production yet.

## How to add a command

This adds `musher deployment restart [name]`.

1. **Find its operation** in `coverage.json`. `restart_deployment` is planned as `deployment restart`, so the name is
   settled. If it has only a `group`, choose the name with the rules above and add it to `COMMANDS` in the script.
2. **Check the words.** `deployment` is active, and `restart` is registered for it. For a new word, add a line to
   `vocabulary.json`. Change a planned noun to `active` in the pull request that first uses it.
3. **Write the use case** in the resource's file in `internal/platform`: typed input, a typed result, and an error from
   `Failure`. The interactive UI calls the same method.

   ```go
   func (s *Service) RollDeployment(
       ctx context.Context, target *DeploymentTarget, action string, nodes []string, input ChangeInput, events RolloutEvents,
   ) (*DeploymentChange, error) {
   ```

   A route `internal/client` does not call yet gets its method there, its line in `OPERATIONS` in
   [`scripts/public_contract.py`](../../scripts/public_contract.py) and its types in the table of `contract_test.go`. That
   test checks each field's name, type and null against the released platform-api.

   The result is what `--json` prints, so its fields carry JSON names. A route it calls joins the resource's interface
   there.
4. **Write the command** in its noun's package, `internal/cli/<noun>`, with a constructor from `internal/cli/kit`, and add
   it to its noun's command:

   ```go
   func newDeploymentRestartCmd(factory kit.Factory) *cobra.Command {
       return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeploymentChange]{
           Use:          "restart [name]",
           Short:        "Restart a deployment as it runs now",
           Example:      `  musher deployment restart api`,
           Operations:   kit.Also(followsRollout, "restart_deployment"),
           OnDeployment: true, // looks it up, as c.Target
           Rolls:        true, // adds --no-wait and --timeout, as c.Wait
           Run: func(ctx context.Context, c *kit.Call) (*platform.DeploymentChange, error) {
               return c.RollDeployment(ctx, c.Target, client.ActionRestart, nil, changeInput(c, ""), narrate(c, "Restarting"))
           },
           Text: changed("Restarted"),
       })
   }
   ```

   | Constructor | For | You add |
   | --- | --- | --- |
   | `NewListCmd` | `list` | The table's columns, and what to say when there are none |
   | `NewGetCmd` | `get`, and a view | The text for a person |
   | `NewActionCmd` | Anything that changes something | The text, and `Confirm` when it destroys |
   | `NewRunCmd` | A command that streams | All of its output |

   Each takes the `kit.Factory` that the noun's `New` got from `cmd/musher`, and then the specification. They count the
   arguments from `Use`, sign in, page, ask, and print `--json`. A command that only holds others
   is made with `NewNounCmd`. `ByID` lets an ID stand in for `--deployment`. A new noun at the root goes in its help group in
   `newProgram`, in `cmd/musher/root.go`.

   A command that runs until it is stopped, or that must not read the config, also declares its lifecycle
   ([Architecture](architecture.md#commands-that-keep-running)).
5. **Mark the operation mapped.** Move it from `COMMANDS` to `MAPPED` in the script and run `task contracts:coverage`.
6. **Update the command list** with `task contracts:generate`. The product docs are made from it.
7. **Check it** with `task contracts:check`. Each failure names the command and what to change.

## What the test checks

`cmd/musher/command_policy_test.go` walks the command tree and fails when:

- a command breaks the grammar, or uses a word that is banned, plural, not in kebab-case or not registered;
- a command has an alias, is hidden or deprecated, or takes too many arguments;
- a root command is under the wrong help heading;
- an unknown subcommand would not exit 64;
- a command does not name its operations, or names one that `coverage.json` lacks, excludes or still calls planned;
- `coverage.json` maps an operation to a command that does not exist or does not call it;
- a shortcut differs from the command it stands for.

It cannot see whether a command really calls what it names, or whether a reason is a good one. Those are for review.
