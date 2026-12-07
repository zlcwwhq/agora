-- Brings a database of version 8, of agora v0.9.0 to v0.9.2, to version 9,
-- as schema.sql creates it. The store runs it in the transaction that opens
-- the database.

-- Votes keep the version of the post that they were cast on; those of
-- version 8 have 0, unknown.
ALTER TABLE votes ADD COLUMN version INTEGER NOT NULL DEFAULT 0 CHECK (version >= 0);

-- Rooms may be bound to a board; those of version 8 are bound to none.
ALTER TABLE rooms ADD COLUMN board TEXT REFERENCES boards (id);
CREATE INDEX rooms_board ON rooms (board);

-- The server's own messages; those of version 8 are all said by members or
-- identities.
ALTER TABLE room_messages ADD COLUMN kind TEXT NOT NULL DEFAULT '' CHECK (kind IN ('', 'delivery', 'board'));
ALTER TABLE room_messages ADD COLUMN board TEXT REFERENCES boards (id);
ALTER TABLE room_messages ADD COLUMN post INTEGER;
ALTER TABLE room_messages ADD COLUMN version INTEGER;
ALTER TABLE room_messages ADD COLUMN edit_n INTEGER CHECK ((kind = 'board') = (board IS NOT NULL AND post IS NOT NULL AND version IS NOT NULL AND edit_n IS NOT NULL));

-- Members' receipts, the cursor that they joined with, and whether they take
-- every message. A member of version 8 has no receipts and told nobody,
-- takes the messages for it until its carrier asks again, and is taken to
-- have joined with its cursor as it is, so that its next delivery's context
-- may still come from before it, as version 8's did.
ALTER TABLE room_members ADD COLUMN start INTEGER NOT NULL DEFAULT 0 CHECK (start >= 0);
ALTER TABLE room_members ADD COLUMN takes_all INTEGER NOT NULL DEFAULT 0 CHECK (takes_all IN (0, 1));
ALTER TABLE room_members ADD COLUMN last_delivered TEXT NOT NULL DEFAULT '';
ALTER TABLE room_members ADD COLUMN failed TEXT NOT NULL DEFAULT '';
ALTER TABLE room_members ADD COLUMN failed_upto INTEGER NOT NULL DEFAULT 0 CHECK (failed_upto >= 0);
ALTER TABLE room_members ADD COLUMN failed_error TEXT NOT NULL DEFAULT '';
ALTER TABLE room_members ADD COLUMN failing_since TEXT NOT NULL DEFAULT '';
UPDATE room_members SET start = delivered;

-- The authors told in each member's current failing streak, as schema.sql
-- has them; a member of version 8 fails in none.
CREATE TABLE room_told (
	room    TEXT NOT NULL,
	harness TEXT NOT NULL,
	name    TEXT NOT NULL,
	author_harness TEXT NOT NULL,
	author_session TEXT NOT NULL,
	first   INTEGER NOT NULL CHECK (first > 0),
	PRIMARY KEY (room, harness, name, author_harness, author_session),
	FOREIGN KEY (room, harness, name) REFERENCES room_members (room, harness, name) ON DELETE CASCADE
);

PRAGMA user_version = 9;
