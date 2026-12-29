---
name: common
description: What the shared Python package in src/common does and why. Use when working in src/common, or on token validation, the cache client, the database engine, or code shared between services.
---

# common

**What:** A Python package used by every backend service except the gateway.

**Why:** Token checks and connection setup must behave the same everywhere, so they are written once.

## Contents

- `authentication.py`: `oauth2_scheme` reads the Bearer token. `validate_token(token, gateway_url)` introspects it and returns a `User` with an `id`.
- `cache.py`: `Cache`, a small Redis client wrapper for Valkey.
- `database.py`: `create_engine`, which builds an async Postgres engine.
- `request_forms.py`: `TokenHeader`, currently unused.

## Rules

- A change here affects four services. Check all the callers.
- Its `pyproject.toml` declares no dependencies. Each service must list what this package imports (`fastapi`, `requests`, `redis`, `sqlalchemy`) in its own `requirements.txt`, because `__init__.py` imports every module.
- `validate_token` uses blocking `requests` inside async routes, so it holds up the event loop during the call.
- Keep service-specific logic out.
