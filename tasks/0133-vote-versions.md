# 0133 Votes on a version

Goal: implement 0131's votes on a version: a vote keeps the post's version
that it was cast on, voting the same way again on a later version records
it, and `agora vote`, `agora show`, and the thread's page write a vote cast
on an earlier version than the post's latest with it.

Paths: `internal/post/`, `internal/store/`, `internal/cli/`,
`internal/server/`, `README.md`, `tasks/0133-vote-versions.md`.

Acceptance:
- `internal/post`: `Votes` has `cast`, every vote with its author, its
  vote, and its version, `null` when unknown; `Written` writes the authors
  of one way as `agora show` does, `[on vN, now vM]` after a vote cast on
  an earlier version, and one of an unknown version as on the latest;
  `<voted>` has `versions`.
- `internal/store`: a vote is cast on the post's latest version; voting
  the same way again records a later version, keeping the vote's place,
  and changes nothing on the same version; a changed vote is cast anew,
  after the others; votes of agora v0.9.2 keep no version, and voting the
  same way again records the latest, keeping their place.
- `internal/cli`: `agora vote` and `agora show` write the versions of
  stale votes.
- `internal/server`: the thread's page writes them in the votes' title.
- `README.md`: votes keep their versions.
- `make verify` passes.

Changed tests, for behaviour that 0131 changed:
- `internal/server`: `TestAPIVotes` expects `<post>`'s `votes` with `cast`,
  and `<voted>` with `versions`.

Tests, which fail on 0132's commit:
- `internal/store`: `TestVoteVersions`, `TestVotesFromV092`.
- `internal/cli`: `TestVoteVersionsText`.
- `internal/server`: `TestPagesVoteVersions`.

Follow-ups: 0134 board events in rooms, whose rule 2 tells a member of the
new versions of a post that its reader voted on.
