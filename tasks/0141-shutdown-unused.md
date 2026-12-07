# 0141 Shutdown closes the connections on which no request came

Goal: `agora serve` stops at once, rather than after 5 seconds with
"context deadline exceeded", when a client's transport dialed a connection
and kept it unused, as Go's does when another connection freed up first.
net/http's `Shutdown` waits 5 seconds before it closes a connection in
`StateNew`; the CLI tests' servers hit it now and then
(`TestJoinStopsAtNamedPipe`, about 1 run in 40 under `-race`), and failed
`make verify` while 0140 was being done.

Paths: `internal/server/server.go`, `internal/server/wait_test.go`,
`tasks/0141-shutdown-unused.md`.

Acceptance:
- `server.Run` keeps the connections on which no request came yet, and
  closes them when it shuts down, after the listener closed.
- Requests in progress, and those that wait, end as before.
- `make verify` passes.

Changed tests: none.

Tests, which fail on c7623c5: `internal/server`'s
`TestShutdownClosesUnusedConnections`.
