---
name: file-vault
description: What the file-vault service does and why. Use when working in src/services/file-vault, or on uploads, downloads, attachments, RustFS or object storage.
---

# file-vault

**What:** Stores, returns and deletes files. The bytes go to RustFS and the metadata (name, size, type, owner) to Postgres. Port 8002, database `file_vault`, bucket `receipt-tracker`.

**Why:** Receipts need a photo or PDF as proof of purchase. Keeping bytes in object storage keeps large files out of Postgres, and a separate service keeps storage details out of receipt-manager.

## How it works

- `POST /file` uploads: `file_obj` is multipart form data, while `name` and `owner_id` are query parameters.
- `GET /file?id=` downloads, `GET /file/data?id=` returns metadata, `GET /files/data/all` lists every user's files, `DELETE /file?id=` deletes.
- Each file has two ids: the integer `id` is used in the API, and `uuid` is the object name in RustFS.
- Uploads and downloads are held fully in memory.

## Rules

- Nothing calls this service yet, and it has no authentication. Add token validation and owner checks before connecting it to the UI.
- RustFS and Postgres are written separately, with no shared transaction. Consider what a failure between the two leaves behind.
- Only `object_storage.py` should talk to RustFS. It uses the `minio` Python package because RustFS speaks the same S3 API; the `MINIO_*` settings are named after that client.
