package db

// The receipts table matches the one the earlier Python version created, so its databases keep working.
// receipt_files links receipts to files in file-vault, and copies what the receipt list shows of
// them. The SQL creates missing tables and does not alter existing ones.
const createTables = `
CREATE TABLE IF NOT EXISTS receipts (
	id SERIAL PRIMARY KEY,
	owner_id VARCHAR NOT NULL,
	name VARCHAR(60) NOT NULL,
	"rightOfComplaintExpiration" TIMESTAMP WITH TIME ZONE,
	"warrantyExpiration" TIMESTAMP WITH TIME ZONE,
	"purchaseDate" TIMESTAMP WITH TIME ZONE,
	identifier VARCHAR,
	shop VARCHAR(100),
	created_at TIMESTAMP WITH TIME ZONE,
	updated_at TIMESTAMP WITH TIME ZONE
);
CREATE INDEX IF NOT EXISTS ix_receipts_owner_id ON receipts (owner_id);
CREATE TABLE IF NOT EXISTS receipt_files (
	receipt_id INTEGER NOT NULL REFERENCES receipts (id) ON DELETE CASCADE,
	file_id INTEGER NOT NULL,
	name VARCHAR NOT NULL,
	type VARCHAR NOT NULL,
	size INTEGER NOT NULL,
	PRIMARY KEY (receipt_id, file_id)
);`
