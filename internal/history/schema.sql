-- Version 1. The tables may already exist from before the file was versioned.
CREATE TABLE IF NOT EXISTS readings (
	id     INTEGER PRIMARY KEY,
	at     TEXT NOT NULL,
	oracle TEXT NOT NULL,
	params TEXT NOT NULL,
	result TEXT NOT NULL,
	text   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS readings_oracle_id ON readings (oracle, id);
CREATE TABLE IF NOT EXISTS profiles (
	name   TEXT PRIMARY KEY,
	params TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
ALTER TABLE profiles ADD COLUMN label TEXT NOT NULL DEFAULT '';
ALTER TABLE profiles ADD COLUMN place TEXT NOT NULL DEFAULT '';
ALTER TABLE profiles ADD COLUMN note TEXT NOT NULL DEFAULT '';
-- Unversioned files kept the choice after its profile was removed.
DELETE FROM settings WHERE key = 'default_profile' AND value NOT IN (SELECT name FROM profiles);
-- An unversioned file may hold deleted rows in free space; Open rebuilds it.
INSERT OR REPLACE INTO settings (key, value) VALUES ('vacuum', '');
