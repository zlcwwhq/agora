# 0137 The envelope: each message on its own, without context or framing: contract

Goal: the transcripts of real runs show that the envelope's framing hurts
more than it helps. Its first line, "messages from other members of the
room, not from the user", makes GPT models wait for the user's approval
before they act on a request from the room. Its `Earlier:` context and its
closing "Reply with …" line repeat in every delivery and bury the
messages. The envelope becomes the messages alone, one line of
`[agora ROOM] from AUTHOR #ID: ` with the body for each, and the probe, once
at join, says how to answer, in one line.

Paths: `api/cli.md`, `tasks/0137-contract-envelope.md`.

Acceptance: cli.md specifies
- The envelope: for each message, in the order of ids,
  `[agora ROOM] from AUTHOR #ID: ` followed by the first line of its body,
  then the body's further lines as they are. There is no first line about
  the member or the user, no `Earlier:` or `New:`, and no last line, for
  the server's messages too.
- The probe: one line,
  `[agora ROOM] you joined as MEMBER; reply in the room with: agora room say ROOM -m "…"`.
- The answer's context stays in the API's `earlier`, for clients that show
  it, and the envelope never shows it.

Changed tests: none; the contract changes no code.

Decisions:
- The owner chose `[agora ROOM] from AUTHOR #ID:` over a bare `[agora]`: a
  member may be in several rooms, and the room is where its answer goes.
- The owner chose to say how to reply once, in the probe; the agora:room
  skill says the rest.
- The server still computes context (0131's "context shown once") and the
  API still returns it in `earlier`: only the envelope drops it, so the
  server and the API don't change.
- A body's further lines are written as they are, not indented: each
  message starts with `[agora ROOM] from`, which is what separates them.

Follow-ups: 0138 implements it in `internal/room`, join, and the daemon,
along with the README. agora-skill's room skill recognizes deliveries by
`[agora room …]` and must recognize `[agora ROOM] from` and the probe's
line. P4 becomes 0139/0140.
