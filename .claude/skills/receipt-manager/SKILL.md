---
name: receipt-manager
description: What the receipt-manager service does and why. Use when working in src/services/receipt-manager, or on receipts, purchase dates, warranty or right-of-complaint deadlines, or the receipts table.
---

# receipt-manager

**What:** Stores and lists each user's receipts: name, shop, purchase date, right-of-complaint expiry and warranty expiry. Written in Go (`net/http` and pgx). Port 8003, database `receipt_manager`.

**Why:** This is the core of the product. The deadlines are the reason the app exists; the other services support this one.

## How it works

- `GET /receipts` (`start`, `amount`) and `GET /receipt/count` serve the paged list. `POST /receipt` creates one from form fields. `GET /receipt/{id}` is a stub that returns `501`; a receipt cannot be deleted.
- `PUT /receipt/{id}` takes the same form as creating and replaces every value, so a field that is left out is cleared. Attached files are not touched.
- Every receipt route validates the bearer token first, through the gateway and authorization-server, and uses the returned user id as `owner_id`. `common/authentication` does the check. A failed check that is not a rejected token gives `500`, never `401`, because the web UI sends the user to login on `401`.
- `src/api.go` has the routes, `src/validation.go` the form, date and paging rules, `src/db/` the Postgres access. The API uses the store and the token check through interfaces, so tests need neither.
- The form field is `boughtAt`, but the column and the JSON response call it `shop`.
- `POST /receipt/{id}/files` (`file_id`) attaches a file the user has already uploaded to file-vault. `src/file_vault.go` looks it up there with the user's own token, which proves that it is theirs. The `receipt_files` table keeps the link and a copy of the name, type and size, so that listing receipts needs no call to file-vault.
- Each user's default periods are in config-store. The web UI fills in the dates with them; `POST /receipt` never does. An older version kept them here, so existing databases still have an unused `settings` table.
- `DELETE /receipt/{id}/files/{file_id}` deletes the file in file-vault with the user's token and then removes the link, so that a failure in between can be repeated. If another receipt has the file too, only the link goes.
- `PATCH /receipt/{id}/files/{file_id}` (`name`) renames the file in file-vault with the user's token, and then the copy of the name on each of the user's receipts that has it, so that a failure in between can be repeated.
- `identifier` is a column that nothing sets.
- Dates are sent as `YYYY-MM-DD` and stored as midnight UTC. Responses write them as `2025-01-31T00:00:00+00:00`.
- It replaced a Python version. The table definition, response fields, date format and FastAPI-style `422` bodies are kept from it so that existing databases and clients keep working. Unlike it, this one accepts only plain dates, answers negative paging with `422`, and never puts database errors in a response. There is no `/docs` page.
- The Python version stored the date 0001-01-01 as `-infinity`. `toTime` in `src/db/queries.go` reads it back.
- `src/metrics.go` has the metrics. `Statistics` in `src/db/statistics.go` is only for them and is the one query that covers all owners. It repeats the deadline states of `deadlines.ts` in the web UI, so change both together.
- A user can have 10,000 receipts, a receipt 50 files, and all receipts of a user together 10,000 attachments (`409` above that). `InsertReceipt` and `AttachFile` in `src/db/queries.go` enforce it in their SQL.

## Rules

- Filter every query by the validated user's id. A new route that looks up a receipt by id must check the owner too.
- `owner_id` is a string here but an integer in file-vault. Never compare the two; ask file-vault with the user's token.
- Keep file contents out of this service. Attachments reference file-vault ids. Deleting a file directly in file-vault does not remove its link here, and renaming it there leaves the old name here, so do both through this service.
