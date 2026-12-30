---
title: The worklist is local first, and a separate program syncs it
date: 2026-12-28
status: accepted
deciders: ["@justinmerrell"]
---

# 0006 — The worklist is local first, and a separate program syncs it

Supersedes [0002](0002-agents-change-a-local-worklist-over-mcp.md) where it says that the worklist never reaches the network.
The rest of 0002 stands.

## Context

A desk can have two worklists: the file its agent keeps, and the one on Musher. People see the second, and the agent works
from the first. They come to differ, and nobody can tell which is right.

An agent also has to work while Musher cannot be reached. An incident at Musher is when its own agents need their list most.

The [desk specification](https://specifications.musher.dev/reference/desk/v2/spec/#worklist-copy)
now has rules for a host that keeps a copy of an agent's list (§13.5, DESK-LIST-010 to 016).

## Decision

1. **The file on the machine is the worklist, and Musher keeps a copy.** `musher mcp serve` stays the only writer of an
   agent's changes, works signed out and never uses the network.
2. **Syncing is a separate program**, `musher desk work sync`, signed in as the agent. It reads what was not sent, sends it, and writes down
   what Musher answered. Workers and feeders hold no credential, so the server they start cannot be that program.
3. **Nothing leaves the machine until an agent claims its desk.** The first claim sends the open items with their own
   history, and everything after it. Work that was closed earlier stays on the machine, unless Musher still has the same item
   open, by id or by source. Then it is sent as well, with its history, and closed there too. If somebody else has it in
   progress on Musher, that is refused and marked like any other change.
4. **The agent's version of an open item wins**, unless somebody else has it in progress on Musher.
5. **An item that is closed on Musher is frozen**, and is closed here too. Only an explicit reopening changes it.
6. **What Musher did not apply is marked** on the item, with the reason and Musher's version, and the agent's tools show it.
7. **What Musher changed itself is logged as Musher's** and never sent back.
8. **History has results, evidence and reasons in full, and of an edit only which fields changed.** The cut is made on the
   machine, when the lines are read for sending. An earlier text may have been written while nothing was sent anywhere, so
   it must not depend on the receiver to drop it. The local log keeps everything.
9. **Position in the log says what was sent**, by sequence and operation id, and never a clock. The sequence counts all
   desks of the file, so gaps within one desk are normal.
10. **The file changes its version when Musher's answer to the first claim is written down, and not before.** Opening, reading
    and changing work leave it at version 2, and a new file is made as version 2. The list's id has to be on disk before the claim is
    sent, or one whose answer was lost could not be made again. So it is a line of the log, which version 2 has and an older
    program passes over.

## Alternatives considered

- **Musher has the list and the agent a cache.** The agent could not take or close work while Musher is down.
- **`mcp serve` syncs as it goes.** Every session would need a credential and the network, and several would race to send.
- **Merge both versions of an item, field by field.** Two half-edits make a text that nobody wrote.
- **Migrate when the file is opened, as before.** Looking at the list with a new `musher` would stop an agent whose older
  server is running, for a sync that nobody asked for.
- **Raise the file before the claim, as 0.8.11 to 0.8.22 did.** A claim that Musher refused had then shut out older programs for
  nothing.
- **Ask Musher something else first, that it would refuse in the same way.** There is no such question, and the answer could
  change before the claim.
- **Open work here again that Musher still has open.** The agent had finished it, and would find its own result gone.
- **A second file for what a sync knows.** A crash between the two would leave them in disagreement. In one file, an answer and
  what it changes are one transaction.

## Consequences

- **Only claiming a desk needs every `musher` on the machine to be new.** Musher's agreement raises the file to version 3, and an older
  program refuses that: its `musher work list`, which newer versions do not have, says to update, and each call to an older
  `mcp serve`, one that is already running included, answers `UNAVAILABLE` with both version numbers. No work is lost. There is
  no way back, so the sync command has to say this before the first claim.
- The older program has to refuse, though the change only adds tables. It would record changes without knowing that an item
  is frozen or has another name on Musher.
- A machine that never syncs can go on with several versions, such as one an image pins and one a person updates.
- A worklist belongs to one desk on Musher. It cannot be connected to a second one, because what is known of one copy says
  nothing about another.
- A file that was copied, or put back from an old backup, is noticed when Musher names a line it does not have.
- An item can have one ref here and another on Musher. The sync says which.

## Enforcement

`TestWorklistReachesNoNetwork` keeps the network out of the worklist and its server. `TestImportIsNeverSent`,
`TestFirstClaimLeavesClosedWorkHere`, `TestClosedHereAndOpenOnMusher` and `TestHistoryLeavesOutTheTextsOfAnEdit` hold what is sent.
`TestClosedOnMusherIsFrozenUntilReopened` holds the freeze, and `TestAnswersWithoutAMarkStayAsTheyWere` the tools' answers.
`TestFileStaysReadableToOlderVersions`, `TestRefusedClaimLeavesTheFile` and `TestConnectingKeepsTheWork` hold when the file
changes, with one that version 0.8.9 wrote. `TestClaimStoppedAtAnyStep` stops a claim at each request and makes it again. `TestFailedConnectLeavesTheVersion` and `TestFailedSettleLeavesNothing` break it halfway, and
`TestWorklistIsReadWhileItIsServed` reads it while the server changes it.
