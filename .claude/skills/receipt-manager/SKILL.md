---
name: receipt-manager
description: What the receipt-manager service does and why. Use when working in src/services/receipt-manager, or on receipts, purchase dates, warranty or right-of-complaint deadlines, or the receipts table.
---

# receipt-manager

**What:** Stores and lists each user's receipts: name, shop, purchase date, right-of-complaint expiry and warranty expiry. Port 8003, database `receipt_manager`.

**Why:** This is the core of the product. The deadlines are the reason the app exists; the other services support this one.

## How it works

- `GET /receipts` (`start`, `amount`) and `GET /receipt/count` serve the paged list. `POST /receipt` creates one from form fields. `GET /receipt/{id}` is an empty stub; there is no update or delete.
- Every receipt route validates the bearer token through authorization-server and uses the returned user id as `owner_id`.
- The form field is `boughtAt`, but the column and the JSON response call it `shop`.
- `identifier` is a column that nothing sets.

## Rules

- Filter every query by the validated user's id. A new route that looks up a receipt by id must check the owner too.
- `owner_id` is a string here but an integer in file-vault. Settle on one type before linking the two.
- Keep files out of this service. Attachments should reference file-vault ids; that link is not designed yet.
