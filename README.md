# Receipt Tracker

Receipt Tracker is a multi-service platform for storing purchase receipts, attaching supporting documents, and managing user access. The system is composed of FastAPI microservices, a Vue 3 landing page, shared Python utilities, and infrastructure for persistence, caching, and object storage.

## Feature Highlights
- User registration and credential management with hashed passwords.
- OAuth2 password grant login that issues short-lived JWT access tokens.
- Authenticated CRUD endpoints for managing receipt metadata.
- File vault backed by RustFS object storage for uploading and downloading attachments.
- API gateway for routing requests by service and an NGINX reverse proxy for browser access.
- Helm chart for Kubernetes deployments and a devcontainer for reproducible local setup.

## Architecture Overview
```text
Browser (Vue landing page)
        │
        ▼
NGINX reverse proxy (deploy/local/nginx)
        │
        ▼
API Gateway (src/services/gateway)
 ├── Authorization Server (src/services/authorization-server)
 │     └── Valkey cache for token state
 ├── User Manager (src/services/user-manager)
 │     └── Postgres schema: users
 ├── Receipt Manager (src/services/receipt-manager)
 │     └── Postgres schema: receipts
 │     └── RustFS via File Vault for attachments
 └── File Vault (src/services/file-vault)
       └── Postgres schema: files
       └── RustFS bucket: receipt-tracker

Shared helpers live in src/common (auth middleware, DB engine factory, cache client, request forms).
```

### Service Inventory
| Service | Default Port | Responsibilities | Key Dependencies |
|---------|--------------|------------------|------------------|
| `gateway` | 8000 | Routes `/{service}/…` requests to configured upstreams, strips prefixes. | FastAPI, httpx, `deploy/local/gateway/services.yaml` |
| `authorization-server` | 8001 | Validates credentials via user-manager, issues JWTs, introspects tokens. | FastAPI, Redis/Valkey, `python-jose`, bcrypt |
| `file-vault` | 8002 | Stores file metadata and binary payloads in Postgres + RustFS. | FastAPI, SQLModel, RustFS (S3) |
| `receipt-manager` | 8003 | CRUD for receipt metadata; authorizes via gateway->authorization-server. | FastAPI, SQLModel, Postgres |
| `user-manager` | 8004 | Registers users, returns hashed credentials for authentication flow. | FastAPI, SQLModel, bcrypt |
| `landing-page` | 8180 (local container) | Vue single-page app for sign-in, registration, and receipt UI. | Vite, Vue 3, browser Fetch API |
| `nginx` reverse proxy | 8080 | Public entrypoint that rewrites `/api/*` to services and serves landing page. | Docker, NGINX config |

Supporting services started via `make ensure-environment`: Postgres 15, RustFS, Valkey.

## Data & Infrastructure
- **Postgres**: Each business service owns a schema (`file_vault`, `user_manager`, `receipt_manager`). Tables are created on startup via SQLModel metadata (`ensure_tables.py`).
- **RustFS**: S3-compatible object storage for uploaded documents, accessed with the `minio` Python client (hence the `MINIO_*` variables). Bucket `receipt-tracker` is created automatically.
- **Valkey (Redis API)**: Caches issued access tokens with expiry for introspection checks.
- **Common package (`src/common`)**: Exposes `common.database.create_engine`, `common.cache.Cache`, and `common.authentication` (OAuth2 dependency + token introspection helper).
- **Logging**: Services log to STDOUT; `make run-solution` pipes output to `logs/*.log`.

## Local Development

### Prerequisites
- Python 3.11 (for running services natively).
- Docker daemon (used for Postgres, RustFS, Valkey, landing page, reverse proxy).
- Node.js 18+ (only if developing the landing page outside Docker).

### Install Tooling
```bash
make install          # upgrades pip, installs every requirements.txt, and installs src/common as editable
pre-commit install    # optional but recommended (configured in .pre-commit-config.yaml)
```

### Start Supporting Services
```bash
make ensure-environment
# Starts: Postgres (receipt-tracker-database), RustFS (receipt-tracker-rustfs), Valkey (receipt-tracker-valkey)
```

### Run the Full Stack Locally
```bash
make run-solution
# Launches gateway, backend services, landing page container, and local nginx
# Aggregated logs are written to logs/gateway.log, logs/file-vault.log, …
```

### Stop Everything
```bash
make cleanup
```

