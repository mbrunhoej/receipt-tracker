---
name: authorization-server
description: What the authorization-server service does and why. Use when working in src/services/authorization-server, or on login, tokens, JWTs, introspection, sessions or Valkey.
---

# authorization-server

**What:** Checks passwords, issues access tokens, and tells other services whether a token is valid and whose it is. Written in Go (`net/http`, go-redis and golang-jwt). Port 8001. It has no database, only the Valkey cache.

**Why:** Login lives in one place, so other services never handle passwords or the signing key. They ask this service instead.

## How it works

1. `POST /token` takes a username and password as an OAuth2 password form.
2. It fetches the user from user-manager through the gateway, with `SERVICE_KEY`, and checks the bcrypt hash.
3. It signs a JWT (HS256, `HASHING_KEY`) and stores the user id in Valkey under `<token>:id` for as long as config-store's `tokenExpireSeconds` says. It asks for that at every login, through the gateway, so a change needs no restart here. If config-store does not answer, the login fails with `500`; there is no fallback value.
4. `POST /introspect` takes the token as a Bearer header and returns `active` and `id`.
5. `POST /logout` takes it the same way and deletes the Valkey entry, which ends the token at once.

`GET /` returns service info. There is no `/docs` page.

Guessing passwords is limited in `src/api.go`, within 15 minutes: 30 attempts per client address and 100 failures per username, then `429`. The address limit is the lower one, so that one address cannot lock somebody else out. An address that signed in with a username in the last 30 days is exempt from that username's limit, so that others cannot lock its owner out. At most four passwords are checked at a time; one that waits longer than 3 seconds gets `503`. The counts are in memory, so each replica has its own and a restart clears them.

`src/api.go` has the routes, `src/users.go` the user-manager lookup, `src/settings.go` the config-store lookup, `src/token.go` the JWT and `src/token_store.go` the Valkey access. The API uses the lookups and the store through interfaces, so tests need none of them.

It replaced a Python version. The Valkey key, the JWT format and the introspection response (with `id` as a string) are kept, so its tokens stay valid.

Services call introspection through the gateway; see `src/authentication.go` in receipt-manager.
- `src/metrics.go` has the metrics. They tell an unknown user from a wrong password; the response never may.

## Rules

- The Valkey entry is meant to decide whether a token is still live: the JWT carries no expiry, so a missing entry must mean inactive.
- The JWT holds the user's `id`, `username` and a random `jti`, never the password hash. Without the `jti`, every login would give the same token and revive expired ones.
- An unknown username must cost a password check too (`decoyHash`, with user-manager's bcrypt cost), or the time tells which usernames exist.
- The client's address comes from `httpapi.ClientIP`, which trusts the last `TRUSTED_PROXIES` entries of `X-Forwarded-For`. Never read that header directly: clients can send it.
- Never log a token, password, key or hash, and never put an internal error in a response.
- A Valkey failure during introspection must be a `500`, not a `401`, which callers read as signed out.
- Usernames other than letters and numbers are rejected before the lookup, because the gateway unescapes paths. Loosen this together with user-manager's rule.
- `HASHING_KEY` defaults to `unset`. Never deploy with the default. The service logs a warning when it is used.
- Changing the introspection response affects every service that uses it.
