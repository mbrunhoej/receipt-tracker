package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"common/postgres"
)

// The longest values the columns hold, in characters.
const (
	MaxNameLength = 60
	MaxShopLength = 100
	// MaxFileNameLength is not a limit of the column. file-vault refuses longer names.
	MaxFileNameLength = 255
)

// How much one user can store. They are far above normal use, and keep one user from filling the
// database or making the list of receipts too large to answer with.
const (
	MaxReceipts        = 10_000
	MaxFilesPerReceipt = 50
	// MaxAttachments is for all receipts of a user together, because one file can be on many.
	MaxAttachments = 10_000
)

// ErrTooManyReceipts means that the owner already has MaxReceipts.
var ErrTooManyReceipts = errors.New("too many receipts")

// ErrTooManyFiles means that the receipt already has MaxFilesPerReceipt, or its owner MaxAttachments.
var ErrTooManyFiles = errors.New("too many files on the receipt")

// ErrReceiptNotFound means that the owner has no receipt with the requested id.
var ErrReceiptNotFound = errors.New("receipt not found")

// ErrFileNotAttached means that the owner has no receipt with the requested id and file.
var ErrFileNotAttached = errors.New("file not attached")

// File is a file in file-vault that is attached to a receipt. ID is its id there.
type File struct {
	ID   int32
	Name string
	Type string
	Size int32
}

// NewReceipt is a receipt to store. Nil means the value is not known.
type NewReceipt struct {
	OwnerID                    string
	Name                       string
	Shop                       *string
	PurchaseDate               *time.Time
	RightOfComplaintExpiration *time.Time
	WarrantyExpiration         *time.Time
}

// Receipt is a stored receipt.
type Receipt struct {
	NewReceipt
	ID         int32
	Identifier *string
	CreatedAt  *time.Time
	UpdatedAt  *time.Time
	Files      []File
}

// CountReceipts returns how many receipts the owner has.
func (s *Store) CountReceipts(ctx context.Context, ownerID string) (int64, error) {
	var count int64
	err := s.pool.QueryRow(postgres.Named(ctx, "count_receipts"), "SELECT count(*) FROM receipts WHERE owner_id = $1", ownerID).
		Scan(&count)
	return count, err
}

// ListReceipts returns the owner's receipts, oldest first. It skips the first start receipts and
// returns at most amount; nil means from the beginning and without a limit.
func (s *Store) ListReceipts(
	ctx context.Context, ownerID string, start, amount *int64,
) ([]Receipt, error) {
	rows, err := s.pool.Query(postgres.Named(ctx, "list_receipts"),
		`SELECT id, owner_id, name, "rightOfComplaintExpiration", "warrantyExpiration",
			"purchaseDate", identifier, shop, created_at, updated_at
		FROM receipts WHERE owner_id = $1 ORDER BY id OFFSET $2 LIMIT $3`,
		ownerID, start, amount)
	if err != nil {
		return nil, err
	}
	receipts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Receipt, error) {
		var r Receipt
		var complaint, warranty, purchase, created, updated pgtype.Timestamptz
		err := row.Scan(&r.ID, &r.OwnerID, &r.Name, &complaint, &warranty, &purchase,
			&r.Identifier, &r.Shop, &created, &updated)
		r.RightOfComplaintExpiration = toTime(complaint)
		r.WarrantyExpiration = toTime(warranty)
		r.PurchaseDate = toTime(purchase)
		r.CreatedAt = toTime(created)
		r.UpdatedAt = toTime(updated)
		return r, err
	})
	if err != nil || len(receipts) == 0 {
		return receipts, err
	}
	return receipts, s.addFiles(ctx, receipts)
}

// addFiles fills in the files of the receipts, in the order they were uploaded.
func (s *Store) addFiles(ctx context.Context, receipts []Receipt) error {
	ids := make([]int32, len(receipts))
	byID := make(map[int32]*Receipt, len(receipts))
	for i := range receipts {
		ids[i] = receipts[i].ID
		byID[receipts[i].ID] = &receipts[i]
	}
	// Query reports its error through the rows, so ForEachRow returns it.
	rows, _ := s.pool.Query(postgres.Named(ctx, "add_files"),
		`SELECT receipt_id, file_id, name, type, size FROM receipt_files
		WHERE receipt_id = ANY($1) ORDER BY file_id`, ids)
	var receiptID int32
	var file File
	_, err := pgx.ForEachRow(rows,
		[]any{&receiptID, &file.ID, &file.Name, &file.Type, &file.Size}, func() error {
			receipt := byID[receiptID]
			receipt.Files = append(receipt.Files, file)
			return nil
		})
	return err
}

// toTime returns nil for NULL. The Python version stored its earliest and latest times as
// infinity, which pgx cannot scan into a time.Time, so they are turned back here.
func toTime(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	switch value.InfinityModifier {
	case pgtype.NegativeInfinity:
		value.Time = time.Date(1, time.January, 1, 0, 0, 0, 0, time.UTC)
	case pgtype.Infinity:
		value.Time = time.Date(9999, time.December, 31, 23, 59, 59, 999999000, time.UTC)
	}
	return &value.Time
}

