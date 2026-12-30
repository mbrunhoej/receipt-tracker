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
| `common/metrics` | Serving Prometheus metrics on their own port, measuring requests in (`Instrument`) and out (`Transport`), and gauges that are read at each scrape (`OnScrape`) |
| `common/postgres` | The `DATABASE_*` settings, creating the database and tables, the connection pool |
| `common/ratelimit` | Limiting attempts per key in a time window (`Limiter`) and how many run at a time (`Gate`), in memory |
| `common/service` | Logging, startup and graceful shutdown of the process |
| `common/servicekey` | `SERVICE_KEY`, for routes that only other services may call |
| `common/settings` | Reading a system setting from config-store, without a fallback |

**Why:** The services had identical copies of this code, so a fix in one could be missed in another.

## How it works

- `httpapi.WriteJSON` marks every answer `no-store` and `nosniff`. A response written another way needs `httpapi.KeepPrivate`.
- Each service's `go.mod` has `replace common => ../../common`, so the code is used straight from this repository and has no version of its own. A change here takes effect in every service at its next build.
- Because of that, a service image can only be built with `src/common` in its build context.
- `httpapi` contains no error response with a service's own shape. Those differ (`error`, `detail`, `status` and `message`, `result` and `message`) and clients depend on them, so each service keeps its own `writeError`.
- Metrics are package variables on the default Prometheus registry, so a handler can be built many times in one process. Tests must compare the values before and after.
- `metrics.Instrument` goes directly around the `ServeMux`. Middleware in between copies the request, and the route pattern would be lost. It sits inside the CORS middleware, so preflights are not counted.
- `metrics.Instrument` wraps the `ResponseWriter`, which `http.MaxBytesReader` cannot see through. Limit bodies with `httpapi.LimitBody` or `ParseForm`, or the connection stays open after a `413`.
- `common/postgres` measures every query. Give each one a name with `postgres.Named(ctx, "...")`; without it the query counts as `other`.
- An `OnScrape` source gets 4 seconds. If it fails, only its own gauges are missing, and `metrics_read_errors_total` rises.
- CORS origins, allowed methods, body limits and timeouts are passed in by the service.

## Rules

- Move code here only when a second service needs it and it means the same in both. Business rules stay in their service.
- After a change, run the tests of `common` and of every service.
- Services still never read each other's database or import each other's code.
- A label value must come from a short, fixed list: never an id, a name, a path or anything else a client chooses. Do not name a label `service`, `job`, `instance`, `namespace`, `pod`, `container` or `endpoint`, which Prometheus sets itself.
- Only `common/postgres` may import pgx, so that services without a database do not get it in their binary.
