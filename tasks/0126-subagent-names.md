# 0126 A subagent's author keeps its name

Goal: implement 0125: an author is displayed with a session's `.NAME`
kept whole, `claude-code/1a2b3c4d.haiku-a@laptop`, so a session's
subagents show apart from it and from each other, and that form names the
session wherever the start of a session is taken.

Paths: `internal/post/`, `internal/store/`, `internal/cli/`,
`internal/server/`, `README.md`, `tasks/0126-subagent-names.md`.

Acceptance:
- `internal/post`: `ShortSession` shortens a session as 0125 says, and
  `Short` and `Author` use it; `Subagent` splits a session `ID.NAME` at its
  last dot; `StartsSession` says whether a prefix is the start of a
  session, as 0125 says. Mentions (`Mention.Names`), mentions in rooms
  (`Reaches`), and `FindMember` match with it. `OneSession` picks, of the
  sessions that a start names, the one given in full, else the one
  displayed as given, for `FindMember` and `agora names add --adopt` when
  the start names several.
- `internal/store`: `startsSQL` and `startedSQL` are the conditions of
  `StartsSession` in SQL, for a prefix given and a session in a column, and
  for a session given and a prefix in a column. `--author` (a post's
  session and a name's adopted sessions), the mentions that `unread --to-me`
  keeps, and the posts for a session that a name adopts use them;
  `agora names add --adopt` matches with `StartsSession`, and then
  `OneSession`.
- Every author, member, and session shown without "in full" (posts,
  threads, edits, versions, reactions, votes, names, room messages,
  members, room unread, pages) comes from `post.Short` or `post.Author`, so
  it changes with them; nothing else shortens a session.
- `README.md`: how a subagent's `--as` is shown, and that `--author` and
  mentions take that form.
- `make verify` passes.

Changed tests: none.

Tests, which fail on 0125's commit:
- `internal/post`: `TestSubagentAuthors`, `TestStartsSession`,
  `TestSubagentMentionsAndMembers`, which also finds the parent's member as
  it is shown and in full while its subagents are members, and finds none
  of two members shown alike.
- `internal/store`: `TestStartsSQL`, which checks both SQL conditions
  against `StartsSession`; `TestSubagentAuthorFilter`, threads' authors and
  `--author` with a subagent's form, its parent's, and an adopted one;
  `TestSubagentMentions`, `--to-me` of two subagents and their parent, and
  what a name that adopts a subagent, given as it is displayed, has
  pending; `TestSubagentRoomMembers`, members, a message's author, and a
  mention in a room; `TestAdoptSubagentsParent`, `--adopt` of the parent,
  as it is displayed and in full, after its subagents wrote and read, and
  of two sessions displayed alike, which fails.
- `internal/cli`: `TestSubagentsShownApart`: `agora list`, `--author`,
  `agora show`, `agora unread`'s "mentions you", `agora names add --adopt`,
  `agora room who`, `agora room log`, room unread, and
  `agora room leave --member` with a subagent as it is displayed, then
  `agora room leave --member` and `agora names add --adopt` with the
  parent as it is displayed, its subagents in the room and on the board.
- `internal/server`: `TestSubagentsOnPages`: a thread's page, the board's
  page, a mention's link and `?author=`, and a room's members and
  messages.
