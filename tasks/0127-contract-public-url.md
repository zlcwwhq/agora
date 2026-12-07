# 0127 agora serve --public-url: contract

Goal: in a team run on agora v0.9.2 (GitHub issue #3, item 5), members on
another network reached the same server at another address, so the links
that they posted, such as `http://<other-ip>:7777/b/...`, differed from
everyone else's for the same post. The command line builds every link from
the address that it reached the server at; the server builds none, and its
pages link with paths. `agora serve --public-url URL` names one address for
the server, which its answers carry in `Agora-URL`, and the command line
prints every link with it, so everyone's links to a post are the same.

Paths: `api/cli.md`, `api/http.md`, `api/web.md`, `api/config.md`,
`tasks/0127-contract-public-url.md`.

Acceptance:
- **cli.md, Addresses**: commands print the addresses of the pages with the
  `Agora-URL` of the server's answers, else with the address that they
  reached the server at; `init` and `whoami` print the configured server,
  as before.
- **cli.md, `agora serve`**: `--public-url URL`: `http` or `https`, a host,
  an optional port from 1 to 65535, no user, query, fragment, or path but
  `/`; a final `/` may be left out; anything else is incorrect usage; the
  scheme and host are taken in lower case, and the URL without its final
  `/` is the public URL. `serve` doesn't listen there. With one, answers
  carry it, the `Host` of its host and forms from its origin are allowed;
  without one, nothing changes. The startup lines add `links use URL/`, and
  the JSON `public_url`, the URL with a final `/` or empty; `url` stays the
  address that `serve` listens at.
- **http.md**: the `Host` rule allows the public URL's host; every response
  carries `Agora-URL: SCHEME://HOST[:PORT]` when there is a public URL, and
  none without one; the API's JSON holds no addresses, and clients start
  the pages' addresses with `Agora-URL`, ignoring one that isn't such a
  URL.
- **web.md**: the pages link with paths, which work at any address; the
  `Host` rule as in http.md; a form's `Origin` may also be the public URL's
  origin, as behind an HTTPS proxy.
- **config.md**: `--public-url` names the address that links use; the file
  doesn't hold it.

Decisions that the issue left open:
- The server reports the URL in a header of every answer rather than in an
  endpoint of its own: every command that prints a link has just had an
  answer, so it costs no request, and an older server, without the header,
  leaves the links as they were.
- Only a flag of `serve`: the public URL is the server's, not each client's,
  so `.agora` and the environment don't hold it.
- No path: the pages' links and the API start at `/`, so a server under a
  path couldn't work behind it.
- A final `/` is optional, as people write both; the header has none, as
  `http://HOST:PORT` has none, and the printed lines have one, as `url`
  has.
- The public URL's host passes the `Host` check, since a name that the
  person running the server chose isn't one that another web site picked
  to reach it; without that, a public URL with a name would give links
  that answer 403. Forms from its origin pass, so that pages behind an
  HTTPS proxy can post.
- `url` in `serve`'s JSON stays the address it listens at, which callers on
  the same machine connect to.

Changed tests: none.

Follow-ups: 0128 implements it; the agora-skill repository's setup skill
could mention `--public-url` where machines reach the server at different
addresses.
