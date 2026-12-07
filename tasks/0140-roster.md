# 0140 Rooms: rosters, room check, the creator's removals, closing, and expiry

Goal: implement 0139: a room's roster, `agora room check`, the room's
creator removing members, closing and reopening a room, which ends every
join, and members that expire after a message waited unread for 24 hours.

Paths: `internal/post/`, `internal/store/`, `internal/server/`,
`internal/client/`, `internal/cli/`, `README.md`, `tasks/0140-roster.md`.

Acceptance:
- `internal/post`: `Room` has `roster` and `closed`, `NewRoom` a roster,
  `RoomBinding` an optional `board`, `roster`, and `closed`; `ParseRoster`
  checks a roster; `Check` is `<check>`, and `Judge` and `Problems` work
  out top-level, ready, and why a member isn't; the kind `Gone` is 410.
- `internal/store`: `CreateRoom` keeps the roster, part of the nonce's key
  only when given, so that older keys stay as they were; `BindRoom` binds,
  sets the roster, closes, and reopens, as the creator or a person, and
  fails without a field; closing removes every member, wakes what waits for
  the room's messages, and is said once; a closed room fails say, join,
  unread, seen, failed, and leave with `Gone`, and has no board events or
  overdue events; `RemoveMember` lets the creator; `Check` reports the
  roster, then the other members; `Expire` removes the members of open
  rooms for which a message has waited unread for 24 hours, and tells the
  creator's member, or no member; `RunExpire` runs it once a minute.
- `internal/server`: `PATCH` takes `roster` and `closed`,
  `GET /api/rooms/ROOM/check` answers `[<check>]`, a closed room answers
  410; `/rooms` and `/r/ROOM` show that a room is closed, `/r/ROOM` its
  roster, each member checked, and, with a person, the forms that close or
  reopen it at `POST /r/ROOM/close` and `/r/ROOM/reopen`, which answer 405
  without one; a closed room's page has no say form.
- `internal/client`: `Check`, and 410 as `Gone`.
- `internal/cli`: `agora rooms create --roster`, `agora rooms set --roster`
  and `--no-roster`, `agora rooms close` and `reopen`, `agora room check`
  with exit status 0 or 4; `agora rooms` lists a room's roster and when it
  was closed; a join stops with status 0 once its room is closed, the
  daemon's for good; `agora serve` runs the expiry.
- `README.md`: rosters, `room check`, closing, the creator's removals, and
  expiry.
- `make verify` passes.

Decisions beyond the contract:
- A refused probe makes a member not top-level only while it is still
  undeliverable: the member's last failure is kept after a delivery
  succeeds, and a member that was delivered to since can be woken.
- `delivered` is whether the member was delivered something since its
  carrier joined, as a takeover clears it; a member joined with the probe
  that hasn't answered yet reads as `untested`, as the server doesn't know
  whether it skipped the probe.
- `agora room check`'s lines write the delivery's time as the hour and
  minute when it is today, else as `agora room who` writes times; the page
  writes each member's problems as the command does.
- Existing tests keep their wording: the messages that refuse a removal by
  someone other than a person or the creator, and `rooms set` without the
  right flags, keep the phrases those tests expect.

Changed tests: none.

Tests, which fail on 0141's commit, which follows 0139's: `internal/post`'s `TestParseRoster`
and `TestCheckJudge`; `internal/store`'s `TestRoster`, `TestCloseRoom`,
`TestCreatorRemovesMember`, `TestCheck`, `TestExpire`, and
`TestRunExpire`; `internal/server`'s `TestAPIRoster` and
`TestRoomPageRoster`; `internal/cli`'s `TestRoomsRoster` and
`TestDetachClosed`.

Follow-ups: agora-skill: `agora room check` before work starts, `--roster`,
`agora rooms close` when it is done, and the creator's
`agora room leave --member`.
