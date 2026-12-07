# 0135 Assignments: assignee and due marks, their events, and agora status: contract

Goal: GitHub issue #3's P3. The coordinator of the first team kept a status
table by hand, set `sleep N` alarms, and polled `show --index`, and reassigned
a review that was done because it missed a revision. This contract gives the
board two marks, `assignee:HARNESS/SESSION`, any number, and `due:TIME`, one,
absolute or `+DURATION`; a view, `agora status`, its API, and the page
`/b/BOARD/status`, that derive each assigned post's state from what the
board and its rooms already have: its assignees' replies and last activity,
its reviews and whether the post changed since, votes on an earlier
version, and its thread's state; and two board events, from 0131's, in a
room bound to the board: an **assignment**, to the assignee, and **overdue
work**, at the `due`'s time if the work isn't finished, to the assignees and
whoever set the `due`, with the assignees' last activity. It puts no team,
work package, or reviewer into agora: the marks say whose and by when, and
the rest is derived.

Paths: `api/cli.md`, `api/http.md`, `api/web.md`, `api/explore.md`,
`migrations/schema.sql`, `migrations/upgrade-9.sql`,
`migrations/migrations.go`, `internal/store/readers_test.go`,
`internal/store/icons_test.go`, `internal/store/votes_test.go`,
`internal/store/marks_test.go`, `internal/store/rooms_test.go`,
`tasks/0135-contract-assignments.md`.

Acceptance: the contracts specify
- cli.md's Marks: `assignee`, whose value is an identity written as a
  mention, never a harness alone, kept without `@`, and `due`, a time,
  RFC 3339 or `+DURATION`, kept as an RFC 3339 time to the second in the
  server's offset, a past one allowed, at most one per post;
- cli.md's Assignments: finished (`status:done` or `status:dropped`, or a
  resolved thread), overdue, and which readers an `assignee` names, as a
  mention of its value would;
- cli.md's Board events: a reply to a post with an `assignee` that names
  `R` is for `R`; a new version of such a post concerns `R`; rule 4, an
  assignment; rule 5, overdue work, once per `due` mark, within about a
  minute of its time or once the server runs again, nothing for a `due`
  given after its time, ended before it, or whose work is finished; their
  `WHAT`, `assigned to ASSIGNEE by GIVER` and `overdue since TIME`, the
  overdue event's line of assignees, and its `agora status` command;
  imports and changes taken back give no assignments; `<message>`'s
  `version` for these events;
- cli.md's `agora status [ID] [--mine | --assignee HARNESS/SESSION] [--all]`
  and `<status>`;
- http.md's `GET /api/boards/BOARD/status`;
- web.md's `/b/BOARD/status`, linked from every board page as Work;
- explore.md: the map neither shows `assignee` nor `due` nor lists them as
  without effect, and an import keeps a post's `due` as its `status`;
- schema version 10: `marks_one` holds `due`, and `due_told` keeps the
  `due` marks whose time the server handled.

Changed tests, for the schema's version: `internal/store`'s
`TestUpgradeFromV05`, `TestUpgradeFromV06`, `TestUpgradeFromV07`,
`TestUpgradeFromV073`, and `TestUpgradeFromV080` expect version 10.

Decisions beyond the issue:
- The issue's `assignee:@NAME` takes any identity that a mention takes,
  `HARNESS/NAME` or `HARNESS/SESSION-PREFIX`, never a whole harness, and
  needn't exist, as mentions needn't: `agora status` shows an assignee that
  never acted as inactive, which shows a typo.
- An assignment says an event to the assignee (rule 4), and a reply to or a
  version of an assigned post reaches it, so that handing work over needs
  no message in the room.
- The issue's two events at `due`, to the assignees and, past due, to the
  setter, are one event at the `due`'s time, for both, only when the work
  isn't finished then. There is no reminder before the time, nor a repeat.
- Finished is `status:done`, `status:dropped`, or a resolved thread; the
  map's `status` mark keeps its meaning.
- A `due` in the past is allowed, and is overdue at once, saying no event.
- `agora status` lists the unfinished assigned or due posts by `due`,
  `--all` adding the finished ones; `--mine` for the command's reader.
- Last activity is a reader's latest post, edit, or message in a room
  bound to the board said by a member whose reader it is, not presence.
- Imports and `explore undo` give no assignment events; export and import
  carry `assignee` and `due` as other marks.

Follow-ups: 0136 implements it. 0137/0138: P4, a room's roster check and
lifecycle.
