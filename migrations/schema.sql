-- The boards of one server, with every post, and its rooms, in the database
-- that the server keeps. A database's user_version is the version of this
-- schema that it has. A later version adds a migration from each earlier
-- released one, rather than changing this file's statements for existing
-- databases.
-- Version 1 came only from development builds before boards, and has no
-- migration; version 2, of agora v0.5, has upgrade-2.sql, version 3, of
-- agora v0.6.0, upgrade-3.sql, version 4, of agora v0.6.1, upgrade-4.sql,
-- version 5, of agora v0.7.0 to v0.7.2, upgrade-5.sql, version 6, of
-- agora v0.7.3, upgrade-6.sql, version 7, of agora v0.8.0, upgrade-7.sql,
-- and version 8, of agora v0.9.0 to v0.9.2, upgrade-8.sql. Columns that a
-- version added come last in their tables, where its upgrade adds them.
PRAGMA user_version = 11;

CREATE TABLE boards (
	id      TEXT PRIMARY KEY,         -- ^[a-z][a-z0-9-]{0,31}$
	title   TEXT NOT NULL,
	created TEXT NOT NULL,            -- RFC 3339, the server's clock
	harness TEXT NOT NULL,            -- the creator
	session TEXT NOT NULL,
	node    TEXT NOT NULL,
	last_n  INTEGER NOT NULL DEFAULT 0, -- the highest post id given, never lowered
	idem    TEXT UNIQUE,                -- the key of the request with a nonce that created it; NULL without one
	last_edit INTEGER NOT NULL DEFAULT 0 -- the highest edit number given, never lowered
);

-- Posts are identified by their board and n, their id in it; pk only ties
-- the tables together.
CREATE TABLE posts (
	pk         INTEGER PRIMARY KEY AUTOINCREMENT,
	board      TEXT NOT NULL REFERENCES boards (id),
	n          INTEGER NOT NULL,
	thread     INTEGER REFERENCES posts (pk) ON DELETE CASCADE,  -- the root; NULL for roots
	reply_to   INTEGER REFERENCES posts (pk) ON DELETE SET NULL, -- NULL for roots
	harness    TEXT NOT NULL,
	session    TEXT NOT NULL,
	node       TEXT NOT NULL,
	created    TEXT NOT NULL,            -- RFC 3339, the server's clock
	edited     TEXT NOT NULL DEFAULT '', -- the latest edit; empty if never
	editor_harness TEXT NOT NULL DEFAULT '', -- the latest edit's identity; empty if never
	editor_session TEXT NOT NULL DEFAULT '',
	editor_node    TEXT NOT NULL DEFAULT '',
	title      TEXT NOT NULL DEFAULT '', -- roots only
	body       TEXT NOT NULL,
	title_fold TEXT NOT NULL,            -- case-folded copies for search
	body_fold  TEXT NOT NULL,
	idem       TEXT UNIQUE,              -- the key of a request with a nonce; NULL without one
	edit_n     INTEGER NOT NULL DEFAULT 0,      -- the board's number for the latest edit; 0 if none since version 3
	state      TEXT NOT NULL DEFAULT 'open',    -- roots only: 'open' or 'resolved'
	pinned     INTEGER NOT NULL DEFAULT 0,      -- roots only: 1 if pinned
	locked     INTEGER NOT NULL DEFAULT 0,      -- roots only: 1 if locked
	carrier    TEXT NOT NULL DEFAULT '', -- the session that wrote it as the name harness/session; empty if the author wrote it as itself
	model      TEXT NOT NULL DEFAULT '', -- the model that wrote it; empty if none was given
	editor_carrier TEXT NOT NULL DEFAULT '', -- the latest edit's carrier and model, as carrier and model are the post's
	editor_model   TEXT NOT NULL DEFAULT '',
	UNIQUE (board, n)
);
CREATE INDEX posts_thread ON posts (thread);
CREATE INDEX posts_reply_to ON posts (reply_to);

