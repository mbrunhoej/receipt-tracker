# Receipt Tracker

## Intent

A simple, self-hosted system for keeping track of purchase receipts and the deadlines attached to them. A user should be able to:

1. Register and sign in.
2. Record a purchase: name, shop, purchase date, right-of-complaint expiry, warranty expiry.
3. Attach documents to it (a photo or PDF of the receipt).
4. Find it again later, and see whether it can still be complained about or claimed under warranty.

The deadlines are what set this apart from plain file storage. Each user sees only their own receipts and files.

## Status

Development stopped in 2025 and is being resumed with AI assistance.

- **Built:** registration, login, creating and listing receipts, file storage as a standalone service.
- **Not built:** attaching files to receipts (nothing calls file-vault), viewing, editing or deleting a receipt, showing expiry dates in the UI, reminders, automated tests.

## Architecture

FastAPI microservices (Python), a Vue 3 + Vite frontend, Postgres, MinIO and Valkey. `README.md` has the full port, environment variable and endpoint tables. Each component has a skill in `.claude/skills/` saying what it does and why; update it when that changes.

| Path | Role |
|---|---|
| `src/services/authorization-server` | Login; issues and introspects tokens (JWT, cached in Valkey) |
| `src/services/user-manager` | User accounts |
| `src/services/receipt-manager` | Receipt metadata; the core domain |
| `src/services/file-vault` | File bytes in MinIO, file metadata in Postgres |
| `src/services/gateway` | Routes `/{service}/...` between services |
| `src/services/landing-page` | The whole web UI, despite the name |
| `src/common` | Shared package: auth, cache, database engine |
| `deploy/local`, `deploy/helm` | Local nginx and gateway config; Kubernetes chart |

- Browser traffic goes through nginx (`/api/<service>/...`) straight to each service. The gateway carries only service-to-service calls. The README diagram is wrong on this.
- Each service with a database owns a separate Postgres database. Never read another service's database; call its API.
- Protected endpoints take the token through `common.authentication.oauth2_scheme`, then call `validate_token`, which introspects it through the gateway. Take the owner from the validated token, never from request input.
- Tables are made with `create_all` at startup. There are no migrations, so changing a model does not alter an existing table.

## Commands

```bash
make install             # Python dependencies, plus src/common as editable
make ensure-environment  # start Postgres, MinIO and Valkey in Docker
make run-solution        # start everything in the background; UI on http://localhost:8080
make run-receipt-manager # one service (same pattern for the others)
make cleanup             # DELETES the containers and all local data in them
pre-commit run --all-files
```

Logs go to `logs/<service>.log`. `make cleanup` does not stop the Python services.

## Conventions

- Backend services share a layout: `main.py` (startup), `api.py` (routes), `configuration.py` (environment variables), `db/queries.py`, `db/tables/`. Follow it.
- Black with line length 100, isort with the black profile, type hints throughout. CI also runs mypy.
- Put code in `src/common` only when more than one service needs it.

## Known problems

Found by reading the code, except those marked (tested). Delete entries as they are fixed.

Security:
- `GET /user/{username}` is unauthenticated, returns the password hash, and is reachable through nginx.
- The JWT payload contains the password hash, and tokens are written to the logs.
- file-vault has no authentication and trusts the `owner_id` it is given.
- Introspection checks `if not id` (the builtin) instead of `user_id`, and the JWT has no `exp`, so expired tokens still count as active.

Functional:
- receipt-manager does not start with sqlmodel 0.0.58: the `name` field in `db/tables/receipts.py` passes `type_`, which SQLModel rejects (tested). Dependencies are not pinned.
- Creating a receipt always fails (tested with the problem above bypassed). Dates give a 400, because `import datetime` in `api.py` shadows `from datetime import datetime`. Blank dates give a 422, because the form fields have no defaults.
- An invalid token gives a 500 instead of a 401, because `validate_token` raises a plain `Exception` (tested).
- `Root.vue` sends the token in the body but introspection expects a Bearer header, so `/` always redirects to login.
- `ReceiptList.vue` pagination does not work, and its date and document-count columns do not match the API's fields.
- The gateway decodes request bodies as UTF-8, which breaks binary uploads.
- Local nginx has no file-vault route.
- CI builds images only on `main`, but the default branch is `initial`. The workflows also reference `Dockerfile` while the files are named `dockerfile`.
- The backend dockerfiles never install `src/common`, which every backend service except the gateway imports, so those images cannot start.

Helm chart:
- The receipt-manager ConfigMap uses user-manager's values, including its database, and has no `GATEWAY_URL`.
- `GATEWAY_URL` has no `http://`, which `requests` needs.
- The gateway gets neither `SERVICES_FILE_PATH` nor `PORT`, so it looks for the wrong file and listens on 8000 instead of 8080.
- The database name `user-manager` is not quoted in `CREATE DATABASE`, so the hyphen is a syntax error.
- The signing key is regenerated on every upgrade.
- No workflow builds the landing-page image.