### Run Individual Services
Each backend service exposes a `main.py` entrypoint. Example (after `make ensure-environment`):
```bash
cd src/services/user-manager
python src/main.py
```
The gateway expects a services manifest; by default `make run-gateway` sets `SERVICES_FILE_PATH=deploy/local/gateway/services.yaml`.

### Dev Container
`.devcontainer/devcontainer.json` builds from `.devcontainer/Dockerfile`, installs development extensions, and executes `pip install pre-commit && make cleanup && make install` after creation.

## Configuration Reference

### Gateway (`src/services/gateway/src/configuration.py`)
| Variable | Default | Notes |
|----------|---------|-------|
| `APPLICATION_NAME` | `"Gateway"` | Cosmetic. |
| `ROOT_PATH` | `""` | Useful behind reverse proxies. |
| `PORT` | `8000` | Uvicorn port. |
| `SERVICES_FILE_PATH` | `deploy/local/gateway/services.yaml` | YAML mapping of `{service: host:port}` used for routing. |

### Authorization Server (`src/services/authorization-server/src/configuration.py`)
| Variable | Default | Notes |
|----------|---------|-------|
| `APPLICATION_NAME` | `"AuthorizationServer"` | Cosmetic. |
| `ROOT_PATH` | `"/api/authorization-server"` | Combined with nginx/gateway routing. |
| `PORT` | `8001` | Uvicorn port. |
| `CACHE_ADDRESS` | `"host.docker.internal"` | Redis/Valkey host. |
| `CACHE_PORT` | `6379` | Redis/Valkey port. |
| `HASHING_KEY` | `"unset"` | HS256 signing secret; **must be overridden in production**. |
| `TOKEN_EXPIRE` | `3600` | Seconds tokens remain cached/valid. |
| `GATEWAY_URL` | `"http://host.docker.internal:8000"` | Used to reach other services (user-manager). |

### File Vault (`src/services/file-vault/src/configuration.py`)
| Variable | Default | Notes |
|----------|---------|-------|
| `ROOT_PATH` | `"/api/file-vault"` | API prefix. |
| `PORT` | `8002` | Uvicorn port. |
| `DATABASE_NAME` | `"file_vault"` | Database schema created automatically. |
| `DATABASE_ADDRESS` | `"host.docker.internal"` | Postgres host. |
| `DATABASE_PORT` | `5432` | Postgres port. |
| `DATABASE_USERNAME` | `"postgres"` | Credentials. |
| `DATABASE_PASSWORD` | `"postgres"` | Credentials. |
| `MINIO_ACCESS_KEY` | `"minioadmin"` | Object storage access key. |
| `MINIO_SECRET_KEY` | `"minioadmin"` | Object storage secret. |
| `MINIO_BUCKET_NAME` | `"receipt-tracker"` | Bucket for objects. |
| `MINIO_ADDRESS` | `"host.docker.internal:9000"` | Object storage (S3) endpoint. |
| `MINIO_SECURE` | `"false"` | Toggle HTTPS. |
| `CACHE_ADDRESS` | `None` | Reserved for optional caching. |
| `GATEWAY_URL` | `"http://host.docker.internal:8000"` | For future token validation. |

### Receipt Manager (`src/services/receipt-manager/src/configuration.py`)
Variables mirror File Vault, with `DATABASE_NAME="receipt_manager"` and `PORT=8003`. Note the typo `gatway_url` in the module; set `GATEWAY_URL` in the environment to avoid relying on the default.

### User Manager (`src/services/user-manager/src/configuration.py`)
Analogous to Receipt Manager with `DATABASE_NAME="user_manager"` and `PORT=8004`. Exposes validation rules for usernames/passwords in `api.py`.

### Frontend Environment (`deploy/local/landing-page/env`)
```
VITE_AUTHORIZATION_SERVER_BASE_URL=localhost:8001
VITE_RECEIPT_MANAGER_BASE_URL=localhost:8003
VITE_USER_MANAGER_BASE_URL=localhost:8004
```
When running the Vue app outside Docker, export these variables or create `.env`.

## API Surface

### Authorization Server (`/api/authorization-server`)
| Method | Path | Description | Auth |
|--------|------|-------------|------|
| `GET` | `/` | Health/version metadata. | None |
| `POST` | `/token` | OAuth2 password grant. Body: `username`, `password`. | None |
| `POST` | `/introspect` | Validates a bearer token (HS256). | Bearer |

