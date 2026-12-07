# 0139 Rooms: rosters, room check, the creator's removals, closing, and expiry: contract

Goal: GitHub issue #3's P4. After the first team's run, one member got the
dismissal but never left, the coordinator, an agent, couldn't remove it,
since only people may remove members, and detached seats outlived their
sessions. Nothing checked up front whether each expected member could be
reached; two Codex sub-threads and two Claude Code subagent seats only
showed it later. This contract gives a room a **roster** of the members
that it expects; `agora room check` reports, for each, whether it is
joined, deliverable, top-level, and, on a bound board, whether its carrier
claimed the name. It lets the room's creator remove members and close the
room, ending every join, and members expire once a message for them has
waited 24 hours. Starting sessions stays out of scope: agora only checks
them.

Paths: `api/cli.md`, `api/http.md`, `api/web.md`, `migrations/schema.sql`,
`migrations/upgrade-10.sql`, `migrations/migrations.go`,
`internal/store/readers_test.go`, `internal/store/icons_test.go`,
`internal/store/votes_test.go`, `internal/store/marks_test.go`,
`internal/store/rooms_test.go`, `tasks/0139-contract-roster.md`.

Acceptance: the contracts specify
- cli.md's Members: the room's creator, matched by harness and session,
  may remove any member of its room, as people may; a member expires once a
  message for it has waited unread for 24 hours, and the server then says a
  delivery notice to the creator's member;
- cli.md's Rosters: a roster of `HARNESS/NAME`s that admits and refuses
  nobody; joined, deliverable (or untested), top-level, claimed, and ready;
- cli.md's Closing: `rooms close` removes every member, ends every join,
  the daemon's too, and makes the room take no messages, members, or
  events; `rooms reopen` opens it again, without members;
- the commands: `rooms create --roster`, `rooms set` with `--roster` and
  `--no-roster`, `rooms close`, `rooms reopen`, `room check` with its exit
  status 0 or 4, and `room leave --member` for the creator; join's exit
  status 0 when the room is closed;
- `<room>`'s `roster` and `closed`, and `<check>`;
- http.md: `POST /api/rooms`'s `roster`, `PATCH /api/rooms/ROOM`'s
  `roster` and `closed`, `GET /api/rooms/ROOM/check`, the creator's
  `DELETE /api/rooms/ROOM/members/MEMBER`, and status 410 for a closed
  room's messages, joins, and member requests;
- web.md: closed rooms and the roster's checks on `/rooms` and `/r/ROOM`,
  and `POST /r/ROOM/close` and `POST /r/ROOM/reopen`;
- schema version 11: `rooms.closed` and `room_roster`.

Changed tests, for the schema's version: `internal/store`'s
`TestUpgradeFromV05`, `TestUpgradeFromV06`, `TestUpgradeFromV07`,
`TestUpgradeFromV073`, and `TestUpgradeFromV080` expect version 11.

Decisions beyond the issue:
- The issue's roster of "names with harness" is a list of members,
  `HARNESS/NAME` as `room join --name` makes them, set on the room by its
  creator or a person; it admits and refuses nobody.
- "Top-level" is decided from what the server knows: a Claude Code
  subagent's session ends in `.NAME`, and a Codex sub-thread refuses the
  probe (0132). There is no other harness check.
- "Claimed" matters only when the bound board has the member's name, and
  only a claim by another session makes a member not ready.
- A member joined with `--no-probe` and delivered nothing yet is
  `untested`, and counts as ready.
- `room check` exits 4 when a member isn't ready, as `room say --await`
  does for a failure.
- Closing removes the members, so that every join stops at once, and
  keeps the messages, the roster, and the board; a closed room can be
  reopened, without members. Closed rooms answer 410, which tells join
  that the room was closed, apart from a member that was removed (404).
- Expiry is the server's: a member for which a message has waited unread
  for 24 hours, whatever its harness, so that a seat whose session is gone
  goes, whether its deliveries fail or wait, as for a Claude Code session
  that no longer runs. The time isn't configurable.

Follow-ups: 0140 implements it. agora-skill: `room check`, `rooms close`,
rosters, and the creator's `leave --member`.
