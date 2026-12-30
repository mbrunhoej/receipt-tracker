---
name: user-manager
description: What the user-manager service does and why. Use when working in src/services/user-manager, or on registration, user accounts, username or password rules, or the users table.
---

# user-manager

**What:** Creates user accounts and looks them up. Written in Go (`net/http` and pgx). Port 8004, database `user_manager`.

**Why:** It owns who the users are, while authorization-server owns whether someone is signed in. That keeps account data in one place and lets the login service run without a database.

## How it works

- `POST /user` registers a user from form fields and stores a bcrypt hash of the password.
- `GET /user/{username}` returns the id, username and password hash. It exists so authorization-server can check a password at login, and needs the header `X-Service-Key` with the value of `SERVICE_KEY`; otherwise the answer is `401`. It must not be `404`, which would look like an unknown user. The service does not start without a key of at least 32 characters.
- `GET /` returns service info, if the database answers. It must not tell how many users there are.
- Usernames: 2 to 14 alphanumeric characters, starting with a letter. Passwords: 8 to 63 characters, no spaces. Until December 2026 the minimum was 6, so shorter ones exist and still work at login.
- Passwords are also limited to 72 bytes, the most bcrypt can hash.
- An address can register 10 times an hour, then gets `429`. Only valid input counts, a taken username included. At most two passwords are hashed at a time (`503` after 3 seconds of waiting). The counts are in memory, per replica.
- There can be `max_accounts` accounts, a system setting that it asks config-store for through the gateway at each registration (`src/account_limit.go`). Above that, or with 0, the answer is `403`. If config-store does not answer, nobody can register.
- Changing a password is not implemented.
- `src/api.go` has the routes, `src/validation.go` the username and password rules, `src/db/` the Postgres access. The API uses the store through the `userStore` interface, so tests need no database.
- It replaced a Python version. The table definition, error texts (with their `400: ` prefix and spelling) and FastAPI-style `422` bodies are kept from it so that existing databases and clients keep working. There is no `/docs` page.
- `src/metrics.go` has the metrics. A new rule in `validation.go` needs a name in `ruleLabel`.

## Rules

- The lookup route is meant for internal use only. Never build a browser feature on it, and never add the hash to another response.
- Changing its response shape breaks login in authorization-server.
- Existing hashes were made by Python's `bcrypt` (`$2b$`). authorization-server checks both kinds at login with Go's bcrypt.
- Never put a database error in a response. The Python version did, which leaked password hashes.
