# Desk work

A desk's work is one ordered **worklist** of **work items**, kept in a file on this machine. Agents change it through an
MCP server. People read it with `musher work`, and steer it where the work comes from, such as a GitHub issue.

Nobody has to be signed in, and nothing is sent anywhere. What an item is and how it may change is
[desk v2 §13](https://github.com/musher-dev/specifications/blob/main/specifications/desk/v2/spec.md#worklist) in the
specifications. Why the CLI works this way is in
[decision 0002](../decisions/0002-agents-change-a-local-worklist-over-mcp.md).

`musher desk work` is something else: the desk's worklist on the Musher platform, which needs a sign-in. The two are not
synchronized yet. The file has room for what a sync has to know
([decision 0006](../decisions/0006-the-worklist-is-local-first-and-a-separate-program-syncs-it.md)), and no command uses it.

## See the work

```bash
musher work list                         # every desk with a worklist here
musher work list --desk support --watch  # one desk, redrawn as it changes
musher work get w-7k3f                   # one item, and what was done to it
```

What waits for a person's answer comes first, with the link where they answer. Then comes what is in progress, then
`READY` and `BACKLOG` in their order, and the ten items closed last. `--all` lists every closed item. Both commands take
`--json`.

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

## The file

`work/worklists.db` under the data directory, `~/.local/share/musher` unless `MUSHER_DATA_HOME` or `XDG_DATA_HOME` says
otherwise. It is SQLite, readable by its user only. It has to be on a local disk: SQLite's locks are not reliable on a
network share.

- Any number of sessions can use it at once. Each change takes the write lock before it reads, so none is lost. A
  session that is killed halfway leaves nothing half done.
- Nothing is deleted. Every change is a line in a log that is only added to, with who made it and when.
- Different versions of `musher` can use one file, until one of its desks is connected to Musher. That raises the file from
  version 2 to 3, which an older `musher` refuses, naming both versions. There is no way back. No command connects a desk
  yet. Opening, reading and changing work never does.

## What a sync will use

`internal/deskwork` has it, without a command yet. None of it reaches the network.

| Part | Does |
| --- | --- |
| `Service.Connect` | Says which desk on Musher the list is kept for, and mints the list's id. The first time, it raises the file to version 3 |
| `Service.Settle` | Writes down an answer of Musher's in one transaction: the list's number, the last line applied, what became of each item, and items as Musher has them |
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

Whoever calls `Connect` has to say first that every `musher` on the machine must be new enough. A server of an older one that
is running answers `UNAVAILABLE` to each call from then on, until it is updated and started again.

## Change the rules

Every rule is in `internal/deskwork`, and the tools and commands only call it. `internal/deskwork/testdata` has the
specification's cases, which the package has to pass. To move to a newer specification, copy `behavior.json` and
`desk-work.schema.json` from it again and write its commit in `internal/deskwork/cases_test.go`.
