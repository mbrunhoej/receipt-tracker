---
name: common
description: What the shared Go libraries in src/common do and why. Use when working in src/common, or when code is about to be repeated in a second backend service.
---

# common

**What:** One Go module, `common`, with the code the backend services would otherwise each repeat. It is a library, not a service.

| Package | Holds |
|---|---|
| `common/authentication` | Checking the bearer token through the gateway, for every service with protected routes |
| `common/environment` | Reading strings, ports and URLs from environment variables |
| `common/httpapi` | JSON and FastAPI-style `422` responses, form parsing, root path, timeout and CORS middleware |
| `common/postgres` | The `DATABASE_*` settings, creating the database and tables, the connection pool |
| `common/service` | Logging, startup and graceful shutdown of the process |

**Why:** The services had identical copies of this code, so a fix in one could be missed in another.

## How it works

- Each service's `go.mod` has `replace common => ../../common`, so the code is used straight from this repository and has no version of its own. A change here takes effect in every service at its next build.
- Because of that, a service image can only be built with `src/common` in its build context.
- `httpapi` contains no error response with a service's own shape. Those differ (`error`, `detail`, `status` and `message`, `result` and `message`) and clients depend on them, so each service keeps its own `writeError`.
- CORS origins, allowed methods, body limits and timeouts are passed in by the service.

## Rules

- Move code here only when a second service needs it and it means the same in both. Business rules stay in their service.
- After a change, run the tests of `common` and of every service.
- Services still never read each other's database or import each other's code.
- Only `common/postgres` may import pgx, so that services without a database do not get it in their binary.
