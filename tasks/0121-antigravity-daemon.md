# 0121 The daemon delivers into Antigravity

Goal: implement 0120: `agora room join --detach` hands the daemon a join
that delivers with `antigravity`, and the daemon delivers it with its own
`agy agentapi send-message`, through the language server that join handed
it.

Paths: `internal/daemon/`, `internal/cli/`, `README.md`,
`tasks/0121-antigravity-daemon.md`.

Acceptance:
- `internal/daemon`: the mode `antigravity`, whose `Deliver` has `Session`,
  the conversation, and `Address` and `Token`, the language server's; it
  writes the keys `mode`, `session`, `address`, and `token` alone; a
  handed join or a kept one of that mode is refused without the
  conversation, the address, or the token, with an address that isn't
  `HOST:PORT`, with a thread, a socket, a configuration directory, or
  `resume`; `codex` and `claude-code` refuse an address; a mode that the
  daemon doesn't know is refused naming the three that it does.
- `internal/cli`: `--detach` hands the daemon, for `antigravity`, the
  conversation and the language server's address and token, never the
  program; the daemon delivers with `harness.AntigravitySend`, running
  `Env.AgyProgram`, else `agy` on its own `PATH`; `auto` that would choose
  `print` with `--detach` says that it chose none of the three.
- `README.md`: the daemon runs `agy` too, and joining again with
  `--detach` from a conversation that runs again hands the daemon its new
  language server.
- `make verify` passes.

Changed tests, as 0120 declares: in `internal/daemon`,
`TestRequestRefusals` and `TestFileRefused` refuse the mode `print` instead
of `antigravity`; in `internal/cli`, `TestDetachFails` expects `auto chose
none of them`.

Tests, which fail on 0120's commit:
- `internal/daemon`: `TestAntigravityDeliver` (a handed join's round trip,
  its deliver's keys, its target, each refusal, and an address in the
  other modes) and `TestFileAntigravity` (the file keeps such a join with
  its address and token).
- `internal/cli`: `TestDetachAgy`: `--resume` with `--detach` is
  incorrect usage; join hands the join and exits; the daemon runs its own
  `agy`, not `ANTIGRAVITY_AGENTAPI_EXE`, with the conversation, and the
  address and token in its environment but not
  `ANTIGRAVITY_CONVERSATION_ID`; status shows the conversation and never
  the token; the file keeps the join; once `agentapi` fails, status shows
  the failure, and joining again with `--detach` from a new language
  server replaces the join, which then delivers through it.
