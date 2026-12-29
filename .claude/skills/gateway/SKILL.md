---
name: gateway
description: What the gateway service does and why. Use when working in src/services/gateway, on services.yaml, or on how backend services reach each other.
---

# gateway

**What:** Forwards `/{service}/{path}` to the address listed for that service in a YAML file. Port 8000. It holds no state and does no authentication.

**Why:** Services need only one address, `GATEWAY_URL`, to reach each other. Where each one runs is configured in a single file.

## How it works

- `SERVICES_FILE_PATH` points to the YAML map of service name to `host:port`. Locally that is `deploy/local/gateway/services.yaml`; in Kubernetes it comes from the Helm ConfigMap.
- Two calls use it today: authorization-server to user-manager, and `validate_token` to authorization-server.
- Browser traffic does not pass through here. nginx locally, and the ingress in Kubernetes, route straight to each service.

## Rules

- Do not rely on the gateway to protect anything; each service must do its own checks.
- A new service needs an entry in both the local `services.yaml` and the Helm ConfigMap.
- Keep business logic out of it.