// InsertReceipt stores a new receipt and returns its id. It returns ErrTooManyReceipts if the owner
// may not have more. Simultaneous requests can exceed that number by a few.
func (s *Store) InsertReceipt(ctx context.Context, r NewReceipt) (int32, error) {
	var id int32
	err := s.pool.QueryRow(postgres.Named(ctx, "insert_receipt"),
		`INSERT INTO receipts (owner_id, name, "rightOfComplaintExpiration", "warrantyExpiration",
			"purchaseDate", shop, created_at, updated_at)
		SELECT $1::varchar, $2::varchar, $3::timestamptz, $4::timestamptz, $5::timestamptz,
			$6::varchar, now(), now()
		WHERE (SELECT count(*) FROM receipts WHERE owner_id = $1) < $7::bigint
		RETURNING id`,
		r.OwnerID, r.Name, r.RightOfComplaintExpiration, r.WarrantyExpiration, r.PurchaseDate, r.Shop,
		int64(MaxReceipts)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrTooManyReceipts
	}
	return id, err
}

// UpdateReceipt replaces the values of one of the owner's receipts. It returns ErrReceiptNotFound
// if the owner has no such receipt.
func (s *Store) UpdateReceipt(ctx context.Context, id int32, r NewReceipt) error {
	result, err := s.pool.Exec(postgres.Named(ctx, "update_receipt"),
		`UPDATE receipts SET name = $3, "rightOfComplaintExpiration" = $4,
			"warrantyExpiration" = $5, "purchaseDate" = $6, shop = $7, updated_at = now()
		WHERE id = $1 AND owner_id = $2`,
		id, r.OwnerID, r.Name, r.RightOfComplaintExpiration, r.WarrantyExpiration, r.PurchaseDate,
		r.Shop)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrReceiptNotFound
	}
	return nil
}

// AttachFile links a file to one of the owner's receipts. It returns ErrReceiptNotFound if the
// owner has no such receipt, and ErrTooManyFiles if it is full. Attaching the same file again only refreshes its name.
func (s *Store) AttachFile(ctx context.Context, ownerID string, receiptID int32, file File) error {
	// The update makes a repeated attachment count as one row, so that zero rows can only mean
	// that there is no such receipt or that a limit is reached.
	result, err := s.pool.Exec(postgres.Named(ctx, "attach_file"),
		`INSERT INTO receipt_files (receipt_id, file_id, name, type, size)
		SELECT id, $3, $4, $5, $6 FROM receipts WHERE id = $1 AND owner_id = $2
			AND (SELECT count(*) FROM receipt_files WHERE receipt_id = $1 AND file_id <> $3) < $7::bigint
			AND (SELECT count(*) FROM receipt_files f JOIN receipts r ON r.id = f.receipt_id
				WHERE r.owner_id = $2 AND (f.receipt_id, f.file_id) <> ($1, $3)) < $8::bigint
		ON CONFLICT (receipt_id, file_id) DO UPDATE SET name = EXCLUDED.name`,
		receiptID, ownerID, file.ID, file.Name, file.Type, file.Size, int64(MaxFilesPerReceipt),
		int64(MaxAttachments))
	if err != nil || result.RowsAffected() > 0 {
		return err
	}
	var exists bool
	err = s.pool.QueryRow(postgres.Named(ctx, "receipt_exists"),
		"SELECT EXISTS (SELECT FROM receipts WHERE id = $1 AND owner_id = $2)", receiptID, ownerID).
		Scan(&exists)
	if err != nil {
		return err
	}
	if exists {
		return ErrTooManyFiles
	}
	return ErrReceiptNotFound
}

// IsFileShared says whether a file on one of the owner's receipts is on another receipt too. It
// returns ErrFileNotAttached if the owner has no such receipt with that file.
func (s *Store) IsFileShared(
	ctx context.Context, ownerID string, receiptID, fileID int32,
) (bool, error) {
	var shared bool
	err := s.pool.QueryRow(postgres.Named(ctx, "is_file_shared"),
		`SELECT EXISTS (SELECT FROM receipt_files o WHERE o.file_id = $3 AND o.receipt_id <> $1)
		FROM receipt_files f JOIN receipts r ON r.id = f.receipt_id
		WHERE f.receipt_id = $1 AND r.owner_id = $2 AND f.file_id = $3`,
		receiptID, ownerID, fileID).Scan(&shared)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrFileNotAttached
	}
	return shared, err
}

// RenameFile changes the name of a file on all of the owner's receipts that have it.
func (s *Store) RenameFile(ctx context.Context, ownerID string, fileID int32, name string) error {
	_, err := s.pool.Exec(postgres.Named(ctx, "rename_file"),
		`UPDATE receipt_files f SET name = $3 FROM receipts r
		WHERE r.id = f.receipt_id AND r.owner_id = $1 AND f.file_id = $2`,
		ownerID, fileID, name)
	return err
}

// DetachFile removes the link between a file and one of the owner's receipts. Removing one that
// does not exist is not an error.
func (s *Store) DetachFile(ctx context.Context, ownerID string, receiptID, fileID int32) error {
	_, err := s.pool.Exec(postgres.Named(ctx, "detach_file"),
		`DELETE FROM receipt_files f USING receipts r
		WHERE r.id = f.receipt_id AND f.receipt_id = $1 AND r.owner_id = $2 AND f.file_id = $3`,
		receiptID, ownerID, fileID)
	return err
}
