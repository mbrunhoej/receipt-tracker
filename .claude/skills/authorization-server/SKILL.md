---
name: authorization-server
description: What the authorization-server service does and why. Use when working in src/services/authorization-server, or on login, tokens, JWTs, introspection, sessions or Valkey.
---

# authorization-server

**What:** Checks passwords, issues access tokens, and tells other services whether a token is valid and whose it is. Port 8001. It has no database, only the Valkey cache.

**Why:** Login lives in one place, so other services never handle passwords or the signing key. They ask this service instead.

## How it works

1. `POST /token` takes a username and password as an OAuth2 password form.
2. It fetches the user from user-manager through the gateway and checks the bcrypt hash.
3. It signs a JWT (HS256, `HASHING_KEY`) and stores the user id in Valkey under `<token>:id` for `TOKEN_EXPIRE` seconds (default 3600).
4. `POST /introspect` takes the token as a Bearer header and returns `active` and `id`.

Services call introspection through `common.authentication.validate_token`.

## Rules

- The Valkey entry is meant to decide whether a token is still live: the JWT carries no expiry, so a missing entry must mean inactive.
- There is no logout route; the UI only deletes its cookie. Real logout means deleting the Valkey entry.
- `HASHING_KEY` defaults to `unset`. Never deploy with the default.
- Changing the introspection response affects `src/common` and every service that uses it.
