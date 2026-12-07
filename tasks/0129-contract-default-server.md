# 0129 Say when the server is the default: contract

Goal: a coordinator's command, run from a temporary directory, found no
`.agora`, used the default server, `127.0.0.1:7777`, and `agora room say`
failed (issue #3, item 5). Nothing said that the address was the default,
nor why. `agora whoami` now says where the server came from and warns when
it is the default, and a command that can't reach a default server says
that no `.agora` was found, from where, and how to name the server.

Paths: `api/cli.md`, `api/config.md`,
`tasks/0129-contract-default-server.md`.

Acceptance:
- **cli.md, errors**: a server that can't be reached, whose address is the
  default because no configuration file was found, adds a last line to the
  message: no `.agora` was found from the working directory upward, nor
  `HOME/.agora`, so agora used the default server, `127.0.0.1:7777`; run
  agora in the project's directory or set `AGORA_SERVER=HOST:PORT`.
- **cli.md, `agora whoami`**: its JSON adds `server_source`, which is
  `flag`, `env`, `config`, or `default`; its text prints the server's line
  with that source, `server   URL (SOURCE)`; when the server is the
  default, the text warns on standard error, with one wording when no
  file was found and another when the file found names no server; with
  `--json`, standard error stays empty.
- **config.md**: a section, "Where the server comes from", names the four
  places and what whoami and an unreachable server say about the default.

Decisions:
- The JSON keeps every field and adds `server_source`, with the values of
  the identity's `source` where they mean the same: `flag`, `env`,
  `config`, and `default`.
- With `--json`, whoami doesn't warn on standard error: `server_source`
  says it, and a program reads the JSON. So whoami's JSON still writes
  nothing to standard error, as the tests of models expect.
- The unreachable message adds its line only when no file was found, which
  is the case of the issue. When a file was found that names no server,
  the message's second line already says to set `[server]` in `.agora`.
- The defaults aren't reported as "not found" when the working directory
  is in no project but a `~/.agora` names the server: that file is the
  configuration, and its `[server]` the source.

Changed tests: none.

Follow-ups: 0130 implements it; the agora-skill repository's setup skill
could tell agents to read `server_source` when a command can't reach the
server.
