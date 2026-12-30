---
name: file-vault
description: What the file-vault service does and why. Use when working in src/services/file-vault, or on uploads, downloads, attachments, RustFS or object storage.
---

# file-vault

**What:** Stores, returns, renames and deletes files. The bytes go to RustFS and the metadata (name, size, type, owner) to Postgres. Written in Go (`net/http`, pgx and minio-go). Port 8002, database `file_vault`, bucket `receipt-tracker`.

**Why:** Receipts need a photo or PDF as proof of purchase. Keeping bytes in object storage keeps large files out of Postgres, and a separate service keeps storage details out of receipt-manager.

## How it works

- Every route but `/` validates the bearer token first, through `common/authentication`, and works only on the files of its user. Another user's file is answered like one that does not exist.
- `POST /file` uploads: `file_obj` is multipart form data, while `name` is a query parameter.
- `GET /file?id=` downloads, `GET /file/data?id=` returns metadata, `GET /files/data/all` lists the user's files, `PATCH /file?id=` (form field `name`) renames, `DELETE /file?id=` deletes.
- Each file has two ids: the integer `id` is used in the API, and `uuid` is the object name in RustFS.
- Uploads are held in memory and limited to 50 MiB (`413` above that). Four are handled at a time, and one per user (`src/turns.go`); the others wait up to 20 seconds with their body unread, then get `503`.
- Each user has a quota, `storage_quota_mib` in config-store, asked for at every upload (`src/quota.go`). A file counts as at least 64 KiB, so it also limits the number of files. Above it the answer is `413`. If config-store does not answer, the upload fails.
- Downloads are streamed.
- Only pictures (JPEG, PNG, GIF, WebP, HEIC) and PDFs are accepted, `415` otherwise. `src/content_type.go` tells the type from the content, not the name. Files stored earlier may have other types. Downloads are always sent as `application/octet-stream` attachments.
- `src/api.go` has the routes, `src/object_storage.go` the RustFS access, `src/db/` the Postgres access. The API uses both through interfaces, so tests need neither.
- It replaced a Python version. The table definition, object names, response bodies, FastAPI-style `422` bodies and the `200` for deleting an unknown id are kept from it so that existing data and clients keep working. There is no `/docs` page.
- `src/metrics.go` has the metrics. `files_inconsistencies_total` counts the failures between RustFS and Postgres described below. `Statistics` in `src/db/statistics.go` is only for the metrics and is the one query that covers all owners.

## Rules

- The browser uploads and downloads here directly, and receipt-manager reads `/file/data` when a file is attached to a receipt and calls `PATCH /file` and `DELETE /file` when one is renamed or removed. It keeps a copy of the name, so rename attached files through it.
- Take the owner from the token, never from the request, and filter every query by it.
- Do not accept types that can hold scripts, such as SVG and HTML.
- An upload that is never attached to a receipt stays stored, and counts towards the quota. Nothing cleans these up.
- RustFS and Postgres are written separately, with no shared transaction. Consider what a failure between the two leaves behind:
  - Upload writes the object first. If the metadata then fails, the object is left and its uuid is logged. A client that disconnects does not interrupt these two steps, because an object without metadata does not count towards the quota.
  - Delete removes the object first. If the metadata then fails, repeating the delete finishes it.
- Only `object_storage.go` should talk to RustFS. It uses the `minio-go` client because RustFS speaks the same S3 API; the `MINIO_*` settings are named after that client.
- Never put a database or storage error in a response. The Python version did.
- File names come from the uploader. Never write one into a header without encoding it.
