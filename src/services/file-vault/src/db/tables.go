package db

// The schema matches the one the earlier Python version created, so its databases keep working.
// It creates missing tables and does not alter existing ones.
const createFilesTable = `
CREATE TABLE IF NOT EXISTS files (
	id SERIAL PRIMARY KEY,
	owner_id INTEGER NOT NULL,
	name VARCHAR NOT NULL,
	size INTEGER NOT NULL,
	uuid VARCHAR NOT NULL,
	type VARCHAR NOT NULL,
	created_at TIMESTAMP WITH TIME ZONE
);
CREATE INDEX IF NOT EXISTS ix_files_owner_id ON files (owner_id);
CREATE UNIQUE INDEX IF NOT EXISTS ix_files_uuid ON files (uuid);`
