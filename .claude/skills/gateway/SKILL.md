---
name: gateway
description: What the gateway service does and why. Use when working in src/services/gateway, on services.yaml, or on how backend services reach each other.
---

# gateway

**What:** Forwards `/{service}/{path}` to the address listed for that service in a YAML file. Port 8000. It holds no state and does no authentication. Written in Go (`net/http/httputil`).

**Why:** Services need only one address, `GATEWAY_URL`, to reach each other. Where each one runs is configured in a single file.

## How it works

- `SERVICES_FILE_PATH` points to the YAML map of service name to `host:port`. Locally that is `deploy/local/gateway/services.yaml`; in Kubernetes it comes from the Helm ConfigMap.
- Six kinds of calls use it: authorization-server to user-manager, authorization-server to config-store for the token lifetime, file-vault to config-store for the storage quota, user-manager to config-store for the number of accounts, the token checks of receipt-manager, file-vault and config-store to authorization-server, and receipt-manager to file-vault when a file is attached to a receipt. Uploads and downloads do not pass through it.
- `GET /` returns the gateway's own version metadata. `make run-solution` uses it to see that the gateway is up.
- Method, path encoding, query, headers and body pass through unchanged, binary data included. Only hop-by-hop headers are dropped. Redirects go back to the caller.
- An unknown service gives `404`, an unreachable one `502`, and one that takes more than 30 seconds to start responding `504`, all as `{"detail": ...}`. The cause is only logged.
- A missing, invalid or empty services file stops it at startup.
- `src/api.go` has the forwarding, `src/configuration.go` the environment variables and services file.
- It replaced a Python version, which broke binary uploads, decoded `%2F` in paths and dropped the headers of JSON responses.
- Browser traffic does not pass through here. nginx locally, and the HTTPRoute in Kubernetes, route straight to each service.
- `src/metrics.go` has the metrics. Labels use the name from the services file, never the path that was asked for.

## Rules

- Do not rely on the gateway to protect anything; each service must do its own checks.
- A new service needs an entry in both the local `services.yaml` and the Helm ConfigMap.
- Never log headers, query strings or bodies. They carry tokens and password hashes.
- Keep business logic out of it.
