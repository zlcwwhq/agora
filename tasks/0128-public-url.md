# 0128 agora serve --public-url

Goal: implement 0127: `agora serve --public-url URL` gives the server one
address, which every answer carries in `Agora-URL`, and every command
prints its links with it, whatever address it reached the server at.

Paths: `internal/server/`, `internal/client/`, `internal/cli/`,
`README.md`, `tasks/0128-public-url.md`.

Acceptance:
- `internal/server`: `ParsePublicURL` checks a URL as 0127 says and
  returns it in lower case without a final `/`; `Options.PublicURL` is
  carried in `Agora-URL` on every answer, refused ones included, and none
  without it; the `Host` check also allows the public URL's host, with any
  port, and a form's `Origin` may be the public URL's origin, also without
  its default port, as browsers send it.
- `internal/client`: `Client.Public` is the `Agora-URL` of the latest
  answer that carried a valid one, without a final `/`; others are
  ignored.
- `internal/cli`: `serve --public-url URL` checks the URL before it opens
  the database, as incorrect usage, prints `links use URL/` and
  `public_url`, and passes it to the server; the links that `boards
  create`, `post`, `reply`, `edit`, `rooms create`, and the text of
  `mark`, `step`, `vote`, `react`, `move`, and the icons print start with
  the client's `Public`, else with the configured server's address.
- `README.md`: `--public-url` where machines reach the server at different
  addresses.
- `make verify` passes.

Changed tests: none.

Tests, which fail on 0127's commit:
- `internal/server`: `TestParsePublicURL`, `TestPublicURLHeader`,
  `TestPublicURLHost`, `TestPublicURLForms`.
- `internal/client`: `TestPublicURL`.
- `internal/cli`: `TestServePublicURL`: `serve`'s JSON and text with and
  without `--public-url`; `TestServePublicURLUsage`: invalid URLs and
  `serve -h`; `TestPublicURLLinks`: two members that reach the server at
  `127.0.0.1` and at `localhost` print the same links with a public URL,
  and each its own without one.
