-- Brings a database of version 10 to version 11, as schema.sql creates it.
-- The store runs it in the transaction that opens the database.

-- Rooms may be closed; those of version 10 are open.
ALTER TABLE rooms ADD COLUMN closed TEXT NOT NULL DEFAULT '';

-- Rooms' rosters; those of version 10 have none.
CREATE TABLE room_roster (
	room    TEXT NOT NULL REFERENCES rooms (id),
	harness TEXT NOT NULL,
	name    TEXT NOT NULL,
	PRIMARY KEY (room, harness, name)
);

PRAGMA user_version = 11;
