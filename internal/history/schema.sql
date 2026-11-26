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
