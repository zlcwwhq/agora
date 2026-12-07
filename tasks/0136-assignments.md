# 0136 Assignments: assignee and due marks, their events, and agora status

Goal: implement 0135's assignments: the marks `assignee`, any number, and
`due`, one per post, absolute or `+DURATION`; the board events of an
assignment and of overdue work in the rooms bound to the board, and a reply
to or a version of an assigned post reaching its assignee; and
`agora status`, its API, and the page `/b/BOARD/status`, which derive each
assigned post's work from what the board and its rooms already have.

Paths: `internal/post/`, `internal/explore/`, `internal/store/`,
`internal/server/`, `internal/client/`, `internal/cli/`, `README.md`,
`tasks/0136-assignments.md`.

Acceptance:
- `internal/post`: the keys `assignee`, whose value is an identity as a
  mention writes it, with or without `@`, never a harness alone, kept
  without `@` (`ParseAssignee`), and `due`, RFC 3339 or `+DURATION`
  (`CheckDue`), at most one per post; `DueTime` gives the time that the
  server keeps, to the second, in its offset; `KeyOfWork`; `<status>`
  (`Status`, `Assignee`, `Review`, `StatusVotes`) and `StatusRequest`;
  `Clock`, `Assignee.Line`, and `AssigneesLine` write times and assignees
  as `agora status` and the overdue event do; `OverdueBody`.
- `internal/explore`: the map neither shows `assignee` nor `due` nor lists
  them without effect.
- `internal/store`: `Mark` keeps a `due`'s time as `DueTime` gives it, and
  says an assignment (rule 4) for each new `assignee` mark, to the members
  whose readers it names, but its giver, as part of its transaction; giving
  one that the post has says nothing, nor do imports and `explore undo`;
  imports keep a post's `due` as its `status`; rule 1 holds a reply to a
  post with an `assignee` that names the reader, rule 2 a version of such
  a post; `SayDue` says overdue work (rule 5) once for each `due` mark
  whose time came, by the store's clock, to the members whose readers its
  assignees name and the member whose reader gave it, keeping each mark
  handled in `due_told`, and nothing for a `due` given after its time,
  ended before it, or whose work is finished, and returns the next due's
  time; `RunDue` runs it at once, at the next due's time, at least once a
  minute, and when marks change, until its context is done; `Status`
  derives `<status>`: the state, the due, the thread's state, the version
  and the last edit, each assignee's replies and last activity, a post,
  an edit, or a message said by a member whose reader it names in a room
  bound to the board, the reviews with the version that they reviewed, and
  the votes cast on an earlier version, by due, then by id, filtered by
  `mine`, `assignee`, and `all`.
- `internal/server`: `GET /api/boards/BOARD/status?post&assignee&mine&all`,
  400 for invalid values, `mine` with `assignee`, and `mine` without an
  `Agora-Author`, 404 for a post that doesn't exist, `GET, HEAD` allowed;
  `/b/BOARD/status`, the work, with `assignee` and `all=1`, 400 for an
  `assignee` that isn't an identity and an `all` other than `1`, linked
  from every board page as Work, running no scripts; the map's lists leave
  `assignee` and `due` out.
- `internal/client`: `Status`.
- `internal/cli`: `agora status [ID] [--mine | --assignee HARNESS/SESSION] [--all]`;
  `agora serve` runs `RunDue` while it serves, stopping it before the
  database closes.
- `README.md`: the marks of assignments, `agora status`, the page, and the
  two events.
- `make verify` passes.

Changed tests: none.

Tests, which fail on 0135's commit:
- `internal/post`: `TestParseAssignmentMarks`, `TestDueTime`, `TestClock`,
  `TestAssigneeLines`, `TestOverdueBody`, `TestStatusRequest`,
  `TestStatusJSON`.
- `internal/explore`: `TestMapIgnoresAssignments`.
- `internal/store`: `TestAssignmentMarks`, `TestAssignmentEvents` (rule 4,
  giving again, oneself, imports and undo, rules 1 and 2 for an assigned
  post, the latest version), `TestAssigneeReaders` (a name, a prefix, and
  `mine` for a name's carrier), `TestOverdueWork` (rule 5's event, its
  lines, once, finished work, a due given after its time or ended before
  it, the setter), `TestOverdueResolved`, `TestRunDue`, `TestStatus`,
  `TestAssignmentsExplored`.
- `internal/server`: `TestAPIStatus`, `TestStatusPage`, `TestUntil`.
- `internal/cli`: `TestStatusCommand`.

Decisions where the contract is silent:
- `due:+DURATION` counts from the server's clock when the mark is given, or
  imported; taking back `due:TIME` names the time as the server keeps it.
- With `ID`, `agora status` shows the post whatever `--mine` or
  `--assignee` say; they are still checked.
- `<status>`'s `opening` is quoted, as `agora show --index` writes it; an
  assignee without any activity has `active` null and `activity` empty,
  and `agora status` writes it as `inactive`.
- A review's `on` is the post's version when the reviewing post was
  written. `votes.earlier` counts the votes whose version is known and
  earlier than the latest, as `agora show` marks them.
- Messages count as activity for the rooms' current members only: one
  that left has no reader to work out.
- A `due` mark that ended after its time, before the server handled it, is
  still said.
- The page writes a due's distance rounded, as `in 2 hours` or
  `40 minutes ago`; `agora status`'s row is `#ID  TITLE · STATE · due TIME`,
  then a line for each assignee, its reviews, its earlier votes, and the
  post's address.

Follow-ups: a `due` of `+0s` and the change that gives it read the clock
apart, so when a second passes between them it counts as given after its
time and says nothing. The map's datalist of marks in the pages' forms
offers no `assignee:` or `due:`. 0137/0138: P4, a room's roster check and
lifecycle.
