# Desk work

A desk's work is one ordered **worklist** of **work items**, kept in a file on this machine. Agents change it through an
MCP server. People read it with `musher desk work` and `--local`, and steer it where the work comes from, such as a GitHub
issue.

Nobody has to be signed in, and nothing is sent anywhere until an agent [claims its desk on Musher](#send-the-work-to-musher).
What an item is and how it may change is
[desk v2 §13](https://specifications.musher.dev/reference/desk/v2/spec/#worklist) in the
specifications. Why the CLI works this way is in
[decision 0002](../decisions/0002-agents-change-a-local-worklist-over-mcp.md).

Without `--local`, `musher desk work` is about the desk's worklist on the Musher platform, which needs a sign-in. Once an agent
claims its desk, that one is a copy of the list here
([decision 0006](../decisions/0006-the-worklist-is-local-first-and-a-separate-program-syncs-it.md)).

## See the work

```bash
musher desk work list --local                           # every desk with a worklist here
musher desk work list --local --desk support --watch    # one desk, redrawn as it changes
musher desk work get w-7k3f --local                     # one item, and what was done to it
```

What waits for a person's answer comes first, with the link where they answer. Then comes what is in progress, then
`READY` and `BACKLOG` in their order, and the ten items closed last. The first line of a desk counts all its work, whatever
is listed.

`--local` reads the file and nothing else, whether or not the list was ever claimed: no sign-in, no config and no network. It
makes no file. A desk is named by its handle here. The commands exit with 14 when the desk has no worklist here, or the list
no such item. The slim edition has them too.

| Flag | A list has |
| --- | --- |
| None | Every open item, and the ten closed last of each desk |
| `--phase done`, `--phase unfinished` | The 50 closed last with that phase, like any list |
| `--limit N`, `--all` | The first N, or every item |
| `--cursor` | What comes after the item it names, 50 at a time |
| `--watch` | The same as without it, on a terminal. With `--json` or without a terminal it exits with 64 |

`--json` is that of the commands without `--local`, with more fields. In `list`, `summary` is what came of the work, because
it always was, and `itemSummary` is what will be different. In `get` those are `result` and `summary`, as the specification
names them. `meta.hasMore` says that something was left out. There is a `meta.nextCursor` when it is all at the end, which it
is not when ten closed items are listed of each of several desks. Name one with `--desk`, or use `--all`.

`musher work list` and `musher work get` show a person the same. They will go, so use them for nothing new.

## Give an agent the worklist

Put `musher mcp serve` in the agent's MCP configuration. In Claude Code:

```bash
claude mcp add work -- musher mcp serve --desk support --role coordinator
```

| Flag | Meaning |
| --- | --- |
| `--desk` | The desk's handle. The worklist is made when a coordinator, worker or feeder first writes to it |
| `--role` | What the session may do, below |
| `--name` | Who the session is. A coordinator holds what it takes under this name, and the default is the desk, so a restarted one still holds it. A worker needs the name its item has as delegate, and a feeder any name |
| `--item` | The ref of the one item a worker works on. Only for a worker, which needs it |
| `--limit` | How many items the desk means to have in progress at once. The desk keeps it. Only for a coordinator |

| Tool | Coordinator | Worker | Feeder |
| --- | --- | --- | --- |
| `list_work`, `get_work` | Yes | Yes | Yes |
| `add_work` | Yes | Yes | Yes |
| `update_work`: text, links, checks, blocks, make ready | Yes | Its item | |
| `close_work` | Yes | Its item | |
| `take_work` | Yes | | |
| `return_work`: put back, or reopen | Yes | | |
| `move_work` | Yes | | |

A role keeps an agent to its part. It is not a security boundary: any program that runs as the same user can open the
file.

`list_work` says how many items it left out: `more` of those asked for, and `moreClosed` besides. A list is cut at about
32 KB, whatever its `limit`. A source read earlier than the one an item has changes nothing. A worker that adds a source
another item has gets that item back as it is.

A source can have a `title`: its own, as it was last read. The item keeps the title it was given, and `list_work` shows
the source's beside it when the two differ. When a source is added again, a feeder's reading replaces all of it, and
anybody else's only the fields it gives. Work that is reopened goes to the bottom of the list, or to the top when its
source is `URGENT`, and `add_work` then says `reopened`.

The server also starts when the file cannot be used. Each call then answers `UNAVAILABLE` and tries again, `--limit`
included, so nothing has to be restarted once the file is back.

The server ends when its client closes stdin or stops it. Calls it read before stdin closed are answered first. If one
could not be, it exits with a code other than 0. Typed in a terminal, it says what it is for and exits with
code 64.

## When a change is refused

A refusal begins with its code and ends with what to do next. Nothing has changed after one.

| Code | Means |
| --- | --- |
| `NOT_ALLOWED` | The session's role does not have this |
| `NOT_FOUND` | No such item, check or block |
| `WRONG_PHASE` | The item is not in a phase that allows it |
| `ALREADY_TAKEN` | Somebody else holds it |
| `NOT_HOLDER` | It is in progress. Only its holder may return it, and only its holder or delegate may close it |
| `NOTHING_READY` | No item is `READY` without a block |
| `CHECK_SETTLED` | The check is met or dropped already, and stays so |
| `CONFLICT` | The item changed since it was read |
| `NOT_SHAPED` | It needs a summary and a check to be `READY` |
| `CHECKS_OPEN` | It has checks that are neither met nor dropped |
| `RESULT_NEEDED` | No check is met, so it needs a result |
| `INVALID` | A value is missing, too long or malformed. This one is the CLI's own |

An `UNAVAILABLE` answer is no refusal: the file could not be used.

A text with a control character is `INVALID`, because Musher refuses one too. Line breaks and tabs may be in a text of several
lines, but not in a title, a name or another text of one line. A link may not hold white space either. Joined emoji and
right-to-left text are fine.

## Send the work to Musher

```bash
musher desk work sync --desk support --once --yes   # by hand, once: claim the desk, and send what is open
musher desk work sync --desk support                # beside the agent, from then on
```

Run it signed in as the agent that staffs the desk, with `musher auth login --agent`. The Viewer role is enough. An API key that
may not read desks is not: the sync looks the desk up first, like every `musher desk` command. The server of `musher mcp serve`
needs no sign-in, and does not notice whether a sync runs.

| Flag | Meaning |
| --- | --- |
| `--once` | One round, and then exit: 0 when Musher has everything |
| `--yes` | Claim the worklist without being asked. Without it and without a terminal, a first claim fails with code 15 |
| `--take-over N` | Replace writer N, which the refusal names |

**The first claim** says what it does and asks. Musher gets the open items with their history, and every change from then on. Of
the work closed here earlier it gets only what it still shows as open, by id or by source, and closes that too. Nobody can change
the worklist on Musher directly any more: `musher desk work take` and `end` then say who keeps it.

The file changes only when Musher has agreed, and then for good: an older `musher` refuses it from then on
([The file](#the-file)). A claim that Musher refuses, as with 14 while claims are turned off for the organization, leaves the file
as it was. When the answer to a claim was lost, the next sync makes the same claim again, without asking, and gets the same
number.

**One list keeps a desk's worklist.** A sync never replaces another one by itself. When it does so with `--take-over`, the other
one stops at its next request, and keeps its work.

A sync that runs looks at the file every 5 seconds and asks Musher every minute. It says on stderr when it sent something, which
items were not applied and why, and trouble once when it begins. While Musher cannot be reached it tries again, less and less
often. It stops within 10 seconds of SIGTERM, wherever it is: the next one finds out what became of a send.

| Exit code | Means | A supervisor should |
| --- | --- | --- |
| 0 | It was told to stop, or `--once` sent everything | Start it again when it is needed |
| 10 | Another list keeps the worklist, or the file here is another desk's or was put back from a backup | Leave it and tell a person |
| 15 | Nobody agreed to the first claim | Leave it and tell a person |
| 16 | This list kept the worklist and does no more: replaced, released, the desk closed or the staffing ended | Leave it and tell a person |

Do not put `--yes` in a supervisor's command: it would claim a worklist again that somebody released.

`musher desk work list` and `get` read the list of this machine where it was claimed, without a sign-in, and Musher's
anywhere else. They say which, when the two were last the same and how many changes were not sent. With `--json` that is
`worklist`, and an item that Musher did not take has `notApplied`. A list here that was never claimed is read only with
`--local`, because its handle may be another desk's on Musher. Musher's `holder` is an ID that this machine is not told, so
an item of the list here has `heldBy`, a name, in `get`, and no `holder`.

| When | Do |
| --- | --- |
| The machine is lost | On the new one, `musher desk work sync --desk support --take-over N`. It gets what Musher had. What was not sent is gone |
| The lost machine comes back | Its sync ends with 16. `--take-over` with the new number makes its list the desk's again |
| The staffing ended | Staff the desk, and claim it with `--yes`. Musher has put back what was in progress, and the list here gets that |
| The agent works without Musher | Nothing. Everything is sent afterwards. Musher's own changes that met it are marked, not lost |

## The file

`work/worklists.db` under the data directory, `~/.local/share/musher` unless `MUSHER_DATA_HOME` or `XDG_DATA_HOME` says
otherwise. It is SQLite, readable by its user only. It has to be on a local disk: SQLite's locks are not reliable on a
network share.

- Any number of sessions can use it at once. Each change takes the write lock before it reads, so none is lost. A
  session that is killed halfway leaves nothing half done.
- A session that waits for the lock gets a turn, also beside others that keep writing. After 15 seconds without one it
  gives up, and nothing is changed.
- Nothing is deleted. Every change is a line in a log that is only added to, with who made it and when.
- Different versions of `musher` can use one file, until Musher has agreed to the claim of one of its desks. Writing that
  answer down raises the file from version 2 to 3, which a `musher` older than 0.8.11 refuses, naming both versions. There is no
  way back. Only `musher desk work sync` claims a desk. Opening, reading and changing work never raises the file, and neither does
  a claim that was refused or whose answer was lost. In 0.8.11 to 0.8.22 it did.

## What a sync uses

`internal/deskwork` has it, and none of it reaches the network. `internal/worksync` calls it and Musher in turn.

| Part | Does |
| --- | --- |
| `Service.Connect` | Before a claim: says which desk on Musher the list is to be kept for, and mints the list's id. The first time, both become a line of the log, with the role `HOST` and the action `connect`, which an older `musher` passes over |
| `Service.Settle` | Writes down an answer of Musher's in one transaction: the list's number, the last line applied, what became of each item, and items as Musher has them. The first answer also raises the file to version 3 |
| `Service.Unsent` | Reads in one transaction the lines Musher lacks, the items they touched as they are now, the order and the limit |

- **An imported item is a line of the log with the role `HOST`** and the action `import`. It is never sent. Lines of the
  same item before it are not sent either, because Musher's version has replaced what they did.
- **Results, evidence and reasons are sent whole.** Of any other text a line has only the field's name, in `fields`. The
  cut is made in `Unsent`, and the log here keeps everything.
- **Control characters of an older list are not sent.** `Unsent` puts `U+FFFD` in the place of each, and names the item's fields
  in `Cleaned`. In a link it writes them percent-encoded. The list here is not changed.
- **An item can have another id and ref on Musher.** `Unsent` answers with Musher's, and everything else with the ones here.
- **A change that was not applied leaves a mark** with the reason and Musher's version. `list_work` and `get_work` show it as
  `notApplied`, until a later change of the item is applied. The item here stays as the agent left it, unless it is closed on
  Musher, and goes with its next change.

`musher desk work sync` says before the first claim that every `musher` on the machine must be new enough. A server of an older one that
is running answers `UNAVAILABLE` to each call once Musher has agreed, until it is updated and started again.

## Change the rules

Every rule is in `internal/deskwork`, and the tools and commands only call it. The package has to pass the
specification's cases, which its tests read from the desk release in `contracts/vendor/specifications`. To move to a newer
specification, replace that archive and its pin in `vendored.json`, with the releases it was built on, and the version in
`.repo/dependencies.toml`.
