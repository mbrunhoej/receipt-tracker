package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"common/postgres"
)

// ErrFileNotFound means that the owner has no file with the requested id.
var ErrFileNotFound = errors.New("file not found")

// File is the metadata of a stored file. UUID is its object name in the object storage.
type File struct {
	ID        int32
	OwnerID   int32
	Name      string
	Size      int32
	UUID      string
	Type      string
	CreatedAt *time.Time
}

const selectFiles = "SELECT id, owner_id, name, size, uuid, type, created_at FROM files"

// GetFile finds one of the owner's files. It returns ErrFileNotFound if there is none.
func (s *Store) GetFile(ctx context.Context, ownerID, id int32) (File, error) {
	// Query reports its error through the rows, so CollectExactlyOneRow returns it.
	rows, _ := s.pool.Query(postgres.Named(ctx, "get_file"), selectFiles+" WHERE id = $1 AND owner_id = $2", id, ownerID)
	file, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[File])
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, ErrFileNotFound
	}
	return file, err
}

// GetFiles returns the owner's files, oldest first.
func (s *Store) GetFiles(ctx context.Context, ownerID int32) ([]File, error) {
	rows, _ := s.pool.Query(postgres.Named(ctx, "get_files"), selectFiles+" WHERE owner_id = $1 ORDER BY id", ownerID)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[File])
}

// minCountedBytes is what a smaller file counts as, so that the quota also limits how many there are.
const minCountedBytes = 64 << 10

// CountedSize is how much of the owner's quota a file of the given size takes.
func CountedSize(size int64) int64 {
	return max(size, minCountedBytes)
}

// GetUsage returns how much of their quota the owner has used, in bytes.
func (s *Store) GetUsage(ctx context.Context, ownerID int32) (int64, error) {
	var used int64
	err := s.pool.QueryRow(postgres.Named(ctx, "get_usage"),
		"SELECT coalesce(sum(greatest(size, $2::integer)), 0)::bigint FROM files WHERE owner_id = $1",
		ownerID, minCountedBytes).Scan(&used)
	return used, err
}

// InsertFile stores a new file's metadata and returns its id. It ignores ID and CreatedAt.
func (s *Store) InsertFile(ctx context.Context, file File) (int32, error) {
	var id int32
	err := s.pool.QueryRow(postgres.Named(ctx, "insert_file"),
		`INSERT INTO files (owner_id, name, size, uuid, type, created_at)
		VALUES ($1, $2, $3, $4, $5, now()) RETURNING id`,
		file.OwnerID, file.Name, file.Size, file.UUID, file.Type).Scan(&id)
	return id, err
}

// RenameFile changes the name of one of the owner's files. It returns ErrFileNotFound if there is
// none.
func (s *Store) RenameFile(ctx context.Context, ownerID, id int32, name string) error {
	result, err := s.pool.Exec(postgres.Named(ctx, "rename_file"),
		"UPDATE files SET name = $3 WHERE id = $1 AND owner_id = $2", id, ownerID, name)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrFileNotFound
	}
	return nil
}

// DeleteFile removes the metadata of one of the owner's files. Removing one that does not exist is
// not an error.
func (s *Store) DeleteFile(ctx context.Context, ownerID, id int32) error {
	_, err := s.pool.Exec(postgres.Named(ctx, "delete_file"), "DELETE FROM files WHERE id = $1 AND owner_id = $2", id, ownerID)
	return err
}