### User Manager (`/api/user-manager`)
| Method | Path | Description | Auth |
|--------|------|-------------|------|
| `GET` | `/` | Health/version + total user count. | None |
| `POST` | `/user` | Create a user. Form fields: `username`, `password`. | None |
| `GET` | `/user/{username}` | Return `{"id","username","password_hash"}`. Used by auth server. | None |

### Receipt Manager (`/api/receipt-manager`)
| Method | Path | Description | Auth |
|--------|------|-------------|------|
| `GET` | `/` | Health/version metadata. | Bearer |
| `GET` | `/receipt/count` | Count receipts for authenticated user. | Bearer |
| `GET` | `/receipts` | List receipts (optional `start`, `amount`). | Bearer |
| `POST` | `/receipt` | Create receipt metadata (form data `name`, `purchaseDate`, ...). | Bearer |
| `GET` | `/receipt/{id}` | Placeholder endpoint (`...` in code). | Bearer |

### File Vault (`/api/file-vault`)
| Method | Path | Description | Auth |
|--------|------|-------------|------|
| `GET` | `/` | Health/version metadata. | Optional |
| `GET` | `/file` | Stream file bytes by numeric ID. | Optional |
| `GET` | `/file/data` | Metadata for a single file. | Optional |
| `GET` | `/files/data/all` | All file metadata. | Optional |
| `POST` | `/file` | Upload binary file (form fields `name`, `owner_id`, `file_obj`). | Optional |
| `DELETE` | `/file` | Delete file by ID. | Optional |

The gateway forwards requests of the form `/{service}/…` to the host/port listed in `services.yaml`, preserving headers except `Content-Length`.

## Frontend (Vue 3)
- Located at `src/services/landing-page`.
- Uses Vue Router to handle `/login`, `/register`, `/home`.
- Auth flow: `Login.vue` fetches `/api/authorization-server/token` and stores the access token in a `token` cookie. `Root.vue` introspects the token before routing. `Home.vue` aggregates UI widgets (`AddReceipt`, `ReceiptList`, `SignOut`).
- Development commands:
  ```bash
  cd src/services/landing-page
  npm install
  npm run dev
  ```
  Ensure API services are reachable at `http://localhost:8001-8004` or configure via Vite env variables.

## Testing
- `file-vault-test/integration/blackbox.py` starts the service via `run.sh` and exercises upload/list/delete flows (currently aligned with an older API signature—treat as reference).
- No automated tests exist for other services; consider adding pytest suites per service.
- Run tests with `pytest` from each service directory or from the repository root after setting up dependencies.

## Deployment
- **Docker**: Each service includes a `dockerfile`. The Makefile orchestrates local containers for gateway, landing page, and nginx.
- **Helm Chart (`deploy/helm`)**: Bakes in deployments, services, config maps, secrets, and supporting charts (PostgreSQL, Valkey). Basic usage:
  ```bash
  helm dependency update deploy/helm
  helm install receipt-tracker deploy/helm --namespace receipt-tracker --create-namespace
  ```
  Override defaults in `values.yaml` to point at managed Postgres/S3-compatible storage instances and supply secure secrets (`authorization_server.hashingKey` etc.).

## Coding Standards & Tooling
- Formatting: `black` (line length 100) and `isort` (`black` profile) configured globally.
- Linting: `autoflake` removes unused imports on commit via pre-commit hooks.
- Common package contains `py.typed` for type hints; services rely on `sqlmodel`, `asyncpg`, and FastAPI async patterns.

## Known Limitations & TODOs
- `src/services/authorization-server/src/api.py` checks `if not id` during introspection; it should check `user_id` and return consistent `username` data.
- `src/services/receipt-manager/src/api.py` exposes a stubbed `GET /receipt/{id}` endpoint; implementation is pending.
- Vue `ReceiptList.vue` initial pagination logic does not react to page changes (state resets inside `updateTable`). Needs refactoring for production use.
- Integration tests reference legacy parameters (`product_id`, `/files` endpoints). Update or replace when expanding automated coverage.

## Contributing
1. Create a feature branch.
2. Run `pre-commit run --all-files` before committing.
3. Provide accompanying tests or manual verification steps where possible.
4. Update this README if you modify architecture or APIs.

Happy hacking!

