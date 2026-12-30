# Receipt Tracker

Receipt Tracker is a multi-service platform for storing purchase receipts, attaching supporting documents, and managing user access. The system is composed of Go microservices, a Vue 3 landing page, and infrastructure for persistence, caching, and object storage.

## Feature Highlights
- User registration and credential management with hashed passwords.
- OAuth2 password grant login that issues short-lived JWT access tokens.
- Authenticated endpoints for creating, listing and editing receipts, and attaching files to them and removing them.
- File vault backed by RustFS object storage for uploading and downloading attachments.
- Config store for system settings and each user's own settings, such as default deadline periods.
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
 ├── File Vault (src/services/file-vault)
 │     └── Postgres schema: files
 │     └── RustFS bucket: receipt-tracker
 └── Config Store (src/services/config-store)
       └── Postgres schema: system_settings, user_settings
```

### Service Inventory
| Service | Default Port | Responsibilities | Key Dependencies |
|---------|--------------|------------------|------------------|
| `gateway` | 8000 | Routes `/{service}/…` requests to configured upstreams, strips prefixes. | Go, `net/http/httputil`, `deploy/local/gateway/services.yaml` |
| `authorization-server` | 8001 | Validates credentials via user-manager, gets the token lifetime from config-store, issues JWTs, introspects tokens. | Go, go-redis (Valkey), `golang-jwt`, `golang.org/x/crypto/bcrypt` |
| `file-vault` | 8002 | Stores file metadata and binary payloads in Postgres + RustFS. | Go, pgx, minio-go, RustFS (S3) |
| `receipt-manager` | 8003 | CRUD for receipt metadata; authorizes via gateway->authorization-server. | Go, pgx |
| `user-manager` | 8004 | Registers users, returns hashed credentials for authentication flow. | Go, pgx, `golang.org/x/crypto/bcrypt` |
| `config-store` | 8005 | Keeps the system settings and each user's settings. | Go, pgx, `config.yaml` |
| `landing-page` | 8180 (local container) | Vue single-page app for sign-in, registration, and receipt UI. | Vite, Vue 3, Tailwind CSS, nginx |
| `nginx` reverse proxy | 8080 | Public entrypoint that rewrites `/api/*` to services and serves landing page. | Docker, NGINX config |

Supporting services started via `make ensure-environment`: Postgres 15, RustFS, Valkey.

### Shared Libraries (`src/common`)
The backend services share one Go module, `common`, which each `go.mod` points to with a `replace`:

| Package | Purpose |
|---------|---------|
| `common/authentication` | Validates bearer tokens through the gateway. |
| `common/environment` | Reads strings, ports and URLs from environment variables. |
| `common/httpapi` | JSON responses, form parsing, and root path, timeout and CORS middleware. |
| `common/metrics` | The metrics port, and metrics of requests in and out. |
| `common/postgres` | `DATABASE_*` settings, database and table creation, connection pool. |
| `common/ratelimit` | Limits on attempts per client and on work done at the same time, in memory. |
| `common/service` | Logging, startup and graceful shutdown. |
| `common/servicekey` | The secret that protects routes only other services may call. |
| `common/settings` | Reads system settings from config-store. |

## Data & Infrastructure
- **Postgres**: Each business service owns a schema (`file_vault`, `user_manager`, `receipt_manager`, `config_store`). Tables are defined in each service's `src/db/tables.go` and created on startup.
- **RustFS**: S3-compatible object storage for uploaded documents, accessed with the `minio-go` client (hence the `MINIO_*` variables). Bucket `receipt-tracker` is created automatically.
- **Valkey (Redis API)**: Caches issued access tokens with expiry for introspection checks.
- **Metrics**: Every component serves Prometheus metrics on a port of its own; see [Metrics](#metrics).
- **Logging**: Services log to STDOUT; `make run-solution` pipes output to `logs/*.log`.

## Local Development

### Prerequisites
- Go 1.27 or newer (for the backend services).
- Docker daemon (used for Postgres, RustFS, Valkey, landing page, reverse proxy).
- Node.js 22.12+ (only if developing the landing page outside Docker).

### Install Tooling
```bash
make install          # downloads the Go modules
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
Run a backend service with `make run-<service>`. Example (after `make ensure-environment`):
```bash
make run-file-vault
```
The target builds the service first.
The gateway expects a services manifest; by default `make run-gateway` sets `SERVICES_FILE_PATH=deploy/local/gateway/services.yaml`.

### Dev Container
`.devcontainer/devcontainer.json` builds from `.devcontainer/Dockerfile`, installs development extensions, and executes `make cleanup && make install` after creation.

## Configuration Reference

Settings of the whole installation are in `config.yaml` in the project root. config-store stores them in its database when it starts, and the other services get them from there, so restart config-store after changing the file. The environment variables below hold only what a service needs before it can ask config-store, and secrets.

| Setting in `config.yaml` | Shipped value | Notes |
|--------------------------|---------------|-------|
| `token_expire_seconds` | `3600` | Seconds a login stays valid. `0` means forever. Applies to new logins. |
| `storage_quota_mib` | `500` | MiB each user can store. Every file counts as at least 64 KiB. `0` means nobody can upload. |
| `max_accounts` | `20` | How many accounts there can be. `0` closes registration; existing accounts keep working. |
| `receipt_defaults.right_of_complaint_months` | `12` | 0 to 1200. Used until a user saves their own. |
| `receipt_defaults.warranty_months` | `24` | 0 to 1200. Used until a user saves their own. |

All of them are required. A missing, unknown or invalid setting stops config-store at startup.

### Gateway (`src/services/gateway/src/configuration.go`)
| Variable | Default | Notes |
|----------|---------|-------|
| `ROOT_PATH` | `""` | Prefix to remove from request paths, for use behind reverse proxies. |
| `VERSION` | `"0.0.0"` | Shown by `GET /`. |
| `PORT` | `8000` | Port to listen on. |
| `SERVICES_FILE_PATH` | `deploy/local/gateway/services.yaml` | YAML mapping of `{service: host:port}` used for routing. A missing, invalid or empty file stops the gateway at startup. |

### Authorization Server (`src/services/authorization-server/src/configuration.go`)
| Variable | Default | Notes |
|----------|---------|-------|
| `ROOT_PATH` | `"/api/authorization-server"` | Combined with nginx/gateway routing. |
| `PORT` | `8001` | HTTP port. |
| `CACHE_ADDRESS` | `"host.docker.internal"` | Redis/Valkey host. |
| `CACHE_PORT` | `6379` | Redis/Valkey port. |
| `HASHING_KEY` | `"unset"` | HS256 signing secret; **must be overridden in production**. |
| `GATEWAY_URL` | `"http://host.docker.internal:8000"` | Used to reach other services (user-manager, config-store). Login fails while config-store is unavailable. |
| `SERVICE_KEY` | none, **required** | Secret of at least 32 characters, the same as in user-manager. Lets this service read password hashes there. `make` generates one for local use. |
| `TRUSTED_PROXIES` | `1` | How many proxies stand in front and add to `X-Forwarded-For`. Too many lets clients forge the address that login attempts are counted by; too few makes everyone share one limit. |

An invalid port, `TRUSTED_PROXIES` or `SERVICE_KEY`, or an empty `HASHING_KEY`, stops the service at startup.

### File Vault (`src/services/file-vault/src/configuration.go`)
| Variable | Default | Notes |
|----------|---------|-------|
| `ROOT_PATH` | `"/api/file-vault"` | API prefix. |
| `PORT` | `8002` | HTTP port. An invalid port stops the service at startup. |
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
| `GATEWAY_URL` | `"http://host.docker.internal:8000"` | Used to validate tokens and read the storage quota. Without `http://` or `https://` it stops the service at startup. |
| `VERSION` | `"0.0.0"` | Reported by `GET /`. |

### Receipt Manager (`src/services/receipt-manager/src/configuration.go`)
Reads `ROOT_PATH` (`"/api/receipt-manager"`), `VERSION`, `PORT` (`8003`), `DATABASE_NAME` (`"receipt_manager"`), the other `DATABASE_*` variables with the same defaults as File Vault, and `GATEWAY_URL` (`"http://host.docker.internal:8000"`), which is used to validate tokens and look up files. An invalid port, or a `GATEWAY_URL` without `http://` or `https://`, stops the service at startup.

### User Manager (`src/services/user-manager/src/configuration.go`)
Reads `ROOT_PATH` (`"/api/user-manager"`), `VERSION`, `PORT` (`8004`), `DATABASE_NAME` (`"user_manager"`), the other `DATABASE_*` variables with the same defaults as File Vault, `SERVICE_KEY` and `TRUSTED_PROXIES` as in the Authorization Server, and `GATEWAY_URL`, which is used to read the account limit. An invalid one stops the service at startup. Validation rules for usernames/passwords are in `validation.go`.

### Config Store (`src/services/config-store/src/configuration.go`)
Reads `ROOT_PATH` (`"/api/config-store"`), `VERSION`, `PORT` (`8005`), `DATABASE_NAME` (`"config_store"`), the other `DATABASE_*` variables with the same defaults as File Vault, `GATEWAY_URL` (`"http://host.docker.internal:8000"`), which is used to validate tokens, and `CONFIG_FILE_PATH` (`"../../../config.yaml"`). An invalid port or configuration file, or a `GATEWAY_URL` without `http://` or `https://`, stops the service at startup.

### Metrics Port
Every backend service also reads `METRICS_PORT`. The default is its own port plus 100: `8100` for the gateway to `8105` for config-store. A port that is invalid or in use stops the service at startup.

### Frontend
The landing page reads no environment variables. It calls the services on relative `/api/...` paths, so it needs nginx or the HTTPRoute in front of it.

## API Surface

### Authorization Server (`/api/authorization-server`)
| Method | Path | Description | Auth |
|--------|------|-------------|------|
| `GET` | `/` | Health/version metadata. | None |
| `POST` | `/token` | OAuth2 password grant. Body: `username`, `password`. In 15 minutes, 30 attempts per address and 100 failures per username; then `429`. | None |
| `POST` | `/logout` | Ends the bearer token at once. | Bearer |
| `POST` | `/introspect` | Validates a bearer token (HS256). | Bearer |

### User Manager (`/api/user-manager`)
| Method | Path | Description | Auth |
|--------|------|-------------|------|
| `GET` | `/` | Health/version metadata, if the database answers. | None |
| `POST` | `/user` | Create a user. Form fields: `username`, `password` (at least 8 characters). 10 per address per hour, then `429`. `403` when there are `max_accounts` accounts. | None |
| `GET` | `/user/{username}` | Return `{"id","username","password_hash"}`. Used by auth server. | `X-Service-Key` |

### Receipt Manager (`/api/receipt-manager`)
| Method | Path | Description | Auth |
|--------|------|-------------|------|
| `GET` | `/` | Health/version metadata. | None |
| `GET` | `/receipt/count` | Count receipts for authenticated user. | Bearer |
| `GET` | `/receipts` | List receipts with their attached files (optional `start`, `amount`). | Bearer |
| `POST` | `/receipt` | Create receipt metadata (form data `name`, `purchaseDate`, ...). At most 10,000 per user, then `409`. | Bearer |
| `POST` | `/receipt/{id}/files` | Attach a file from file-vault (form field `file_id`). At most 50 per receipt, then `409`. | Bearer |
| `PATCH` | `/receipt/{id}/files/{file_id}` | Rename an attached file, here and in file-vault (form field `name`, at most 255 characters). | Bearer |
| `DELETE` | `/receipt/{id}/files/{file_id}` | Take a file off a receipt and delete it from file-vault. | Bearer |
| `PUT` | `/receipt/{id}` | Replace a receipt's metadata (same form data as creating; a field left out is cleared). | Bearer |
| `GET` | `/receipt/{id}` | Not built yet; returns `501`. | Bearer |

### Config Store (`/api/config-store`)
| Method | Path | Description | Auth |
|--------|------|-------------|------|
| `GET` | `/` | Health/version metadata. | None |
| `GET` | `/system` | The system settings. They hold nothing secret. | None |
| `GET` | `/settings` | The user's settings: their default deadline periods in months. One they have not saved has the system's value. | Bearer |
| `PUT` | `/settings` | Save them (form fields `rightOfComplaintMonths`, `warrantyMonths`, 0 to 1200). | Bearer |

### File Vault (`/api/file-vault`)
| Method | Path | Description | Auth |
|--------|------|-------------|------|
| `GET` | `/` | Health/version metadata. | None |
| `GET` | `/file` | Stream file bytes by numeric ID. | Bearer |
| `GET` | `/file/data` | Metadata for a single file. | Bearer |
| `GET` | `/files/data/all` | Metadata of all the user's files. | Bearer |
| `POST` | `/file` | Upload a picture or PDF of at most 50 MiB (query parameter `name`, at most 255 characters; form file `file_obj`). `413` when the user's storage is full, `503` when too many upload at once. | Bearer |
| `PATCH` | `/file` | Rename a file by ID (form field `name`, at most 255 characters). | Bearer |
| `DELETE` | `/file` | Delete file by ID. | Bearer |

The owner is always the token's user. Another user's file is answered as if it did not exist.

The gateway forwards requests of the form `/{service}/…` to the host/port listed in `services.yaml`. Headers, query strings and bodies pass through unchanged in both directions, apart from hop-by-hop headers such as `Connection`. It answers `404` for an unknown service, `502` if the service cannot be reached and `504` if it does not respond in time. `GET /` returns the gateway's own version metadata.

## Frontend (Vue 3)
- Located at `src/services/landing-page`. Written in TypeScript with Vue 3, Vue Router, Tailwind CSS and Vite.
- Pages are in `src/views`: `login`, `register` and `home`, each under a language: `/en/home`, `/da/home`. Addresses without a language go to the one used last, else the browser's. Home lists the receipts with the time left on each deadline, and has search, filters the form for adding or editing one and the files attached to each.
- All texts are in `src/i18n`, one file per language. To add a language, see `.claude/skills/landing-page/SKILL.md`.
- `src/api.ts` makes every request, `src/session.ts` keeps the access token in a `token` cookie, and `src/deadlines.ts` does the date arithmetic.
- To develop with live reload, start the rest of the system and then Vite, which sends `/api` to `http://localhost:8080`:
  ```bash
  make run-solution
  cd src/services/landing-page
  npm ci
  npm run dev
  ```
- `npm run build` checks the types and builds the app.

## Metrics
Each component answers `GET /metrics` in the Prometheus text format, on a port that nginx, the gateway and the HTTPRoute do not route to. There is no authentication, so keep that port private. No metric holds a name, an id or another user's data.

| Component | Local port | Own metrics |
|-----------|------------|-------------|
| `gateway` | 8100 | `gateway_*`: responses, errors, duration and requests in flight per upstream service, broken-off responses, rejected requests |
| `authorization-server` | 8101 | `auth_*`: logins and token checks by result, failed login steps, password check duration, token lifetime. `cache_*`: Valkey operations, connections and stored keys |
| `file-vault` | 8102 | `files_*`: uploads, downloads, deletions, sizes, uploads in progress, inconsistencies between storage and database, stored files and bytes by type, owners, largest owner. `object_storage_*`: duration and errors |
| `receipt-manager` | 8103 | `receipts_*`: saved and rejected receipts, fields filled in, list size, file operations and inconsistencies, stored receipts, owners, attached files, receipts by state of each deadline |
| `user-manager` | 8104 | `users_*`: registrations by result, broken username and password rules, lookups, hashing duration, accounts |
| `config-store` | 8105 | `settings_*`: reads, saves, rejected fields, own values against defaults, value of each system setting, users with own settings |
| `landing-page` | 8190 | `http_*` as below, `landing_page_*`: app loads and asset requests, `nginx_*`: connections and version |

What several of them have:

| Metrics | In |
|---------|----|
| `http_requests_total`, `http_request_duration_seconds`, `http_response_body_bytes_total` by route pattern | All |
| `http_requests_in_flight`, `http_request_body_bytes_total`, `http_requests_aborted_total`, `go_*`, `process_*` | The Go services |
| `http_client_*`: calls to other services | authorization-server, file-vault, receipt-manager, user-manager, config-store |
| `token_checks_total` | file-vault, receipt-manager, config-store |
| `db_query_*` by query, `db_pool_*` | The services with a database |
| `metrics_read_errors_total`: scrapes that could not read Postgres or Valkey | All Go services but the gateway |

The gauges read from Postgres or Valkey describe all the data, so with several replicas use `max`, not `sum`.

In Kubernetes, the Helm chart also collects metrics from Postgres (`pg_*`), Valkey (`redis_*`) and RustFS (`rustfs_*`, with bucket names), each through an exporter in its pod. By default it creates a ServiceMonitor for each of these and for each component. This needs the [Prometheus Operator](https://prometheus-operator.dev/): without it the installation fails, unless `metrics.serviceMonitor.enabled` is `false`.
```yaml
metrics:
  serviceMonitor:
    enabled: true # the default
    labels:
      release: kube-prometheus-stack # whatever your Prometheus selects by
```

### Dashboards
The chart also installs Grafana dashboards, one ConfigMap each, from `deploy/helm/dashboards`:

| Dashboard | Shows |
|-----------|-------|
| Overview | What is stored, the state of the deadlines, what users do, and the health of every component |
| Services | Requests per route, calls between services, database queries, files, logins and processes, for one component or several |
| Data stores | Postgres and Valkey |
| RustFS | Object storage. Left out when `rustfs.enabled` is `false` |

The sidecar of the Grafana chart loads them by their label, `grafana_dashboard: "1"`. `kube-prometheus-stack` has it on and searches all namespaces. With the Grafana chart alone, set `sidecar.dashboards.enabled` to `true` and `sidecar.dashboards.searchNamespace` to `ALL`.
```yaml
metrics:
  dashboards:
    enabled: true # the default
    labels:
      grafana_dashboard: "1" # whatever your sidecar looks for
    annotations: {} # such as grafana_folder: Receipt Tracker
```
They need the metrics above, so they stay empty without the ServiceMonitors, unless Prometheus gives the metrics the same `job` and `namespace` labels in another way. Choose the namespace and the release at the top of each dashboard.

## Testing
- Each backend service has Go tests in `_test.go` files beside the code. They need no running containers.
- Run them per service: `cd src/services/<service> && go test ./...`
- The shared libraries have their own: `cd src/common && go test ./...`
- The frontend has no automated tests.

## Deployment
- **Docker**: Each service includes a `dockerfile`. The Go images need `src/common`, so build them from the repository root with `docker build -f src/services/<service>/dockerfile src`. The Makefile orchestrates local containers for gateway, landing page, and nginx.
- **Helm Chart (`deploy/helm`)**: Bakes in deployments, services, config maps, secrets, PostgreSQL, and supporting charts (Valkey, RustFS). Basic usage:
  ```bash
  helm dependency update deploy/helm
  helm install receipt-tracker deploy/helm --namespace receipt-tracker --create-namespace
  ```
  This also deploys RustFS from its [official chart](https://github.com/rustfs/rustfs/tree/main/helm), with random keys and the bucket created. Its volume and keys stay after `helm uninstall`.

  Valkey comes from its [official chart](https://github.com/valkey-io/valkey-helm). PostgreSQL has no official chart, so this chart runs the official `postgres` image itself; its volume stays after `helm uninstall`, and so does the Secret `<release>-postgresql` with its password. That is random unless you set `postgresql.auth.password`. A release that was installed with the old default, `postgres`, keeps it: change it with `ALTER USER`, set the value to the same, and restart the services.

  Each application has one Secret with its own name, such as `file-vault`, that holds everything secret it needs, the database login included. Chart 0.10.0 and older had several, such as `file-vault-postgresql`; `helm upgrade` keeps their values. If you made the Secret `receipt-tracker-rustfs-credentials` yourself, set `rustfs.secret.existingSecret` to that name, because the default is now `receipt-tracker-rustfs`. `helm rollback` to 0.10.0 or older fails halfway: run `helm upgrade` with the old chart instead.

  Where the chart is rendered without access to the cluster, as Argo CD does, the generated passwords and keys would change each time. Supply them yourself there, from Secrets that you create or that a tool such as External Secrets makes:

  ```yaml
  postgresql:
    auth:
      existingSecretName: receipt-tracker-secrets
      existingSecretPasswordKey: postgres-password
  service_key:
    existingSecretName: receipt-tracker-secrets
    existingSecretKey: service-key # at least 32 characters
  authorization_server:
    hashingKey:
      generate: false
      existingSecretName: receipt-tracker-secrets
      secretKey: hashing-key # long and random, at least 32 characters
  rustfs:
    secret:
      generate: false
      existingSecret: receipt-tracker-storage # with the keys RUSTFS_ACCESS_KEY and RUSTFS_SECRET_KEY
  ```

  RustFS has a Secret of its own here because it gets everything in the one it is given.

  Postgres reads its password only when it creates its data. To change it later, change it in Postgres with `ALTER USER` and in the Secret, and restart the pods. The same goes for an installation that already has data and switches to a Secret of your own: put the password that Postgres has now in it, or change the one in Postgres to match.

  Chart 0.2.0 and older cannot be upgraded in place, because their PostgreSQL ran differently: dump the databases, delete the StatefulSet `<release>-postgresql`, upgrade, and restore.

  The app is exposed with an HTTPRoute, so the cluster needs the [Gateway API](https://gateway-api.sigs.k8s.io/) and a Gateway. Set `route.parentRefs` to that Gateway and `route.host` to the host name; `route.extraHosts` takes a list of further ones. TLS is set up on the Gateway. The time limit on uploads and downloads (`route.fileVaultTimeout`) needs Gateway API v1.2 or newer; set it to `""` with an older one.

  Before opening the app to the internet, name the Gateway's HTTPS listener, or passwords can travel over plain HTTP. The names of the listeners are up to your Gateway. Count the proxies too: `trusted_proxies` is 1 for the Gateway alone, and one more for each proxy before it, such as Cloudflare. The Gateway's Service needs `externalTrafficPolicy: Local` to see the real addresses.
  ```yaml
  route:
    host: receipts.example.com
    parentRefs:
      - name: lan
        namespace: envoy-gateway-system
        sectionName: https
    httpsRedirect: # optional: sends plain HTTP to https
      enabled: true
      parentRefs:
        - name: lan
          namespace: envoy-gateway-system
          sectionName: http
  trusted_proxies: 1
  max_accounts: 20 # 0 closes registration
  ```

  Chart 0.3.0 and older used ingress-nginx. The `ingress` values are gone and are ignored if still set.

  To use an external S3 service instead, create the bucket and a Secret with the credentials, and install with these values:
  ```bash
  kubectl create secret generic receipt-tracker-s3 --namespace receipt-tracker \
    --from-literal=MINIO_ACCESS_KEY=<access key> --from-literal=MINIO_SECRET_KEY=<secret key>
  ```
  ```yaml
  rustfs:
    enabled: false
  file_vault:
    object_storage:
      address: s3.eu-west-1.amazonaws.com # host and optional port, without https://
      secure: true
      bucket_name: my-receipts
      credentials:
        existingSecretName: receipt-tracker-s3
  ```
  Override other defaults in `values.yaml`, for example to point at a managed Postgres. With `postgresql.enabled: false`, set `postgresql.auth` to that server's login, or name a Secret in the database settings of each service.

## Coding Standards & Tooling
- `gofmt` and `go vet` must be clean; CI checks both for every backend service.

## Known Limitations & TODOs
- `src/services/receipt-manager/src/api.go` exposes a stubbed `GET /receipt/{id}` endpoint; implementation is pending.

## Contributing
1. Create a feature branch.
2. Run `gofmt -l .`, `go vet ./...` and `go test ./...` in each service you changed before committing. After a change in `src/common`, do so there and in every service.
3. Provide accompanying tests or manual verification steps where possible.
4. Update this README if you modify architecture or APIs.

Happy hacking!

