package db

// The schema matches the one the earlier Python version created, so its databases keep working.
// It creates missing tables and does not alter existing ones.
const createUsersTable = `
CREATE TABLE IF NOT EXISTS users (
	id SERIAL PRIMARY KEY,
	username VARCHAR NOT NULL,
	password_hash VARCHAR NOT NULL,
	created_at TIMESTAMP WITH TIME ZONE,
	updated_at TIMESTAMP WITH TIME ZONE
);
CREATE UNIQUE INDEX IF NOT EXISTS ix_users_username ON users (username);`
