# 0122 Fake inboxes that Windows doesn't wake at the end

Goal: stop the tests' fake Claude Code inboxes from hanging, or failing, on
Windows, where a read of a Unix socket that is waiting when the sender
closes is now and then never woken by the end. `ci`'s first run on `main`
at 6d8002b failed on `windows-latest` with `panic: test timed out after
10m0s` in `internal/harness`: `TestInboxDialsWhenDelivering`'s fake inbox,
reading the connection to its end with `io.ReadAll` and no deadline, had
every byte that `Deliver` wrote, and waited 9 minutes for the end after
`Deliver` had closed the connection and returned. The rerun passed. From
WSL, `GOOS=windows GOARCH=amd64 go test -count=400 -run
'TestInboxDialsWhenDelivering$' ./internal/harness/` hangs the same way.

Cause: measured with a program that does what `Deliver` and the fake inbox
do, built for Windows with Go 1.27.4 and run from WSL:

- A sender that closes: the reader had every byte, and no end within 3 s,
  in 9 and 10 of 1500 rounds, and in 3 and 7 of 300, also when the sender
  closes only once the reader has accepted.
- A sender that shuts its sending side down (`CloseWrite`) before closing:
  2 of 1500, so `Deliver` can't fix it.
- In each of the 9 rounds that waited, a read started after the waiting one
  gave up returned the end at once: the end arrives, but the read that was
  already waiting isn't woken.
- A reader that reads in tries of 100 ms, each a read of its own, until the
  end: 1500 of 1500.

Whether Windows' AF_UNIX or Go's use of it misses the wakeup isn't
identified. It touches only the tests: on Windows, Claude Code's inbox is a
named pipe, which join refuses (cli.md), and agora's own socket, the
daemon's, reads a line rather than to the end, with a deadline on both
sides.

The other fake inboxes read to the end too, with a deadline of 5 s: `serve`
in `internal/harness`, which then returns what it read 5 s late, and
`listen` and `closableSocket` in `internal/cli`, whose `receive` then fails
the test with "the connection wasn't closed after the lines".

Paths: `internal/harness/harness_test.go`, `internal/cli/deliver_test.go`,
`internal/cli/daemon_test.go`, `tasks/0122-windows-socket-end.md`.

Acceptance:
- Every fake inbox reads its connection to the end in tries of 100 ms, each
  a read of its own, within the deadline that it has now, 5 s;
  `TestInboxDialsWhenDelivering`'s, which has none, within 5 s too. They
  still read to the end on every system, so that `internal/cli` still
  checks that the connection is closed after the lines.
- No test reads a connection with `io.ReadAll`.
- `GOOS=windows GOARCH=amd64 go test -count=5000 -run
  'TestInboxDialsWhenDelivering$' ./internal/harness/` passes from WSL, as
  it did in 12 s, where `main` at a9e1c0d hangs within 90 s, and `make
  test-windows` passes.
- `make verify` passes.

New tests: none.

Changed tests: `serve` and `TestInboxDialsWhenDelivering` in
`internal/harness/harness_test.go`, `listen` in
`internal/cli/deliver_test.go`, and `closableSocket` in
`internal/cli/daemon_test.go`: `io.ReadAll` becomes `readToEnd`, a helper
in each package's tests, and nothing else in them changes. They test the
same behavior as before, so they pass on the merge base too, unlike what
AGENTS.md's second rule asks of a change in behavior: what this task fixes
is how they read on Windows.

Follow-ups: none.
