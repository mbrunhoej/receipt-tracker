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

- **Built:** registration, login, creating and listing receipts with the time left on their deadlines, editing receipts, attaching photos and PDFs to receipts, opening, renaming and removing them.
- **Not built:** viewing a single receipt, deleting a receipt, reminders, frontend tests.

## Architecture

Go microservices, a Vue 3 + Vite frontend, Postgres, RustFS and Valkey. `README.md` has the full port, environment variable and endpoint tables. Each component has a skill in `.claude/skills/` saying what it does and why; update it when that changes.

| Path | Role |
|---|---|
| `src/services/authorization-server` | Login; issues and introspects tokens (JWT, cached in Valkey) |
| `src/services/user-manager` | User accounts |
| `src/services/receipt-manager` | Receipt metadata; the core domain |
| `src/services/file-vault` | File bytes in RustFS, file metadata in Postgres |
| `src/services/config-store` | System settings and each user's settings |
| `src/services/gateway` | Routes `/{service}/...` between services |
| `src/services/landing-page` | The whole web UI, despite the name |
| `src/common` | Go libraries the services share: environment variables, token validation, the service key, rate limits, system settings, HTTP helpers, metrics, Postgres setup, startup and shutdown |
| `deploy/local`, `deploy/helm` | Local nginx and gateway config; Kubernetes chart |

- Browser traffic goes through nginx (`/api/<service>/...`) straight to each service. The gateway carries only service-to-service calls. The README diagram is wrong on this.
- Each service with a database owns a separate Postgres database. Never read another service's database; call its API.
- Protected endpoints introspect the bearer token through the gateway before doing anything else; `src/common/authentication` does this for every service. Take the owner from the validated token, never from request input.
- Settings belong in config-store, and other services ask it for them. System settings come from `config.yaml`. Environment variables are only for what a service needs before it can ask (addresses, ports, database access) and for secrets, which must never go in config-store.
- A route that only other services may call goes through `common/servicekey`, because nginx and the HTTPRoute expose every route of a service. The key is `SERVICE_KEY`.
- Every component serves Prometheus metrics on a separate port (`METRICS_PORT`, 9090 in Kubernetes) that nothing may route to from outside. Label values come from a fixed list, never from a client.
- Tables are made at startup (`CREATE TABLE IF NOT EXISTS`). There are no migrations, so changing a definition does not alter an existing table.

## Commands

```bash
make install             # download the Go modules
make ensure-environment  # start Postgres, RustFS and Valkey in Docker
make run-solution        # start everything in the background; UI on http://localhost:8080
make run-receipt-manager # one service (same pattern for the others)
make cleanup             # stops the backend services and DELETES the containers and all local data in them
```

Logs go to `logs/<service>.log`. `make run-solution` restarts whatever is already running and keeps the data; `make close-services` stops only the backend services.

## Change workflow

Follow this for every prompt that changes code or configuration. It is a standing request from the user to use these subagents. Skip it for questions, and for edits that only touch documentation or comments. Subagents do not run this workflow themselves.

1. The main agent makes the change. If it changes behaviour that can be tested, start `test-case-designer` in the background first, with the user's request.
2. When the change is finished, run `deployment-engineer` and, if there are test cases, `test-writer` in parallel. Tell each what was asked and which files changed, and give `test-writer` the cases.
3. When those are done, run `security-reviewer` on everything that changed, including deployment files. In parallel, send the cases and the test files to `test-case-designer` to verify coverage.
4. If any verdict is `CHANGES NEEDED`, fix the problems, then rerun every agent whose verdict the fix could affect.
5. The task is complete when every agent that applied returns `VERDICT: PASS` on the final code. After three rounds without that, stop and tell the user what is unresolved. Never report it as complete.

End with one line per agent: its verdict, or why it was skipped.

## Conventions

- Backend services are written in Go, each its own module, and share a layout under `src/`: `main.go` (startup), `api.go` (routes), `configuration.go` (environment variables), `metrics.go` (its own metrics), `db/connection.go`, `db/queries.go`, `db/tables.go`. Follow it.
- `gofmt` and `go vet` must be clean. Prefer the standard library, and commit `go.mod` and `go.sum`. Tests live in `_test.go` files beside the code.
- Code that several services need goes in the `common` module in `src/common`, which they use through a `replace` in `go.mod`. Services never import each other and otherwise share only HTTP APIs. After changing `common`, test every service. A service that validates tokens must use `common/authentication`.

## Known problems

Found by reading the code, except those marked (tested). Delete entries as they are fixed.

Security:
- While registration is open, a stranger can take all the accounts `max_accounts` allows, and accounts cannot be deleted in the app. Create your own accounts first, then set it to 0.
- Someone with several addresses can block sign-in to a username for 15 minutes at a time, by using up its failed attempts. Addresses that signed in with it in the last 30 days, since the last restart of authorization-server, are not affected.
- Four accounts that upload very slowly at the same time can keep others from uploading, because file-vault takes four uploads at a time. `max_accounts` limits who can do this.

Helm chart:
- The published images date from July 2025, before the services were rewritten in Go, and config-store has none, so the chart's default images do not work until CI publishes new ones.
