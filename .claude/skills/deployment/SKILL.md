---
name: deployment
description: How Receipt Tracker is run locally and on Kubernetes, and why. Use when working in deploy/, the Makefile, dockerfiles, the Helm chart, nginx routing or GitHub workflows. Explains the setup; it does not deploy anything.
---

# deployment

**What:** Two ways to run the system: `deploy/local` with the `Makefile` for development, and the Helm chart in `deploy/helm` for Kubernetes.

**Why:** Local runs keep the backend services as plain processes, so they restart quickly and are easy to debug. The chart is for hosting the app on your own cluster, at `receipt-tracker.lan` by default.

## Local

- Docker runs Postgres, RustFS, Valkey, the landing page and nginx. The backend services run directly on the machine and reach each other on `localhost` through the gateway (`GATEWAY_URL` is set in the Makefile).
- The backend services are Go programs. `make run-<service>` builds one to `bin/` in the service's folder (not in git) and runs it. `make run-solution` builds all of them before stopping anything, so a build error leaves the running system alone. The dev container has Go; its version and checksums are pinned in `.devcontainer/Dockerfile`.
- `config.yaml` in the project root holds the system settings: the token lifetime, the storage quota of each user, the largest number of accounts and the default deadline periods. config-store reads it at startup, stops if it is missing or invalid, and puts its values in the database, replacing those of the previous start. Restart config-store after a change. Its default `CONFIG_FILE_PATH` is relative to the service's folder, where the Makefile starts it.
- `make close-services` finds processes by their exact command line and working folder. Change it when a service's start command changes.
- `make run-solution` waits for `/` on each service. In user-manager that also checks the database; in file-vault it checks neither the database nor object storage. config-store answers only after it has stored the settings, but the check does not go through the gateway.
- Login needs config-store, reached through the gateway. While either is down, nobody can sign in. Uploading and registering need it too, for the quota and the largest number of accounts.
- authorization-server and user-manager need the same `SERVICE_KEY`, a secret of at least 32 characters, and stop without it. `make ensure-service-key` makes a random one in `.local/service-key` (not in git), and both run targets read it from there, so that it never appears in a command line. A `SERVICE_KEY` in the environment goes first. After deleting the file, restart both services.
- nginx reaches the backend services as `python-services`, user-manager included. The Makefile maps that name to the dev container's address, or to the Docker host when run outside it. `host.docker.internal` does not reach processes inside the dev container.
- Metrics are on ports 8100 to 8105 (each service's own port plus 100) and 8190 for the landing page. The local nginx must never forward to them.
- nginx adds the address of its caller to `X-Forwarded-For`. The services limit logins and registrations by the last entry (`TRUSTED_PROXIES`, 1 by default). Docker may show nginx one address for all callers, who then share a limit.
- nginx on port 8080 is the entry point. It strips `/api/<service>` and forwards to that service's port. file-vault's route allows bodies of 51 MiB, just above the service's own limit of 50 MiB, so that the service answers when a file is too large. The other routes keep nginx's default of 1 MiB.

## Kubernetes

- Every component serves metrics on port 9090 of its pod. `metrics.serviceMonitor.enabled` adds a ServiceMonitor and a headless `<release>-<component>-metrics` Service for each, and for Postgres, Valkey and RustFS (`templates/metrics.yaml`). It is on by default, at the user's request. Installing fails where the Prometheus Operator's kinds are missing: set it to false there.
  - The metrics have their own Service because they need no password: the type of the ordinary one can be set to LoadBalancer or NodePort, which would publish them.
  - `jobLabel` makes the `job` label the component's name, such as `receipt-tracker-gateway`.
  - Postgres, Valkey and RustFS each have an exporter in their pod, in a container named `metrics`. Postgres has `postgres-exporter`, only while the ServiceMonitors are on. Valkey has the exporter of its own chart (`valkey.metrics.enabled`).
  - RustFS has no endpoint to scrape; it only sends OTLP. An OpenTelemetry Collector in its pod (`rustfs.extraContainers`) receives that on localhost and serves it to Prometheus. It is a sidecar because `values.yaml` cannot contain the release name, which the address of a separate collector would need.
  - A subchart's values cannot depend on ours, so the exporters of Valkey and RustFS keep running when the ServiceMonitors are off. Turning such an exporter off (`valkey.metrics.enabled`, `rustfs.config.rustfs.obs_endpoint.enabled`) also removes its ServiceMonitor.
  - `metrics.dashboards.enabled` adds a ConfigMap for each Grafana dashboard in `deploy/helm/dashboards`, on by default at the user's request. The Grafana sidecar loads them by their label.
    - The files are plain JSON, not templates, because Grafana uses `{{ }}` itself. To change one, edit it in Grafana and save its JSON model over the file, with its `uid` kept and `id` set to null.
    - Queries select by `namespace` and by `job`, which is `<release>-<component>`. Rename or add a component and the lists in the dashboards must follow. Valkey and RustFS have a variable of their own, because the subcharts' names can be overridden.
    - RustFS has its own dashboard, so that it can be left out when an external S3 service is used.
    - Counts read from a database are the same in every replica: combine them with `max`, not `sum`.
  - The Valkey chart's own metrics Service and ServiceMonitor stay off: ours follow the one switch, its interval and its labels.
- One HTTPRoute (Gateway API) does the job nginx does locally. It attaches to the Gateway in `route.parentRefs`, by default `lan` in `envoy-gateway-system`, which the ansible repo creates along with its TLS certificate. Do not go back to an Ingress: the user is removing ingress-nginx from the cluster.
- Unlike the local nginx, the route sets no body size limit, because the Gateway API has none. The services' own limits are the only ones, so a new endpoint that reads a body must set one.
- Without `sectionName` in `route.parentRefs` the route also attaches to a listener for plain HTTP. There is none by default, because the listener's name depends on the Gateway; `NOTES.txt` warns about it after an install.
- `route.extraHosts` lists more host names beside `route.host`. Both HTTPRoutes and `NOTES.txt` use them.
- `route.httpsRedirect` adds a second HTTPRoute, on the listener for plain HTTP, that answers with a 301 to https. Rendering stops unless every parentRef of both routes has a `sectionName`: on a shared listener the app would still answer, or https would redirect to itself.
- `route.fileVaultTimeout` limits an upload or download, 180 seconds by default, like file-vault's own `WriteTimeout`. Envoy's default of 15 seconds would cut off large files. The field is in the standard Gateway API from v1.2; empty leaves it out.
- The `<release>-service-key` Secret holds `SERVICE_KEY`, random and kept on upgrades with `lookup`. `service_key.existingSecretName` names another one instead, which is needed where only `helm template` runs. The template `receipt-tracker.loginEnv` gives it and `TRUSTED_PROXIES` to authorization-server and user-manager only, as `env`, so that a change of the settings restarts them.
- `trusted_proxies` is the number of proxies that add to `X-Forwarded-For`, 1 for the Gateway alone. Each proxy before it, such as Cloudflare, adds one. Too high lets clients forge their address; too low makes all users share one limit. The Gateway must see the real address, so its Service needs `externalTrafficPolicy: Local`.
- The limits on logins, registrations and simultaneous uploads are kept in the memory of each replica: they grow with the number of replicas and start again after a restart. With several file-vault replicas, a user can also exceed the quota a little by uploading to more than one at once.
- Images and chart belong together: images that need `SERVICE_KEY` do not start with chart 0.8.0 or older. The images are `latest` with pull policy `Always`, so a restarted pod gets the new one. Upgrade the chart as soon as they are published.
- Containers are expected to listen on 8080, behind services on port 80.
- The services other than the gateway need `GATEWAY_URL`, including `http://`. All but authorization-server stop at startup if the scheme is missing. file-vault uses it for config-store as well as for tokens, and user-manager only for config-store. The gateway reads its services file at startup from the ConfigMap, mounted at `/services.yaml`. A checksum annotation restarts it when a ConfigMap changes, so that it learns new routes.
- config-store's `config.yaml` is made from `token_expire_seconds`, `storage_quota_mib`, `max_accounts` and `receipt_defaults` in `values.yaml` (template `receipt-tracker.config` in `_helpers.tpl`) and mounted at `/config.yaml` from a ConfigMap of its own, because the other one becomes environment variables. A checksum annotation restarts the pods when the values change. Keep the values equal to those in the project's `config.yaml`; the render tests check this, but they run only when the chart or the tests change. The image does not contain that file. A new system setting must be added to `config.yaml`, `values.yaml` and that template, because config-store stops on a missing or unknown key.
- Helm reads numbers as floating point and writes large ones as `4.294967295e+09`, which config-store refuses. Pass numbers through `receipt-tracker.wholeNumber`.
- Do not use anything from Bitnami, chart or image: the user ruled it out. Use the official chart of a project, or its official image where it has no chart.
- Valkey comes from its official chart (`https://valkey.io/valkey-helm`) and RustFS from its own (`https://charts.rustfs.com`). authorization-server gets the cache address from the Valkey chart's own name template through `.Subcharts.valkey`. A checksum annotation restarts it when that address changes, because it reads it only at startup.
- The PostgreSQL project publishes no chart, so `templates/postgresql.yaml` runs the official `postgres` image as one pod with one volume. The operators that have charts, such as CloudNativePG, must be installed in the cluster before a chart can use them.
  - The four services sign in with `postgresql.auth`, unless their own settings name a Secret. Postgres reads those values only when it creates its data.
  - An empty `postgresql.auth.password` means the one in the Secret `<release>-postgresql`, or else a random one. The template `receipt-tracker.postgresql.password` puts it into the values, so that every Secret of one render has the same. A set value wins. Releases from before chart 0.9.0 keep `postgres`, the default they had; `NOTES.txt` warns about it.
  - That Secret stays after `helm uninstall`, because the volume does. Rendering stops if the volume is there without it, and if `postgresql.enabled` is false while a service still needs the password.
  - The volume stays after `helm uninstall`.
  - A release installed with chart 0.2.0 or older cannot be upgraded in place: Kubernetes refuses to change the Bitnami StatefulSet of the same name. Dump the databases, delete that StatefulSet, upgrade and restore. The old volume is left alone.
- Object storage is either the RustFS subchart (`rustfs.enabled`, the default) or an external S3 service (`file_vault.object_storage`). The `receipt-tracker.objectStorage.*` templates choose between them, and rendering stops with a message when the settings do not fit together.
  - With RustFS, an init container of file-vault waits for it and creates the bucket. The service and Secret names come from the subchart's own templates through `.Subcharts.rustfs`. An external bucket must exist already.
  - The RustFS chart defaults to four pods, an Ingress and the `local-path` storage class; `values.yaml` changes these to one pod, none and the cluster's default.
  - The RustFS keys and the signing key are random and kept on upgrades with `lookup`. That needs access to the cluster: where only `helm template` runs, as in Argo CD, supply `rustfs.secret.existingSecret`, `authorization_server.hashingKey` (with `generate: false`), `service_key` and `postgresql.auth.password` yourself. The chart cannot tell such a render from a first install, so it does not warn.
  - The generated signing key is in a Secret named `authorization-server`, without the release name. When turning `generate` off, use another name, because Helm deletes that one.
  - RustFS's volume and its Secret stay after `helm uninstall`, so a reinstall under the same name finds the files.
- The Go images are built with `src/` as context, because every service uses `src/common`: `docker build -f src/services/<service>/dockerfile src`. The folders keep their relative places inside the build, so that `replace common => ../../common` works. `src/.dockerignore` lists what may enter the context; a service that embeds a file other than Go source needs it added there. The landing page is built from its own folder.
- A change in `src/common` runs the workflow of every Go service. The image tag comes from each service's `VERSION`, so raise all six, or the existing tags are overwritten.
- Each service has a workflow that tests it on every branch and, on `main`, then pushes its image as `latest` and as the version in `VERSION`. It runs only when that service, something it is built from, or the workflow file itself changes, or when started by hand from the Actions tab.
- The Go images contain only a static binary and run as user 65532. They have no shell. Images of services that may make TLS calls include CA certificates: those that call the gateway, for an https `GATEWAY_URL`, and file-vault, for `MINIO_SECURE=true`. Add them to another service if it makes TLS calls that verify the server.
- file-vault holds uploads in memory, at most 4 at a time and about 100 MiB each while a buffer grows, so about 400 MiB plus what the garbage collector has yet to free. The chart sets no memory limit, because the peak has not been measured and a limit that is too low ends all uploads in progress.
- `max_accounts` times `storage_quota_mib` is the most that users can store: 20 times 500 MiB by default, which just fits the 10 GiB volume of RustFS (`rustfs.storageclass.dataStorageSize`). Raise them together.
- Images come from `ghcr.io/mbrunhoej`. The chart is published on pushes to `main` that touch `deploy/helm` or its tests in `deploy/tests/helm`, so that a corrected test releases a chart it had stopped; raise `version` in `Chart.yaml` when changing it. The workflow first runs `deploy/tests/helm/render.sh`, which checks the rendered chart; a failure stops the release. For `lookup` the tests pretend to be a cluster, with a small server on localhost. The runner's own Helm is used, now version 4, which looks up every rendered kind in that cluster: add a new kind to `Cluster.kinds` in the tests.

## Rules

- A new service needs changes in: the Makefile, the local `services.yaml`, the nginx config, the Helm templates and values (`metrics.yaml` and the queries in `dashboards/` list the components), and a workflow (triggered by `src/common/**` too, if it uses it).
- Treat the chart as unfinished. Read "Known problems" in `CLAUDE.md` before trying to install it.
- Default credentials such as `postgres` and `minioadmin` are for local use only. The chart has none.
- Never open the local setup to the internet: it has no TLS, a known signing key, and publishes Postgres, RustFS and Valkey on all network interfaces with default passwords or none.
