# 0130 Say when the server is the default

Goal: implement 0129: `agora whoami` says where the server came from and
warns when it is the default, and a command that can't reach the default
server, because no `.agora` was found, says so, from where, and how to name
the server.

Paths: `internal/config/`, `internal/cli/`, `README.md`,
`tasks/0130-default-server.md`.

Acceptance:
- `internal/config`: `Config.ServerSource` is `flag`, `env`, `config`, or
  `default`, as `Load` resolves the server; `DefaultServer` says why the
  server is the default and how to name it, for no file and for a file
  that names no server, and is empty otherwise; `NoFile` is the line that
  an unreachable server adds when no file was found, and is empty
  otherwise.
- `internal/cli`: `agora whoami` prints `server   URL (SOURCE)` and
  `server_source` in its JSON, keeping its other fields, and, in its text
  only, warns with `DefaultServer` on standard error. A command whose
  failure is a server that can't be reached gets `NoFile`'s line after
  the message, in `run`, so every command does.
- `README.md`: a command run outside the project uses the default server,
  and `agora whoami` says so.
- `make verify` passes.

Changed tests: none.

Tests, which fail on 0129's commit:
- `internal/config`: `TestServerSource`: the source for no file, a file
  without `[server]`, a file's port, `AGORA_SERVER`, and `--server`; the
  words of `DefaultServer` and `NoFile`, also without a working directory
  or a home directory.
- `internal/cli`: `TestWhoamiServerSource`: whoami's text, warning, and
  JSON from a directory without a file, with a file without `[server]`,
  with `[server]`, with `AGORA_SERVER`, and with `--server`;
  `TestUnreachableDefaultServer`: the line that a server that can't be
  reached gets without a file, and that it gets none with a file, with
  `AGORA_SERVER`, or for another failure. A test never uses
  `127.0.0.1:7777`, so it calls `explainDefault`, through which `run`
  passes every command's failure, with the error of a closed port.
- The tests' working directories are in their home directories, so that
  the search for `.agora` stops there, whatever the machine has above.
