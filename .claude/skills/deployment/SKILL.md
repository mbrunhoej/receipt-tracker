---
name: deployment
description: How Receipt Tracker is run locally and on Kubernetes, and why. Use when working in deploy/, the Makefile, dockerfiles, the Helm chart, nginx routing or GitHub workflows. Explains the setup; it does not deploy anything.
---

# deployment

**What:** Two ways to run the system: `deploy/local` with the `Makefile` for development, and the Helm chart in `deploy/helm` for Kubernetes.

**Why:** Local runs keep the Python services as plain processes, so they restart quickly and are easy to debug. The chart is for hosting the app on your own cluster, at `receipt-tracker.lan` by default.

## Local

- Docker runs Postgres, RustFS, Valkey, the landing page and nginx. The Python services run directly on the machine and reach each other on `localhost` through the gateway (`GATEWAY_URL` is set in the Makefile).
- nginx reaches the Python services as `python-services`. The Makefile maps that name to the dev container's address, or to the Docker host when run outside it. `host.docker.internal` does not reach processes inside the dev container.
- nginx on port 8080 is the entry point. It strips `/api/<service>` and forwards to that service's port.

## Kubernetes

- The ingress does the job nginx does locally. Containers are expected to listen on 8080, behind services on port 80.
- Postgres and Valkey come from Bitnami subcharts. Object storage is not included; any S3-compatible server must be supplied.
- Images come from `ghcr.io/matlerbru`. The chart is published on pushes to `initial` that touch `deploy/helm`; raise `version` in `Chart.yaml` when changing it.

## Rules

- A new service needs changes in: the Makefile, the local `services.yaml`, the nginx config, the Helm templates and values, and a workflow.
- Treat the chart as unfinished. Read "Known problems" in `CLAUDE.md` before trying to install it.
- Default credentials such as `postgres` and `minioadmin` are for local use only.