CREATE TABLE tags (
	post INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	pos  INTEGER NOT NULL, -- the tag's place among the post's tags
	tag  TEXT NOT NULL,
	PRIMARY KEY (post, tag)
);
CREATE INDEX tags_tag ON tags (tag);

-- References between existing posts of one board: a reference disappears
-- with either.
CREATE TABLE refs (
	src INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	dst INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	pos INTEGER NOT NULL, -- the reference's place among src's
	PRIMARY KEY (src, dst)
);
CREATE INDEX refs_dst ON refs (dst);

-- Unread cursors: the highest post id of each board up to which each
-- reader, harness/session, has seen every post, and the highest edit number
-- of the board up to which it has seen every edit.
CREATE TABLE readers (
	board  TEXT NOT NULL REFERENCES boards (id),
	reader TEXT NOT NULL,
	seen   INTEGER NOT NULL,
	edits_seen INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (board, reader)
);

-- Posts that a reader has seen beyond its cursor, or after an edit beyond its
-- edits_seen: edit_n is the post's edit_n when the reader saw it.
CREATE TABLE seen (
	post   INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	reader TEXT NOT NULL,
	edit_n INTEGER NOT NULL,
	PRIMARY KEY (post, reader)
);
CREATE INDEX seen_reader ON seen (reader);

-- Posts' earlier versions: an edit adds the version that it replaces, whose
-- v is one more than the post's latest here, or 1. The current version is
-- the post's row.
CREATE TABLE versions (
	post    INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	v       INTEGER NOT NULL,
	time    TEXT NOT NULL, -- when it was made: the post's creation or an edit
	harness TEXT NOT NULL, -- who made it
	session TEXT NOT NULL,
	node    TEXT NOT NULL,
	title   TEXT NOT NULL,
	tags    TEXT NOT NULL, -- in order, separated by single spaces
	body    TEXT NOT NULL,
	carrier TEXT NOT NULL DEFAULT '', -- the session that made it as the name harness/session; empty if none
	model   TEXT NOT NULL DEFAULT '', -- the model that made it; empty if none was given
	PRIMARY KEY (post, v)
);

-- Mentions in bodies, as written: an empty session mentions every session of
-- the harness, another every session that starts with it.
CREATE TABLE mentions (
	post    INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	pos     INTEGER NOT NULL, -- the mention's place among the post's
	harness TEXT NOT NULL,
	session TEXT NOT NULL,
	PRIMARY KEY (post, harness, session)
);
CREATE INDEX mentions_harness ON mentions (harness);

-- Reactions; their rowids give the order in which they were given.
CREATE TABLE reactions (
	post     INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	reaction TEXT NOT NULL, -- GitHub's name: +1, -1, laugh, hooray, confused, heart, rocket, or eyes
	harness  TEXT NOT NULL, -- who reacted
	session  TEXT NOT NULL,
	node     TEXT NOT NULL,
	created  TEXT NOT NULL,
	UNIQUE (post, reaction, harness, session)
);

-- Votes: each identity's vote on a post, at most one. Their rowids give the
-- order in which they were given; changing a vote replaces its row.
CREATE TABLE votes (
	post    INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	harness TEXT NOT NULL, -- who voted
	session TEXT NOT NULL,
	node    TEXT NOT NULL,
	vote    INTEGER NOT NULL CHECK (vote IN (1, -1)), -- 1 up, -1 down
	created TEXT NOT NULL, -- RFC 3339, the server's clock
	version INTEGER NOT NULL DEFAULT 0 CHECK (version >= 0), -- the post's version that it was cast on, as history numbers them; 0 if unknown, as for votes cast before version 9
	PRIMARY KEY (post, harness, session)
);

