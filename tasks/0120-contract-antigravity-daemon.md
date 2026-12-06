# 0120 The daemon delivers into Antigravity: contract

Goal: let `agora room join --detach` hand the daemon a join that delivers
with `antigravity` (0112, 0113), as it does those that deliver with
`codex` and `claude-code` (0115, 0116). 0112 and 0113 were written before
the daemon: once rebased onto it, `--detach` with `--deliver antigravity`,
or with `auto` choosing it, failed after joining with `the daemon can't
deliver with antigravity`, and the daemon's protocol had no mode for it.

Paths: `api/cli.md`, `api/daemon.md`,
`tasks/0120-contract-antigravity-daemon.md`.

Acceptance:
- **daemon.md**: a handed join's `deliver` has the mode `antigravity`, with
  `session`, the conversation, and `address` and `token`, the language
  server's `ANTIGRAVITY_LS_ADDRESS` and `ANTIGRAVITY_CSRF_TOKEN`, none of
  them empty, `address` being `HOST:PORT`; no `resume` and no program. The
  file holds the language servers' tokens too.
- **cli.md, The daemon**: the daemon runs the `agy` of its own `PATH`, as it
  does `claude` and `codex`, never a program that a command names, such as
  `ANTIGRAVITY_AGENTAPI_EXE`; what reaching its socket allows includes
  delivering into the conversations of any language server whose address
  and token the command gives.
- **cli.md, `agora room join --detach`**: `auto` that would choose `print`
  says why it chose none of `claude-code`, `codex`, and `antigravity`; join
  hands the daemon, for `antigravity`, the conversation and the language
  server's address and token; and what happens once the language server
  stops: deliveries fail and are tried again, the messages staying unread,
  until the conversation joins the member again with `--detach`, which
  hands the daemon the language server that then runs it.
- **cli.md, `<join>`**: `deliver` may be `antigravity`, and `session` is
  then the conversation.

Settled in writing the contract:
- `"daemon": 1` stays: a daemon of an earlier version refuses a handed join
  of mode `antigravity`, as one whose mode it can't deliver with, and a
  `daemon.json` that holds one, as one with a key that it doesn't know
  (`address`), which is what version 1 already says it does, rather than
  misunderstand them.
- The daemon runs its own `agy`, not `ANTIGRAVITY_AGENTAPI_EXE`: a command
  that can reach the socket from a sandbox could otherwise have the daemon
  run any program outside it. The `agy` that a user starts the daemon
  beside is the one that `agy` sessions run, and `agentapi` needs no more
  than the address and the token.
- No lookup of a language server that runs again: Antigravity keeps no
  file, known here, that names the language server of a conversation, as
  Claude Code's session files name a session's socket. Joining again with
  `--detach` from the conversation is what updates the daemon's join.
- `address` is checked as `HOST:PORT` only. The handed `server` already
  lets a command have the daemon connect to any address.

Changed tests, in 0121, where they hold that the daemon refuses
`antigravity` or name two modes: `TestRequestRefusals` and
`TestFileRefused`, in `internal/daemon`, refuse the mode `print`, which
the daemon doesn't deliver with, instead of `antigravity`;
`TestDetachFails`'s message for `auto` choosing `print` says `none of them`
rather than `neither`.

Follow-ups: 0121 implements it.
