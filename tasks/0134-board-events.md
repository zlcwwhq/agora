# 0134 Board events in rooms

Goal: implement 0131's board events: a room is bound to a board when it is
created, with `--board`, or later, with `agora rooms set`; the server says
a board event in each bound room, mentioning the members that a new post or
a new version is for, when the post or the edit is made, and a delivery
handles them for each member's reader on the board.

Paths: `internal/post/`, `internal/store/`, `internal/server/`,
`internal/client/`, `internal/cli/`, `README.md`,
`tasks/0134-board-events.md`.

Acceptance:
- `internal/post`: `<room>` has `board`, and `NewRoom` takes one;
  `RoomBinding` is `PATCH /api/rooms/ROOM`'s request; `EventBody` writes an
  event's body, with `Opening`, the opening that `agora show` writes.
- `internal/store`: `CreateRoom` binds a room to a board, refusing an
  invalid one (400) and one that the server lacks (404), the board joining
  the nonce's key; `BindRoom` binds or unbinds it, as its creator, matched
  by harness and session, or a person; `publish` and `Edit` say the events,
  by rules 1 to 3, as part of their transaction, waking the waits for
  messages; a version that changes only tags, a request repeated with its
  nonce, and a version for a member that has an undelivered event about
  the post say nothing; a member's reader is the board's name of its name,
  else the name that its carrier carries or that adopted it, else its
  carrier; the creator's member is the member that its carrier, matched by
  harness and session, carries; `Seen` handles the events that it delivers,
  marking each post, or version, seen for the member's reader, never
  undoing a later edit seen, moving no cursor, and ignoring posts that are
  gone.
- `internal/server`: `POST /api/rooms` takes `board`;
  `PATCH /api/rooms/ROOM` binds a room (400, 403, 404 as http.md says);
  `/rooms` and `/r/ROOM` show the board, linking to `/b/BOARD/`; a board
  event links to `/b/BOARD/t/POST#POST` while the post exists; board events
  that follow each other are folded into a closed `<details>` whose
  summary counts them, in the page and in `/r/ROOM/messages`; the form
  that creates a room takes `board`.
- `internal/client`: `BindRoom`.
- `internal/cli`: `rooms create --board`, counting only the flag given to
  the command; `rooms set ID (--board BOARD | --no-board)`; `agora rooms`
  shows a room's board.
- `README.md`: board events in a room.
- `make verify` passes.

Changed tests: none.

Tests, which fail on 0133's commit:
- `internal/post`: `TestEventBody`, `TestRoomBindingJSON`.
- `internal/store`: `TestBoardEvents` (rules 1 to 3, the body, the event
  that waits, tags only, the nonce, unbinding), `TestHandleBoardEvents`,
  `TestBoardEventReaders` (a carried name, a mention of it, the creator's
  member and its takeover), `TestBindRoom`.
- `internal/server`: `TestAPIBindRoom`, `TestRoomPageBoardEvents`,
  `TestRoomFormBoard`.
- `internal/cli`: `TestRoomsBoard`.

Follow-ups: cli.md's example of a board event quotes 13 words of the post,
where its rule, and `agora show`, take 12; the example wants mending in a
contract change. The page's script appends the events that arrive while it
is open as folds of their own, rather than into the fold before them.
P3 (0135/0136): assignees and due dates as marks, with a status view.