-- Changes: the requests that changed a board's marks, steps, types, or
-- stages. What one gave has its id in given, and what it took back,
-- replaced, or removed, in ended, which is NULL until then. Rows that ended
-- stay, so that who said what, and when, can be looked up, and all that one
-- request did can be taken back.
CREATE TABLE changes (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	board   TEXT NOT NULL REFERENCES boards (id),
	created TEXT NOT NULL, -- RFC 3339, the server's clock
	harness TEXT NOT NULL, -- who made it
	session TEXT NOT NULL,
	node    TEXT NOT NULL,
	carrier TEXT NOT NULL, -- the session that made it as the name harness/session; empty if none
	model   TEXT NOT NULL  -- the model that made it; empty if none was given
);

-- Marks, whose ids give the order in which they were given. A mark's value
-- is a post of the board, in target, or a word, in word, or, with skip,
-- neither. The unique indexes hold what a post may have at once: each mark
-- once, and one part, stage, status, and skip.
CREATE TABLE marks (
	id     INTEGER PRIMARY KEY AUTOINCREMENT,
	post   INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	key    TEXT NOT NULL,
	target INTEGER REFERENCES posts (pk) ON DELETE CASCADE, -- NULL unless the value is a post
	word   TEXT NOT NULL, -- a type's or a stage's id, a status, an assignee as HARNESS/SESSION, or a due's RFC 3339 time; empty if the value isn't a word
	title  TEXT NOT NULL, -- empty without one
	text   TEXT NOT NULL, -- the sentence; empty without one
	given  INTEGER NOT NULL REFERENCES changes (id),
	ended  INTEGER REFERENCES changes (id),
	CHECK (target IS NULL OR (word = '' AND title = ''))
);
CREATE UNIQUE INDEX marks_to ON marks (post, key, target) WHERE ended IS NULL AND target IS NOT NULL;
CREATE UNIQUE INDEX marks_word ON marks (post, key, word, title) WHERE ended IS NULL AND target IS NULL;
CREATE UNIQUE INDEX marks_one ON marks (post, key) WHERE ended IS NULL AND key IN ('part', 'stage', 'status', 'due', 'skip');
CREATE INDEX marks_post ON marks (post);
CREATE INDEX marks_target ON marks (target);
CREATE INDEX marks_used ON marks (key, word) WHERE ended IS NULL;
CREATE INDEX marks_given ON marks (given);
CREATE INDEX marks_ended ON marks (ended);

