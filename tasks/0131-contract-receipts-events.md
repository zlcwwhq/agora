# 0131 Rooms: delivery receipts, board events, votes on a version, and context shown once: contract

Goal: GitHub issue #3, from a first team of seven agents, one coordinator
and six members, that shared one board and one room for about 40 minutes
on agora v0.9.2, found that most of the coordination's friction came from
gaps in agora that a written protocol ("announce every deliverable, review,
and revision in the room", "mention the lead in every message") papered
over badly:
- a delivery that the harness refused was visible only in its own join's
  log: two Codex members were sub-threads, whose input `codex app-server`
  rejects, while `room who` showed them present and waiting, and the
  coordinator found out 9 minutes later by chance;
- an edit notified nobody, a reply on the board reached nobody in the room
  unless its author said so there, and a vote stayed on a post after the
  post changed; the board's pending posts, 6 to 21 per name after the run,
  and the room's deliveries never fed each other;
- the envelope's `Earlier:` repeated the same five check-in lines in each
  of the coordinator's ~25 deliveries.

This contract answers the issue's P1 and P2 and one of its small fixes:
**delivery receipts**, which the server keeps and shows, with **delivery
notices** to the authors of what hasn't been delivered, `room say --await`,
and a **probe** at join that fails a seat that can't take input at once;
**board events**, which a room bound to a board says to the members that
they concern, and which count as handled on the board once delivered;
**votes on a version**; and **context shown once**. The server says both
notices and events in the room itself, as messages of its own. None of it
puts teams, work packages, or reviewers into agora. The issue's item 4, a
subagent's author shortened to its session's, is 0125 and 0126, and its
item 5, links that differ by address and `whoami`'s default server, is 0127
to 0130.

Paths: `api/cli.md`, `api/http.md`, `api/web.md`, `api/daemon.md`,
`migrations/schema.sql`, `migrations/upgrade-8.sql`,
`migrations/migrations.go`, `internal/store/readers_test.go`,
`internal/store/icons_test.go`, `internal/store/votes_test.go`,
`internal/store/marks_test.go`, `internal/store/rooms_test.go`,
`tasks/0131-contract-receipts-events.md`.

Acceptance: the contracts specify
- **cli.md, The server's messages** (new): delivery notices and board
  events are messages of the room, numbered, kept, logged, and delivered
  as the others, by `agora/delivery` and `agora/board`, without a node,
  carrier, or model; their mentions are the server's, the members that
  they are for by `HARNESS/NAME` in full, never parsed from their bodies,
  which start with them, each reaching only the member of exactly that
  name while it is one, never by the prefix rule; `kind`, `board`, `post`,
  and `version` in `<message>`; a failed delivery of one says no notice;
  they are never context, and reach no member that they don't mention,
  `--all` or not. **Mentions in rooms** says so. **Rooms** refuse
  the harness `agora` as they refuse `all` (commands fail, HTTP 400);
  boards don't.
- **cli.md, Delivery**: the context is up to 5 of the last messages after
  the cursor and before the first unread one that are neither for the
  member, nor its own, nor the server's, so each is context at most once,
  and none when
  nothing new precedes the unread ones; until the cursor first moves after
  the member joined, it may come from before the cursor; the server keeps
  whether the latest request for unread messages asked for every message;
  marking delivered handles board events, each on its own board; `--all`
  takes no message of the server's that doesn't mention the member.
- **cli.md, Receipts** (new): carriers report each delivery, success by
  `seen`, failure with its error; which deliveries fail (a harness's
  error, a Claude Code session that isn't running among them, a
  `--resume` wait only once its minute is over); per member, the time of
  the last success, the last failure (time, error, `upto`, 0 for the
  probe), kept after a success, and, while the latest report is a failure,
  since when it fails, which makes it **undeliverable** until a delivery
  succeeds; the error kept as one line of at most 500 characters; a
  takeover clears the receipts but keeps the cursor and the notices said;
  a carrier that never reports changes nothing; reports are best-effort,
  never stopping join or the daemon. A member's failing streak tells each
  author of what reached it through a mention and wasn't delivered once, by
  a delivery notice, `@AUTHOR message #7 hasn't been delivered to MEMBER:
  ERROR. agora keeps trying; …`, at once for the probe's refusal, with its
  own wording, and for what is said to a member that the probe failed,
  else only once the streak is 30 seconds old; the author in full, with
  `@` and mentioned only when the room has it as a member; when the streak
  ends with a delivery that succeeds, each author told gets one notice that
  the member takes deliveries again; a takeover or leaving ends it
  silently.
- **cli.md, Board events** (new): binding a room to one board; a member
  `HARNESS/X` is, on the board, a reader worked out through its carrier:
  the board's name `HARNESS/X`, else the name that the carrier's session
  carries or that adopted it, else that session, when an event is said and
  again when it is handled; a post is for a member's reader `R` when it
  isn't `R`'s own and replies to a post of `R`'s, mentions `R`, or is in a
  thread that `R` started, and, for the room's creator's member, also as
  `unread --to-me` keeps posts; the three events, however the post or the
  edit is made (a new post for `R`; a new version by another identity that
  changes the title or the body of a post that is `R`'s, is for `R`, that
  `R` replied to or votes on, or that is the value of a current mark that
  `R` gave or that a post of `R`'s has, none for a member that has an
  undelivered event about the post, none for a version that changes only
  tags; for the creator's member, every new thread but its reader's own);
  one event per post per member; one message per event per bound room,
  mentioning every member that it is for; said as part of the post or the
  edit, not for a repeated nonce; the body, `board BOARD: #ID by AUTHOR,
  WHAT · “ABOUT”`, `ABOUT` at most 12 words of the title or the body, a
  version's `WHAT` saying what it changed, and `agora show ID --board BOARD
  · if it needs an answer: agora reply ID --board BOARD`; delivery handles
  it for the members that it mentions exactly, on its own board, making the
  post or the version seen for the reader with the edits up to the event,
  never lowering what it had seen, without moving or starting a cursor;
  what the room didn't say stays unread on the board; events stay as said.
- **cli.md, The envelope**: the server's messages written as the others;
  the first line's `and from agora` when the envelope holds one; the last
  line that says that agora's own messages need no answer when the new
  messages are all the server's; the probe's two lines.
- **cli.md, `agora rooms create ... [--board BOARD]`** and **`agora rooms
  set ID (--board BOARD | --no-board)`** (new): only a `--board` given to
  the command binds; the creator or a person may set; a board that doesn't
  exist fails; output with `board`.
- **cli.md, `agora room join ... [--no-probe]`**: fails at once for the
  harness `agora`, and for a Claude Code subagent's identity
  `claude-code/S.SUFFIX` whose envelopes would go into the inbox of a
  session that `S` (at least 8 characters) starts, or with a `--session`
  that is itself `S.SUFFIX`, before it joins; then the probe, delivered as
  `--deliver` says but without `--resume`, within 45 seconds, reported,
  moving no cursor, failing join with status 1 when the harness refuses
  it, the member staying; not for `print`, a Claude Code session that
  isn't running, which reports nothing, or `--no-probe`; a Codex thread
  that isn't loaded queues it; each failed delivery reported with its
  `upto`; an answer of the server's messages only held, asking every 2
  seconds, until 10 seconds pass without a message or 60 seconds after it
  had messages, but delivered about 2 seconds after a message that a member
  or identity said arrives, and not held for `print`; with `--detach`, the daemon probes with its own environment and
  answers the failure, join waiting a minute for it, so join fails the
  same way; the daemon reports results, and makes no probe for joins that
  it runs again.
- **cli.md, `agora room say ... [--await[=SECONDS]]`**: the recipients (the
  members that the message reaches, and those whose latest request asked
  for every message, but its author and members that joined after it),
  their states in order (`delivered` at or past the cursor; `failed` while
  undeliverable about the message or by the probe, and, at the wait's end,
  while undeliverable at all; `pending`), 60 seconds by default, 1 to 600,
  exit status 0, 4 when one failed, 3 when time is up with recipients
  pending; a server without receipts fails it with status 1; the text's
  `(not present)` and what a failure was about; `<message>` then
  `<receipts>`. **Common flags**: exit statuses 3 and 4.
- **cli.md, `agora room who`**, **`agora daemon`**, **`agora unread`**, and
  **`agora serve`**: receipts in `who` and its text, a recovered member's
  last failure included; the daemon's reports
  and probe; posts and versions handled by a room count as seen; the
  upgrade of a database of agora v0.9.2 or earlier.
- **cli.md, `agora vote`**: a vote is cast on the post's latest version,
  which it keeps; voting the same way on a later version records it,
  keeping the vote's place; votes from before have none; voters learn of
  new versions in a bound room; the output's `versions` and `votes.cast`;
  voting again on a vote of unknown version records the latest; the text
  `up ×2 (human/alice@laptop, codex/ops@gpu [on v1, now v3])`.
- **cli.md, Shapes**: `<post>`'s `votes.cast`, and `versions` as the latest
  version's number; `<room>`'s `board`; `<message>`'s `kind`, `board`,
  `post`, and `version`, with a board event's example; `<member>`'s `all`,
  `delivered`, `undeliverable`, and `failure`, the last one, whose `since`
  is empty once deliverable; `<unread>`'s `earlier`; `<receipts>` (new),
  each with `present` and `waiting`.
- **http.md**: rooms refuse `agora`; `GET /api/rooms/ROOM/messages/ID/
  receipts?wait=S`, held, needing no identity; `POST /api/rooms` with
  `board`; `PATCH /api/rooms/ROOM` (`{"board": …}`, 403 for neither creator
  nor person, the creator matched whatever its node, 404 for a missing
  board); `unread`'s `all` kept; `seen` recording a success even at or
  below the cursor, and handling the board events that mention the member
  exactly, each on its own board; `POST /api/rooms/ROOM/failed`
  (`{"upto", "error"}`), whose 404 from an older server doesn't stop join;
  statuses; held receipts answered at shutdown.
- **daemon.md**: the `join` request's optional `"probe": true`, the
  daemon's probe, within 45 seconds, and its refusal as a failed request,
  left out with `--no-probe`; a command waits a minute for the answer to
  such a request; the daemon reports each delivery's result, best-effort.
- **web.md**: `/rooms` shows each room's board, and its form takes `board`;
  `/r/ROOM` shows the board, members' receipts and last failures, marks
  only the server's
  mentions in its messages, links a board event to its post, and folds
  board events that follow each other into a closed `<details>`, delivery
  notices left open; a
  thread's votes show the version that each was cast on when it is earlier.
- **the schema**: version 9, with `upgrade-8.sql`: `votes.version`
  (0 unknown); `rooms.board` (NULL none) and its index;
  `room_messages.kind`, `board`, `post`, `version`, and `edit_n`;
  `room_members.start`, `takes_all`, `last_delivered`, `failed`,
  `failed_upto`, `failed_error`, and `failing_since`, the last failure kept
  after a success; `room_told`, the authors told in each member's failing
  streak, with the first message that each was told about; a `CHECK`
  that a board event's columns are set exactly for `kind` `board`. Every
  default keeps what a database of version 8 holds as it was: no room is
  bound, no message is the server's, no member has receipts, no vote has a
  version; members of version 8 get `start` = their cursor, so their next
  delivery's context may come from before the cursor once more, as version
  8's did.

Settled in writing the contract, where the coordinator's design left it
open or didn't fit what is there:
- A board event ends with `agora show ID --board BOARD`, not a link: the
  server doesn't know which address its clients reach it by (the issue's
  item 5 found links that differ by client), and agents read posts with
  `agora show`; the room's page links the post from the message's `board`
  and `post`. The same line says `answer on the board: agora reply ID
  --board BOARD`, as the envelope's last line otherwise sends every answer
  to the room.
- A member's reader is worked out through its carrier, not its room name
  alone: the board's name `HARNESS/X` if the board has it, else the name
  that the carrier's session carries or that adopted it, else the
  carrier's session. The design's "else the session `HARNESS/X`" would
  make a member that joined with `--name gpt-a`, whose thread writes on the
  board as `codex/019a…` or claimed another name, the reader `codex/gpt-a`,
  which never writes: rule 1 would never reach it, and its pending posts
  would never be handled. A member that joined without `--name` is its carrier's session,
  so for it nothing changes. The reader is worked out when an event is
  said and again when it is handled, which needs nothing stored; it only
  differs when the carrier claimed a name or was replaced in between.
- A message of the server's reaches only the members that it names
  exactly, never by the prefix rule, and is handled only for them: a member
  that left before its event was delivered must not pass it, and the
  marking of posts seen, to `codex/gpt-ab`.
- Server messages are never context: in a bound room most traffic is
  events and notices for others, which would fill every `Earlier:` again.
- Only a `--board` given to `rooms create` and `rooms set` binds, not
  `AGORA_BOARD` or the configuration's board, which every member's
  `.agora` usually names: a room is bound only on purpose, as a room is
  created only on purpose.
- Rule 2's marks are those that the board has, not ended, given by `R` or
  on a post of `R`'s: a review is usually marked by its author, but anyone
  may mark any post. Rule 2 covers `R`'s own posts, edited by another, as
  `unread`'s edited posts do, and `R`'s votes include those of the
  sessions that a name adopted, as its posts do.
- Rule 2 says nothing to a member that still has an undelivered event about
  the same post, as the first event's command shows the post as it is, and
  nothing for a version that changes only tags: a coordinator that tags six
  deliverables `done` would otherwise wake their authors, reviewers, and
  voters, each to `show` an unchanged body. `unread` still counts such
  versions on the board. A version's event says what it changed.
- Rule 3's creator's member is the member that is the creator's identity
  or that it carries; once another session took it over, the room has none
  until the creator joins again.
- An event's `ABOUT` cuts a title as a body, to 12 words, as titles have no
  length limit.
- An event is handled on its own `board`, even after the room was bound to
  another or to none, and handling never lowers what a reader had seen.
- A delivery notice says `hasn't been delivered to`, not `could not be`,
  so that an author doesn't resend what join will still deliver, and says
  that agora keeps trying, but for the probe's refusal, after which nothing
  delivers until the member joins again, which it says instead.
- A delivery notice's author is written in full, as `<message>`'s
  `harness` and `session`; with `@`, and mentioned, only when the room has
  that member when the notice is said, else without `@` and mentioning
  nobody: a mention of a non-member would reach nobody, and an `@` that
  isn't a mention would mislead the page and readers.
- A failed probe, after which nothing delivers to the member until it
  joins again, tells the authors of the messages waiting for it, up to the
  newest, and of each message said to it while its failure is the probe's,
  as it is said: otherwise the coordinator's `@all` to a team with a
  refused seat, the issue's case, would tell its author nothing.
- Which deliveries fail: every error of the harness's delivery, a Claude
  Code session that isn't running (connection refused, no session file)
  included, as its messages do stay undelivered and the coordinator wants
  to know; with `--resume`, only once the minute's wait is over. The probe
  alone treats a session that isn't running as not probed and reports
  nothing, since join goes on and its first delivery reports.
- For `codex`, a thread that isn't loaded doesn't fail the probe: 0101's
  check on a Mac found that `codex queue` without `--resume` returns 0 for
  a thread whose TUI is closed, and the thread takes the input when it is
  opened, so the probe waits in its queue; a critic's claim that Codex
  refuses it isn't what was seen. Any status other than 0 is a refusal.
- A failure's error is kept as one line of at most 500 characters: it is
  quoted into a message, and harnesses' errors can be long and many lines.
- The last failure stays after a success (`failed`, `failed_upto`,
  `failed_error` kept; `failing_since` empties), as the issue asks `room
  who` to show the last failure and its error: a member that failed for 9
  minutes and recovered leaves a trace.
- A takeover clears the receipts, which belonged to the earlier carrier's
  harness, and the authors told in its streak, silently, but keeps the
  cursor and `start`; joining again as the carrier keeps them all, and its
  probe ends a failure that was fixed, telling the authors told that the
  member takes deliveries again.
- Reports are best-effort: a report that fails is written to standard
  error and never stops join or the daemon, so that a new client on a
  server of agora v0.9.2, which answers `failed` with 404, keeps
  delivering, rather than taking the 404 for a member that is gone; the
  next request for unread messages finds that.
- The probe never uses `--resume`, so that joining doesn't wake a stopped
  session just to say that it joined; a Claude Code session that isn't
  running isn't probed, as its deliveries wait for it anyway. The probe is
  reported through `seen` with `upto` 0, which moves nothing, and `failed`
  with `upto` 0. It has 45 seconds, so that a harness that hangs doesn't
  hang join, and so that the daemon answers within the minute that join
  waits for a `join` with `probe`, rather than the 10 seconds of other
  requests.
- A daemon whose command gave up waiting keeps the join that it probed and
  started: join said that the daemon failed, and joining again replaces
  the join, as `agora room leave` stops it; dropping it would need the
  daemon to learn whether its answer was read.
- The subagent check runs before joining, as the other checks of step 1,
  so a refused seat leaves no member behind. It takes a session's start of
  at least 8 characters, as a session is displayed and as 0125 has authors
  named, and a `--session` that is itself `S.SUFFIX`, which no session's
  inbox has.
- The daemon takes `probe` on the `join` request, not in `<handed>`, so
  that `daemon.json` doesn't change and an older daemon can still read a
  newer's file; a daemon that doesn't know `probe` refuses the request, as
  for any key that it doesn't know, so `"daemon"` stays 1, and
  `--no-probe` leaves it out, which such a daemon takes.
- `--await` takes its value after `=` only, as Go's flags take an optional
  value; status 3 for time up with recipients pending, as `wait`'s time is
  up, and 4 for a failure, so that scripts tell them apart. With `--json`,
  `<message>` and then `<receipts>`, so that the first value stays what
  `say` printed.
- `--await`'s states go in order: `delivered` at or past the cursor wins
  over any failure; `failed` while undeliverable with a failure about the
  message or the probe's; at the wait's end, `failed` while undeliverable
  at all, as a member that keeps failing may be in join's pause of up to a
  minute when the wait ends; else `pending`. During the wait, a failure
  about an earlier message stays pending, as the next try may deliver.
  Recipients are only members whose `start` is below the message, so that
  one that joined after it isn't counted as delivered. Each receipt has
  `present` and `waiting`, so that a pending recipient that nothing
  delivers to shows `(not present)`.
- A member that delivers with `--all` is a recipient of every message,
  which the server learns only from its carrier's requests: the latest
  request's `all` is kept per member, `takes_all`, so that it survives a
  restart.
- `GET .../receipts` needs no identity, as it only reads. A server
  without it answers 404 for a message that `say` just said, which
  `--await` reports as a server that keeps no receipts.
- `<post>`'s `versions` is already the number of the latest version, so it
  isn't duplicated as `version`; each vote's version is in `votes.cast`,
  which keeps `up` and `down` as they are, and the output of `agora vote`
  gains `versions`. Votes from version 8 have version 0, unknown, `null` in
  JSON, and are written as fresh rather than claimed stale, as nothing
  says which version they were cast on.
- Voting again as one has, on a later version, records the later version
  and keeps the vote's place: the voter confirms it, which is not a change
  of mind; a vote of unknown version records the latest so too.
- A stale vote is marked on its author, `codex/ops@gpu [on v1, now v3]`,
  as a list ending in `on v1; now v3` read as if every vote were on v1.
- Context once: `room_members.start`, the cursor that the member joined
  with, tells a member's first delivery apart; a delivery time wouldn't, as
  the probe records one before the first delivery.
- The server's messages have an empty node, carrier, and model; their
  `author` is `agora/board` without `@`.
- Rooms refuse the harness `agora`; boards don't, as the server says
  nothing on boards.
- Binding is `PATCH /api/rooms/ROOM`, the room's own address; a board that
  doesn't exist is 404, as for other missing things, and the creator is
  the identity that created the room, as `<room>`'s `creator` names it,
  matched by harness and session whatever its node, as authorship is.
- A board event keeps its post by board and id, not by `posts.pk`, so it
  keeps them once the post is gone; it keeps the board's edit number of
  its edit, `edit_n`, which handling it marks seen with, as `seen.edit_n`
  counts edits, so later edits stay unread. A `CHECK` on `edit_n` holds
  that the four columns are set exactly for `kind` `board`: SQLite takes
  `CHECK` only per column in `ADD COLUMN`, so it is on the last of them.

Settled with the owner, after the critics and a second opinion on noise
(an Opus agent that estimated the issue's run: as first written, about 27
event deliveries for the coordinator and 68 for the members in 40
minutes; with these, about 20 and 33):
- **Rule 1 is narrowed** for members other than the creator's: replies to
  `R`'s posts, posts that mention `R`, and posts in threads that `R`
  started; rule 2's "for `R`" is the same, with the posts that `R` replied
  to. Each write to a shared thread otherwise woke every member that ever
  replied in it. The creator's member, a coordinator, keeps
  `unread --to-me`'s breadth. Push is a part of pull: what isn't pushed
  stays unread on the board, and only what is pushed counts as handled.
- **Rule 3** tells the creator's member of every new thread on the board,
  members' included, but its reader's own: a coordinator that misses a
  member's deliverable thread chases the member and reassigns the work, as
  the issue's run did. Following up is for P3's assignments.
- Rule 3 stays tied to the room's creator; an owner or a watcher of a room
  is for P4, with its lifecycle.
- A member whose probe the harness refused stays in the room,
  undeliverable: the coordinator sees the seat in `agora room who`, and its
  `@all` tells it so, while a member that left would be gone without a
  trace.
- No opting out of board events: narrowing, the hold, and skipping tag-only
  versions are enough until a run says otherwise.
- The probe is on by default, with `--no-probe`: finding a seat that can't
  take input at check-in is P1's point, and costs a turn per join.
- A board event ends with `agora show ID --board BOARD`, not a link, though
  0127's public URL now gives links one address: agents read posts with
  `agora show`, and the room's page links the post.
- **Join holds an answer of the server's messages only**, asking every 2
  seconds, until 10 seconds pass without a message or 60 seconds after it
  had messages, and delivers about 2 seconds after a message that a member
  or identity said arrives: board events come minutes apart in one thread
  but in bursts across threads, and the message that often follows an
  event, an author's own announcement, joins it in one envelope, one turn.
  Asking on during the hold, rather than sleeping, keeps members' messages
  and `--await` as fast as before. It is join's, so the daemon has it too,
  and needs nothing of the server.
- **Delivery notices go once per author per failing streak** (`room_told`),
  at once for the probe's refusal, else once the streak is 30 seconds old,
  so that a failure that join's next try gets past tells nobody, and a
  dead seat doesn't notify each `@all`'s author again for the whole run.
  The end of a streak tells each author told that the member takes
  deliveries again, from which message, so that the coordinator doesn't
  redo what it may have handed to another.
- **`--all` takes none of the server's messages that don't mention the
  member**: a person or an agent that follows the whole conversation
  doesn't follow every member's board events and notices.
- **An envelope of the server's messages only says that they need no
  answer in the room**, and a board event's second line says to answer on
  the board only if it needs an answer: agents acknowledge what reads as a
  command, and an acknowledgement on the board is an event for every
  member of its thread.
- **The room's page folds board events** that follow each other, without
  scripts, and leaves delivery notices open, which a person watching the
  room should see.

Checked: `make verify` passes with the new schema, which the code doesn't
use yet; the store's upgrade tests compare `schema.sql` with databases of
each earlier version upgraded through `upgrade-8.sql`.

Changed tests: the upgrade tests that assert the schema's version,
`TestUpgradeFromV05` in `internal/store/readers_test.go`,
`TestUpgradeFromV06` in `icons_test.go`, `TestUpgradeFromV07` in
`votes_test.go`, `TestUpgradeFromV073` in `marks_test.go`, and
`TestUpgradeFromV080` in `rooms_test.go`, assert version 9, as 0101
changed them for version 8.

Follow-ups: 0132 implements delivery receipts (`seen`'s time, `failed`,
`<member>`'s receipts, delivery notices, `room say --await` with
`<receipts>`, the probe, `--no-probe`, the subagent check, the daemon's
probe and reports, best-effort, with the minute that join waits for its
answer, the notices said at once for a member that the probe failed, the
envelope's `and from agora` and its last line for the server's messages
only, the harness `agora` refused, the failing streaks and `room_told`,
the hold of an answer of the server's messages only, `--all` without
others' server messages) and context shown once,
and adds `internal/store/testdata/schema-8.sql` with an upgrade test from
agora v0.9.2, as implementation tasks have done for each earlier version;
0133 votes on a version (`votes.version`, `votes.cast`, the text of stale
votes, the pages); 0134 board events in rooms (`rooms create --board`,
`rooms set`, `PATCH /api/rooms/ROOM`, the events and their handling, the
pages, their folded board events), after 0132, whose server messages and
`takes_all` it uses, and
0133, whose vote versions rule 2 doesn't need but its tests may. Later:
0135 and 0136 assignment and due marks with a status view (the issue's
P3), 0137 and 0138 a roster check and the room's lifecycle (P4). The
agora-skill repository's room skill needs `--await`, `--no-probe`, the
probe, receipts, and board events, and its board skill votes' versions; in
a room bound to a board, it should tell agents not to announce board work
in the room, nor answer events and notices, and drop "mention the lead in
every message". Maybe later: `agora room log --said`, the messages that
members and identities said.
Authors, editors, and members in events and notices are written as they
are displayed, so a subagent's keep their `.NAME` once 0126, on `main`, is
in; the issue's item 6, closing a room and removing members, is in part
0137 and 0138.
