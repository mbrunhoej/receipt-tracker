package db

// Settings are rows and not columns, because there are no migrations: a new setting then needs no
// change to an existing table. The values are text, so that they need not all be numbers.
const createTables = `
CREATE TABLE IF NOT EXISTS system_settings (
	key VARCHAR PRIMARY KEY,
	value VARCHAR NOT NULL
);
CREATE TABLE IF NOT EXISTS user_settings (
	owner_id VARCHAR NOT NULL,
	key VARCHAR NOT NULL,
	value VARCHAR NOT NULL,
	PRIMARY KEY (owner_id, key)
);`
