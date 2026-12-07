# 0138 The envelope: each message on its own, without context or framing

Goal: implement 0137: `agora room join` and the daemon deliver each batch
as its messages alone, each `[agora ROOM] from AUTHOR #ID: ` and its body,
with no first line about the member or the user, no `Earlier:` context,
and no last line, and the probe is one line that says how to reply.

Paths: `internal/room/`, `internal/cli/`, `README.md`,
`tasks/0138-envelope.md`.

Acceptance:
- `internal/room`: `Envelope` writes each message as
  `[agora ROOM] from AUTHOR #ID: ` and its body's first line, then its
  further lines as they are, the server's messages too, and nothing else;
  `Probe` is `[agora ROOM] you joined as MEMBER; reply in the room with: agora room say ROOM -m "…"`.
  `ServerOnly` still says which answers join holds.
- `README.md`: the envelope and the probe.
- The server, the API, and `earlier` are unchanged.
- `make verify` passes.

Changed tests, for behaviour that 0137 changed:
- `internal/room`: `TestEnvelope` and `TestEnvelopeWithoutContext` expect
  the new lines, without context; `TestEnvelopeFromAgora` expects the
  server's messages written as the others, with no last line; `TestProbe`
  expects the new line.
- `internal/cli`: the helper `news` joins the lines of the new envelope,
  and the tests that expect envelopes, `TestDaemonCmd`, `TestDetachCodex`,
  `TestDetachClaude`, `TestDetachResume`, `TestDetachAgy`,
  `TestJoinIntoOwnInbox`, `TestJoinIntoSessionByID`,
  `TestJoinResumesSession`, `TestJoinQueuesToCodex`,
  `TestJoinRespawnsSession`, `TestJoinFollowsCopy`,
  `TestJoinResumeNeverListens`, `TestJoinSendsToAntigravity`, and
  `TestAntigravityJoinCommandErrorsAndExe`, expect its lines;
  `TestJoinLoop` expects no context; `TestRoomJoinCommand` expects
  `--deliver print`'s output in the new form; `TestJoinHoldsServerMessages`
  expects no line saying that the server's messages need no answer.

Tests, which fail on 0137's commit: the changed tests above, as the
contract changes no other behaviour.

Follow-ups: agora-skill's room skill must recognize `[agora ROOM] from` and
the probe's line in place of `[agora room …]`.
