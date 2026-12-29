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

FastAPI microservices (Python), a Vue 3 + Vite frontend, Postgres, RustFS and Valkey. `README.md` has the full port, environment variable and endpoint tables. Each component has a skill in `.claude/skills/` saying what it does and why; update it when that changes.

| Path | Role |
|---|---|
| `src/services/authorization-server` | Login; issues and introspects tokens (JWT, cached in Valkey) |
| `src/services/user-manager` | User accounts |
| `src/services/receipt-manager` | Receipt metadata; the core domain |
| `src/services/file-vault` | File bytes in RustFS, file metadata in Postgres |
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
make ensure-environment  # start Postgres, RustFS and Valkey in Docker
make run-solution        # start everything in the background; UI on http://localhost:8080
make run-receipt-manager # one service (same pattern for the others)
make cleanup             # stops the Python services and DELETES the containers and all local data in them
pre-commit run --all-files
```

Logs go to `logs/<service>.log`. `make run-solution` restarts whatever is already running and keeps the data; `make close-services` stops only the Python services.

## Change workflow

Follow this for every prompt that changes code or configuration. It is a standing request from the user to use these subagents. Skip it for questions, and for edits that only touch documentation or comments. Subagents do not run this workflow themselves.

1. The main agent makes the change. If it changes behaviour that can be tested, start `test-case-designer` in the background first, with the user's request.
2. When the change is finished, run `deployment-engineer` and, if there are test cases, `test-writer` in parallel. Tell each what was asked and which files changed, and give `test-writer` the cases.
3. When those are done, run `security-reviewer` on everything that changed, including deployment files. In parallel, send the cases and the test files to `test-case-designer` to verify coverage.
4. If any verdict is `CHANGES NEEDED`, fix the problems, then rerun every agent whose verdict the fix could affect.
5. The task is complete when every agent that applied returns `VERDICT: PASS` on the final code. After three rounds without that, stop and tell the user what is unresolved. Never report it as complete.

End with one line per agent: its verdict, or why it was skipped.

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

Functional:
- Python dependencies other than `sqlmodel` are not pinned, so a new release can break a service.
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
