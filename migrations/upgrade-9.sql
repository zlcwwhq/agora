-- Brings a database of version 9 to version 10, as schema.sql creates it.
-- The store runs it in the transaction that opens the database.

-- A post has at most one due, as one part, stage, status, and skip.
DROP INDEX marks_one;
CREATE UNIQUE INDEX marks_one ON marks (post, key) WHERE ended IS NULL AND key IN ('part', 'stage', 'status', 'due', 'skip');

-- The due marks whose time came; version 9 has none.
CREATE TABLE due_told (
	mark INTEGER PRIMARY KEY REFERENCES marks (id) ON DELETE CASCADE,
	told TEXT NOT NULL -- RFC 3339, the server's clock
);

PRAGMA user_version = 10;
