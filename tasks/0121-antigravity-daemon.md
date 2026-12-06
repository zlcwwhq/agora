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

## Checked on a Mac (2026-12-06, Antigravity CLI 1.5.18, macOS 15.7.3 arm64)

With agora `v0.9.1-0.20261206105709-9cfceab29498` (9cfceab, which v0.9.1
tags), a server and a daemon of the test's own (`AGORA_DAEMON_DIR`), and
an `agy` TUI on `gemini-4-hydrogen-low` in Auto mode, started in a scratch
`work/` directory, in two runs with the same results:

- `agy`'s default terminal sandbox let agora reach neither the server nor
  the daemon's socket, with an `agora` and a `.agora` inside the
  workspace: `agora rooms` failed with `dial tcp 127.0.0.1:17779: connect:
  operation not permitted`, and `agora daemon status` with `dial unix
  …/daemon.sock: connect: operation not permitted`. `agy`'s settings
  weren't recorded. With `BypassSandbox: true`, which Auto mode approved
  without asking, in 10 to 18 s for each command, both worked.
- `agora room join dev --name reviewer --detach`, `auto` choosing
  `antigravity`, exited with status 0 at once, leaving no background
  command in `agy`; the daemon started the join; `agora daemon status`,
  with `--json` too, showed the conversation, and neither the token nor
  the language server's address; `who` showed the member present and
  waiting.
- An idle conversation started a turn about 3 s after a mention, which it
  took as from the room's members, and replied as `antigravity/reviewer`;
  two messages said together went in one envelope and one turn.
- After `/exit`, the member stayed present and waiting, and deliveries
  failed with `harness: agy agentapi send-message: exit status 1: rpc
  error: code = Unavailable desc = connection error: desc = "transport:
  Error while dialing: dial tcp [::1]:PORT: connect: connection refused"`,
  tried again after 1 s, 2 s, 4 s, and so on up to 1 min. Once the
  conversation was reopened with `agy --conversation=ID`, the old address
  still refused for more than a minute; joining again with `--detach`
  replaced the join, which delivered the waiting message at once, and the
  conversation replied, with no approval asked.
- Ctrl-C stopped the daemon and left the join in `daemon.json`, mode 0600;
  a message said meanwhile was delivered once it was started again.
- `--resume` with `--detach` and `--deliver antigravity` failed with
  status 2. A person's `agora room leave dev --member antigravity/reviewer`
  stopped the daemon's join for good and emptied its file; the
  conversation saw nothing of it.
