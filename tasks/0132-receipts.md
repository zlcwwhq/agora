# 0132 Delivery receipts, and context shown once

Goal: implement 0131's delivery receipts and context shown once: the
server keeps each member's receipts and failing streak, tells the authors
of what wasn't delivered by messages of its own, and answers a message's
receipts; join and the daemon probe the harness once joined and report each
delivery's result; `agora room say --await` waits for the receipts; and a
delivery's `Earlier:` never repeats what an earlier one showed.

Paths: `internal/post/`, `internal/room/`, `internal/store/`,
`internal/server/`, `internal/client/`, `internal/daemon/`,
`internal/cli/`, `README.md`, `tasks/0132-receipts.md`.

Acceptance:
- `internal/post`: rooms refuse the harness `agora`; `<message>` has
  `kind`, `board`, `post`, and `version`, and `Server` says whether the
  server said it; `<member>` has `all`, `delivered`, `undeliverable`, and
  `failure`; `FailedRequest`, `Receipts`, and `Receipt`; `OneLine` keeps
  an error as the server does; `ForMember` gives a message of the server's
  to the members that its mentions name exactly, with `--all` or without.
- `internal/room`: the envelope's first line says `and from agora` when it
  holds a message of the server's, and its last line says that the
  server's messages need no answer when its new messages are all the
  server's (`ServerOnly`); `Probe` is the probe's envelope.
- `internal/store`: a new member keeps the cursor that it joined with
  (`start`); each request for unread messages keeps whether it asked for
  every one (`takes_all`); the context is after the cursor, once the cursor
  moved past `start`, and never the server's messages; `Seen` records the
  delivery's time and ends a failing streak, telling each author told
  that the member takes deliveries again; `Failed` checks and records a
  failure and tells the authors of the messages that reach the member
  through a mention, once per streak, at once for the probe's and else
  once the streak is 30 seconds old; `Say` tells at once the author of a
  message to a member whose failure is the probe's; a takeover clears the
  receipts and the authors told; `Receipts` answers a message's receipts,
  waiting while one is pending. The notices are said as `agora/delivery`,
  mentioning the author when it is a member of exactly its name.
- `internal/server`: `POST /api/rooms/ROOM/failed`, and
  `GET /api/rooms/ROOM/messages/ID/receipts?wait=S`, held as other waits;
  the room's page shows each member's last delivery and failure, and since
  when an undeliverable one fails.
- `internal/client`: `Failed`, and `Receipts`, whose timeout grows by the
  wait.
- `internal/daemon`: a `join` request takes `probe`, and the daemon then
  delivers the probe, within 45 seconds, before it keeps the join, keeping
  nothing when the harness refuses it, which `RefusedError.ProbeRefused`
  says; `HandProbed` waits a minute for the answer.
- `internal/cli`: `room join` refuses a Claude Code subagent's inbox,
  delivers the probe, without `--resume`, unless `--no-probe` or
  `--deliver print`, failing with status 1 when the harness refuses it,
  and going on without one for a Claude Code session that isn't running;
  it reports each delivery's failure, best-effort, and holds an answer of
  the server's messages only for about 10 seconds of quiet, 60 at most;
  the daemon's joins do the same, and `--detach` asks the daemon for the
  probe. `room say --await[=SECONDS]` prints the receipts and exits 0, 3,
  or 4, and 1 for a server that keeps none; `room who` shows the receipts.
- `README.md`: the probe, `--no-probe`, the subagent check, receipts,
  `--await`, the notices, and the context shown once.
- `make verify` passes.

Changed tests, for behaviour that 0131 changed:
- `internal/store`: `TestRoomUnread` expects no context from before the
  cursor once it moved, as context is shown once.
- `internal/cli`: `TestJoinLoop`'s third delivery no longer repeats #1 as
  context. The tests of delivery, `TestDaemonCmd`, `TestDetachCodex`,
  `TestDetachClaude`, `TestDetachReplace`, `TestDetachTwins`,
  `TestDetachAgy`, `TestJoinIntoOwnInbox`, `TestJoinQueuesToCodex`,
  `TestJoinCodexFails`, `TestJoinSendsToAntigravity`,
  `TestJoinAntigravityFails`, and `TestAntigravityJoinCommandErrorsAndExe`,
  join with `--no-probe`, as their harnesses now take the probe first.
- `internal/server`: `TestRoomPagesOnlyRead` reads the members after its
  own request for every unread message, and checks that `<member>`'s
  `all` keeps it.

Tests, which fail on 0131's commit:
- `internal/post`: `TestForMemberServer`, `TestOneLine`.
- `internal/room`: `TestEnvelopeFromAgora`, `TestProbe`.
- `internal/store`: `TestFailedValidation`, `TestFailedRecordsAndOneLine`,
  `TestDeliveryNotices` (the 30 seconds, grouping per author, an author
  that isn't a member, once per streak, the notices' recipients and
  context, the streak's end), `TestProbeNotices` (at once, for messages
  said later, a takeover), `TestProbeSucceeded`, `TestContextOnce`,
  `TestRoomsRefuseAgora`, `TestReceipts`, `TestUpgradeFromV092`, with
  `testdata/schema-8.sql`, agora v0.9.2's schema.
- `internal/server`: `TestAPIReceipts`, `TestRoomPageReceipts`.
- `internal/daemon`: `TestProbeRequests`, `TestDaemonProbe`.
- `internal/cli`: `TestJoinProbe`, `TestJoinProbeRefused`,
  `TestJoinReportsFailure`, `TestSayAwait`, `TestSayAwaitOldServer`,
  `TestJoinHoldsServerMessages`, `TestJoinRefusesSubagentSeat`,
  `TestDetachProbe`.

Follow-ups: 0133 votes on a version; 0134 board events in rooms, which
says its events with `sayServer` and handles them in `Seen`.