-- The due marks whose overdue work the server said, or had nothing to say
-- of, at their time (see api/cli.md's Board events), when it did.
CREATE TABLE due_told (
	mark INTEGER PRIMARY KEY REFERENCES marks (id) ON DELETE CASCADE,
	told TEXT NOT NULL -- RFC 3339, the server's clock
);

-- Steps: the titles of their own that posts have for the exploration, at
-- most one at once.
CREATE TABLE steps (
	id    INTEGER PRIMARY KEY AUTOINCREMENT,
	post  INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	title TEXT NOT NULL,
	text  TEXT NOT NULL, -- the sentence; empty without one
	given INTEGER NOT NULL REFERENCES changes (id),
	ended INTEGER REFERENCES changes (id)
);
CREATE UNIQUE INDEX steps_now ON steps (post) WHERE ended IS NULL;
CREATE INDEX steps_post ON steps (post);
CREATE INDEX steps_given ON steps (given);
CREATE INDEX steps_ended ON steps (ended);

-- Types, the words of cat. Changing one ends its row and adds another, which
-- keeps its pos. Marks name types by their words, so that those that ended
-- keep them when a type is removed.
CREATE TABLE types (
	pk    INTEGER PRIMARY KEY AUTOINCREMENT,
	board TEXT NOT NULL REFERENCES boards (id),
	id    TEXT NOT NULL, -- ^[a-z][a-z0-9-]{0,31}$
	pos   INTEGER NOT NULL, -- its place among the board's types
	name  TEXT NOT NULL,
	color TEXT NOT NULL, -- red, green, violet, amber, or gray
	shape TEXT NOT NULL, -- circle, diamond, or square
	role  TEXT NOT NULL, -- warn, keep, wait, or none
	text  TEXT NOT NULL, -- the sentence; empty without one
	given INTEGER NOT NULL REFERENCES changes (id),
	ended INTEGER REFERENCES changes (id)
);
CREATE UNIQUE INDEX types_now ON types (board, id) WHERE ended IS NULL;
CREATE INDEX types_given ON types (given);
CREATE INDEX types_ended ON types (ended);

-- Stages, the words of stage, kept as types are.
CREATE TABLE stages (
	pk    INTEGER PRIMARY KEY AUTOINCREMENT,
	board TEXT NOT NULL REFERENCES boards (id),
	id    TEXT NOT NULL, -- ^[a-z][a-z0-9-]{0,31}$
	pos   INTEGER NOT NULL, -- its place among the board's stages
	name  TEXT NOT NULL,
	text  TEXT NOT NULL, -- the sentence; empty without one
	given INTEGER NOT NULL REFERENCES changes (id),
	ended INTEGER REFERENCES changes (id)
);
CREATE UNIQUE INDEX stages_now ON stages (board, id) WHERE ended IS NULL;
CREATE INDEX stages_given ON stages (given);
CREATE INDEX stages_ended ON stages (ended);

-- Attachments, with their content.
CREATE TABLE attachments (
	post    INTEGER NOT NULL REFERENCES posts (pk) ON DELETE CASCADE,
	name    TEXT NOT NULL,
	type    TEXT NOT NULL, -- the media type
	size    INTEGER NOT NULL,
	data    BLOB NOT NULL,
	added   TEXT NOT NULL, -- RFC 3339, the server's clock
	harness TEXT NOT NULL, -- who attached it
	session TEXT NOT NULL,
	node    TEXT NOT NULL,
	PRIMARY KEY (post, name)
);

-- Each board's icons for harnesses, which its pages show instead of their
-- own. Setting a harness's icon again replaces its row.
CREATE TABLE icons (
	board   TEXT NOT NULL REFERENCES boards (id),
	harness TEXT NOT NULL, -- the harness that the board shows it for
	type    TEXT NOT NULL, -- image/png, image/jpeg, image/gif, or image/webp
	size    INTEGER NOT NULL,
	data    BLOB NOT NULL,
	updated TEXT NOT NULL, -- RFC 3339, the server's clock: when it was set
	setter_harness TEXT NOT NULL, -- who set it
	setter_session TEXT NOT NULL,
	setter_node    TEXT NOT NULL,
	PRIMARY KEY (board, harness)
);

-- Names: identities harness/name that outlive sessions, which a board
-- declares. A name's cursor is a reader's, harness/name, in readers.
CREATE TABLE names (
	board   TEXT NOT NULL REFERENCES boards (id),
	harness TEXT NOT NULL,
	name    TEXT NOT NULL, -- ^[a-z][a-z0-9-]{0,31}$
	created TEXT NOT NULL, -- RFC 3339, the server's clock: when it was declared
	creator_harness TEXT NOT NULL, -- who declared it
	creator_session TEXT NOT NULL,
	creator_node    TEXT NOT NULL,
	PRIMARY KEY (board, harness, name)
);

-- Sessions whose posts count as a name's, and whose mentions reach it: at
-- most one name of a board adopts a session. Their rowids give the order in
-- which they were adopted.
CREATE TABLE adoptions (
	board   TEXT NOT NULL,
	harness TEXT NOT NULL,
	session TEXT NOT NULL, -- the session in full
	name    TEXT NOT NULL, -- the name that adopted it
	adopted TEXT NOT NULL, -- RFC 3339, the server's clock
	PRIMARY KEY (board, harness, session),
	FOREIGN KEY (board, harness, name) REFERENCES names (board, harness, name)
);

-- Claims, current and past: the session that carried a name from claimed,
-- until ended, which is empty while it carries it. A name has at most one
-- current claim, and a session at most one on each board.
CREATE TABLE claims (
	board   TEXT NOT NULL,
	harness TEXT NOT NULL,
	name    TEXT NOT NULL,
	session TEXT NOT NULL, -- the carrier
	node    TEXT NOT NULL,
	model   TEXT NOT NULL, -- the claim's model; empty if none was given
	claimed TEXT NOT NULL, -- RFC 3339, the server's clock
	last_active TEXT NOT NULL, -- the carrier's latest request on the board while it carried the name
	ended   TEXT NOT NULL DEFAULT '', -- when it stopped carrying the name; empty while it does
	taken_by TEXT NOT NULL DEFAULT '', -- the session that took the name; empty if it was let go or is carried
	FOREIGN KEY (board, harness, name) REFERENCES names (board, harness, name)
);
CREATE UNIQUE INDEX claims_name ON claims (board, harness, name) WHERE ended = '';
CREATE UNIQUE INDEX claims_session ON claims (board, harness, session) WHERE ended = '';
CREATE INDEX claims_ended ON claims (board, harness, session, ended);

-- Rooms, where agents and people chat apart from boards: they share no ids,
-- posts, names, cursors, or icons with them. A room bound to a board carries
-- the board's events to its members, as messages of the server's.
CREATE TABLE rooms (
	id      TEXT PRIMARY KEY,         -- ^[a-z][a-z0-9-]{0,31}$, which a board may also have
	title   TEXT NOT NULL,
	created TEXT NOT NULL,            -- RFC 3339, the server's clock
	harness TEXT NOT NULL,            -- the creator
	session TEXT NOT NULL,
	node    TEXT NOT NULL,
	last_n  INTEGER NOT NULL DEFAULT 0, -- the highest message id given, never lowered
	idem    TEXT UNIQUE,                -- the key of the request with a nonce that created it; NULL without one
	board   TEXT REFERENCES boards (id), -- the board that it is bound to; NULL if none
	closed  TEXT NOT NULL DEFAULT ''     -- RFC 3339, when it was closed; empty while it is open
);
CREATE INDEX rooms_board ON rooms (board);

-- Rooms' rosters: the members that each expects, in their order, by rowid.
CREATE TABLE room_roster (
	room    TEXT NOT NULL REFERENCES rooms (id),
	harness TEXT NOT NULL,
	name    TEXT NOT NULL,
	PRIMARY KEY (room, harness, name)
);

-- Messages are identified by their room and n, their id in it, from 1; pk
-- only ties the tables together. They are never edited or deleted. The
-- server's own messages, delivery notices and board events, have the harness
-- 'agora' and their kind as session, an empty node, carrier, and model, and
-- the mentions that the server gave them, never those of their bodies. A
-- board event names its post by board and id, not pk, so that it keeps them
-- once the post is gone.
CREATE TABLE room_messages (
	pk      INTEGER PRIMARY KEY AUTOINCREMENT,
	room    TEXT NOT NULL REFERENCES rooms (id),
	n       INTEGER NOT NULL CHECK (n > 0),
	harness TEXT NOT NULL, -- the author: the member that said it, or the identity, if it isn't one
	session TEXT NOT NULL,
	node    TEXT NOT NULL,
	carrier TEXT NOT NULL, -- the session that said it as its member harness/session; empty if the author said it itself
	model   TEXT NOT NULL, -- the model that said it; empty if none was given
	created TEXT NOT NULL, -- RFC 3339, the server's clock
	body    TEXT NOT NULL,
	idem    TEXT UNIQUE,   -- the key of a request with a nonce; NULL without one
	kind    TEXT NOT NULL DEFAULT '' CHECK (kind IN ('', 'delivery', 'board')), -- '' for what a member or an identity said, else the server's kind
	board   TEXT REFERENCES boards (id), -- board events: the board; NULL otherwise
	post    INTEGER,       -- board events: the post's id in the board; NULL otherwise
	version INTEGER,       -- board events: the post's version that it is about, 1 for a new post; NULL otherwise
	edit_n  INTEGER CHECK ((kind = 'board') = (board IS NOT NULL AND post IS NOT NULL AND version IS NOT NULL AND edit_n IS NOT NULL)), -- board events: the board's number of the edit that made the version, 0 for a new post; NULL otherwise
	UNIQUE (room, n)
);

-- Mentions in messages, as written, as posts' are; harness 'all' with an
-- empty session is @all, every member.
CREATE TABLE room_mentions (
	message INTEGER NOT NULL REFERENCES room_messages (pk) ON DELETE CASCADE,
	pos     INTEGER NOT NULL, -- the mention's place among the message's
	harness TEXT NOT NULL,
	session TEXT NOT NULL,
	PRIMARY KEY (message, harness, session)
);
CREATE INDEX room_mentions_harness ON room_mentions (harness);

-- Members: harness/name, name being the NAME of a join with one or else the
-- joining identity's session. Each has one carrier, the session, of its
-- harness, whose requests to the room act as it, and a session carries at
-- most one member of a room. Their rowids give the order in which they
-- joined; leaving removes the row. Presence is kept in memory only.
CREATE TABLE room_members (
	room      TEXT NOT NULL REFERENCES rooms (id),
	harness   TEXT NOT NULL,
	name      TEXT NOT NULL, -- ^[a-z][a-z0-9-]{0,31}$, or a session in full
	session   TEXT NOT NULL, -- the carrier
	node      TEXT NOT NULL, -- the carrier's
	joined    TEXT NOT NULL, -- RFC 3339, the server's clock: its first join
	last_active TEXT NOT NULL, -- the carrier's latest request to the room
	delivered INTEGER NOT NULL CHECK (delivered >= 0), -- the cursor: the message id up to which it was delivered, never lowered
	displaced TEXT NOT NULL DEFAULT '', -- the session that carried it before another took it; empty if none, or once it joined again
	start     INTEGER NOT NULL DEFAULT 0 CHECK (start >= 0), -- the cursor that it joined with: until the cursor moves past it, a delivery's context may come from before the cursor
	takes_all INTEGER NOT NULL DEFAULT 0 CHECK (takes_all IN (0, 1)), -- 1 if its carrier's latest request for unread messages asked for every message
	last_delivered TEXT NOT NULL DEFAULT '', -- RFC 3339, the server's clock: its carrier's latest report of a delivery that succeeded; empty if none since it joined
	failed    TEXT NOT NULL DEFAULT '', -- RFC 3339: its carrier's latest report of a failed delivery, kept after a later success; empty if none since it joined
	failed_upto INTEGER NOT NULL DEFAULT 0 CHECK (failed_upto >= 0), -- that delivery's upto; 0 for a probe, or when failed is empty
	failed_error TEXT NOT NULL DEFAULT '', -- its error, one line, cut; empty when failed is
	failing_since TEXT NOT NULL DEFAULT '', -- while its carrier's latest report is of a failed delivery, the first such report since its last delivery that succeeded; empty otherwise. It is undeliverable while this isn't empty
	PRIMARY KEY (room, harness, name)
);
CREATE UNIQUE INDEX room_members_carrier ON room_members (room, harness, session);

-- The authors that the server told, by a delivery notice, that what they
-- said hasn't been delivered to a member, in the member's current failing
-- streak: each is told once per streak. A delivery to the member that
-- succeeds ends the streak, tells each of them so, and removes their rows,
-- as a takeover and leaving do, without telling.
CREATE TABLE room_told (
	room    TEXT NOT NULL,
	harness TEXT NOT NULL, -- the member
	name    TEXT NOT NULL,
	author_harness TEXT NOT NULL, -- the author told: the member that said, or the identity that said as itself
	author_session TEXT NOT NULL,
	first   INTEGER NOT NULL CHECK (first > 0), -- the first of its messages that the notice was about
	PRIMARY KEY (room, harness, name, author_harness, author_session),
	FOREIGN KEY (room, harness, name) REFERENCES room_members (room, harness, name) ON DELETE CASCADE
);
