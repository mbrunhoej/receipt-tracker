"""Render tests for the Helm chart. Run them with render.sh. The TC numbers are the case IDs."""
import base64
import json
import os
import re
import shutil
import subprocess
import tempfile
import textwrap
import threading
import unittest
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import quote, urlsplit

import yaml

CHART, HELM = os.environ["CHART"], os.environ.get("HELM", "helm")
STORAGE = "file_vault.object_storage."
CREDENTIALS = STORAGE + "credentials."
GENERATED = "receipt-tracker-rustfs"
EXT = ["rustfs.enabled=false", STORAGE + "address=s3.example.com:9443"]
KEYS = [CREDENTIALS + "access_key=AKtest", CREDENTIALS + "secret_key=SKtest"]
EXT_OK = EXT + KEYS
SERVICES = ("file-vault", "user-manager", "receipt-manager", "config-store")
NO_POSTGRES = "postgresql.enabled=false"
LOGIN = ["postgresql.auth.username=app", "postgresql.auth.password="]
ROUTED = ("authorization-server", *SERVICES)
PORTS = {service: 8001 + i for i, service in enumerate((*ROUTED, "landing-page"))}
COMPONENTS = ("gateway", *PORTS)
DEPENDENCIES = ("postgresql", "valkey", "rustfs")
METRICS = "metrics.serviceMonitor."
MONITORED = [METRICS + "enabled=true"]
NO_PUSH = "rustfs.config.rustfs.obs_endpoint.enabled=false"
DASHBOARDS = "metrics.dashboards."
SIGNING = "authorization_server.hashingKey."
# Helm replaces lists, so these need the name again.
HTTPS = ["route.parentRefs[0].name=lan", "route.parentRefs[0].namespace=envoy-gateway-system",
         "route.parentRefs[0].sectionName=https"]
REDIRECT = "route.httpsRedirect."
TO_HTTPS = [REDIRECT + "enabled=true", REDIRECT + "parentRefs[0].name=lan",
            REDIRECT + "parentRefs[0].namespace=envoy-gateway-system"]
OWN_KEYS = ["rustfs.secret.generate=false", "rustfs.secret.existingSecret="]
SHARED = ["postgresql.auth.existingSecretName=my-pg", LOGIN[0]]
SHARED_KEY = "postgresql.auth.existingSecretPasswordKey="
OWN_LOGIN = ".database.credentials.existingSecretName="
OWN_SERVICE_KEY = "service_key.existingSecretName=my-key"
# The values name a Secret of the user's own like one of the chart's.
SAME_NAME = {"authorization-server": [SIGNING + "generate=false", SIGNING + "existingSecretName=authorization-server"],
             "user-manager": ["user_manager" + OWN_LOGIN + "user-manager"]}
DATABASE_KEYS = {"DATABASE_USERNAME", "DATABASE_PASSWORD"}
STORAGE_KEYS = {"MINIO_ACCESS_KEY", "MINIO_SECRET_KEY"}


def values_key(service):
    """The name of a component in values.yaml."""
    return "landingPage" if service == "landing-page" else service.replace("-", "_")


CHANGED_PORTS = [f"{values_key(service)}.service.port={port}" for service, port in PORTS.items()]

# name: (release, values)
RENDERS = {
    "default": ("rt", []),
    "again": ("rt", []),
    "receipt-tracker": ("receipt-tracker", []),
    "my-rustfs": ("my-rustfs", []),
    "renamed": ("rt", ["rustfs.fullnameOverride=store", "rustfs.service.endpoint.port=9100",
                       "rustfs.config.rustfs.address=:9100"]),
    "bucket": ("rt", [STORAGE + "bucket_name=my-bucket"]),
    "existing": ("rt", ["rustfs.secret.generate=false", "rustfs.secret.existingSecret=my-s3"]),
    "own keys": ("rt", OWN_KEYS + ["rustfs.secret.rustfs.access_key=AKtest",
                                   "rustfs.secret.rustfs.secret_key=SKtest"]),
    "no own keys": ("rt", OWN_KEYS),
    "secure ignored": ("rt", [STORAGE + "secure=true"]),
    "external": ("rt", EXT_OK + [STORAGE + "secure=true"]),
    "external http": ("rt", EXT_OK + [STORAGE + "address=s3.example.com", STORAGE + "secure=false"]),
    "external secret": ("rt", EXT + [CREDENTIALS + "existingSecretName=aws"]),
    "external mapped": ("rt", EXT + [CREDENTIALS + "existingSecretName=aws",
                                     CREDENTIALS + "existingSecretAccessKey=id",
                                     CREDENTIALS + "existingSecretSecretKey=key"]),
    "address empty": ("rt", EXT_OK + [STORAGE + "address="]),
    "address https": ("rt", EXT_OK + [STORAGE + "address=https://s3.example.com"]),
    "address http": ("rt", EXT_OK + [STORAGE + "address=http://s3.example.com:9000"]),
    "address with rustfs": ("rt", [STORAGE + "address=s3.example.com"]),
    "no credentials": ("rt", EXT),
    "only access key": ("rt", EXT + KEYS[:1]),
    "only secret key": ("rt", EXT + KEYS[1:]),
    "external database": ("rt", [NO_POSTGRES, LOGIN[1] + "secret",
                                 "file_vault.database.address=db.example.com"]),
    "external database login": ("rt", [NO_POSTGRES, LOGIN[0], LOGIN[1] + "secret"]),
    "login": ("rt", [LOGIN[0], LOGIN[1] + "p@ss:/?#%"]),
    "numeric password": ("rt", ["postgresql.auth.password=12345"]),
    "empty password": ("rt", ["postgresql.auth.password="]),
    "volume": ("rt", ["postgresql.persistence.size=3Gi", "postgresql.persistence.storageClass=fast"]),
    "no volume": ("rt", ["postgresql.persistence.enabled=false"]),
    "my-valkey": ("my-valkey", []),
    "cache renamed": ("rt", ["valkey.fullnameOverride=cache"]),
    "cache port": ("rt", ["valkey.service.port=6380"]),
    "no valkey": ("rt", ["valkey.enabled=false"]),
    "other gateway": ("rt", ["route.parentRefs[0].name=other", "route.parentRefs[0].namespace=infra"]),
    "service ports": ("rt", CHANGED_PORTS),
    "monitored ports": ("rt", CHANGED_PORTS + MONITORED),
    "route host": ("rt", ["route.host=r.example.com"]),
    "extra hosts": ("rt", ["route.extraHosts={a.example.com,b.example.com}"]),
    "no route": ("rt", ["route.enabled=false"]),
    "no route or gateway": ("rt", ["route.enabled=false", "route.parentRefs=null"]),
    "gateway null": ("rt", ["route.parentRefs=null"]),
    "gateway empty": ("rt", ["route.parentRefs={}"]),
    "monitored": ("rt", MONITORED),
    "monitored again": ("receipt-tracker", MONITORED),
    "monitored settings": ("rt", MONITORED + [METRICS + "interval=1m", METRICS + "scrapeTimeout=20s",
                                              METRICS + "labels.release=prom"]),
    "not monitored": ("rt", [METRICS + "enabled=false"]),
    "no dashboards": ("rt", [DASHBOARDS + "enabled=false"]),
    "dashboard settings": ("rt", [DASHBOARDS + "labels.team=ops", DASHBOARDS + "labels.grafana_dashboard=2",
                                  DASHBOARDS + "annotations.grafana_folder=Receipts"]),
    "dependencies renamed": ("rt", ["valkey.fullnameOverride=cache", "valkey.service.port=6380",
                                    "rustfs.fullnameOverride=store", "rustfs.service.endpoint.port=9100",
                                    "rustfs.config.rustfs.address=:9100"]),
    "dependencies nicknamed": ("rt", ["valkey.nameOverride=kv", "rustfs.nameOverride=s3"]),
    "cache login": ("rt", ["valkey.auth.enabled=true", "valkey.auth.usersExistingSecret=my-users",
                           "valkey.auth.aclUsers.default.permissions=~* &* +@all"]),
    "distributed": ("rt", ["rustfs.mode.standalone.enabled=false", "rustfs.mode.distributed.enabled=true"]),
    "no cache exporter": ("rt", ["valkey.metrics.enabled=false"]),
    # null, because --set turns {} into a list with an empty string.
    "no collector": ("rt", [NO_PUSH, "rustfs.extraContainers=null"]),
    "own service key": ("rt", ["service_key.existingSecretName=my-key", "service_key.existingSecretKey=key"]),
    "own service key, default name": ("rt", ["service_key.existingSecretName=my-key"]),
    "no proxies": ("rt", ["trusted_proxies=0"]),
    "two proxies": ("rt", ["trusted_proxies=2"]),
    "quota": ("rt", ["storage_quota_mib=2000000"]),
    "no quota": ("rt", ["storage_quota_mib=0"]),
    "many accounts": ("rt", ["max_accounts=2000000"]),
    "no accounts": ("rt", ["max_accounts=0"]),
    "external database without password": ("rt", [NO_POSTGRES]),
    "external database with secrets": ("rt", [NO_POSTGRES] + [
        f"{service.replace('-', '_')}.database.credentials.existingSecretName=my-db" for service in SERVICES]),
    "own signing key": ("rt", [SIGNING + "generate=false", SIGNING + "existingSecretName=my-signing",
                               SIGNING + "secretKey=key"]),
    "no signing key": ("rt", [SIGNING + "generate=false", SIGNING + "existingSecretName="]),
    "file timeout": ("rt", ["route.fileVaultTimeout=10m"]),
    "no file timeout": ("rt", ["route.fileVaultTimeout="]),
    "redirect": ("rt", TO_HTTPS + HTTPS + [REDIRECT + "parentRefs[0].sectionName=http", "route.host=r.example.com"]),
    "redirect extra hosts": ("rt", TO_HTTPS + HTTPS + [REDIRECT + "parentRefs[0].sectionName=http",
                                                      "route.extraHosts={a.example.com}"]),
    "redirect without gateway": ("rt", HTTPS + TO_HTTPS[:1]),
    "redirect without listener": ("rt", TO_HTTPS + HTTPS),
    "redirect but app on all listeners": ("rt", TO_HTTPS + [REDIRECT + "parentRefs[0].sectionName=http"]),
    "redirect to itself": ("rt", TO_HTTPS + HTTPS + [REDIRECT + "parentRefs[0].sectionName=https"]),
    "redirect without route": ("rt", TO_HTTPS + HTTPS + [REDIRECT + "parentRefs[0].sectionName=http",
                                                 "route.enabled=false"]),
    "shared": ("rt", SHARED),
    "shared key": ("rt", SHARED + [SHARED_KEY + "pw"]),
    "shared numeric username": ("rt", SHARED[:1] + ["postgresql.auth.username=12345"]),
    "shared and password": ("rt", SHARED + [LOGIN[1] + "x"]),
    "shared and password, external database": ("rt", SHARED + [LOGIN[1] + "x", NO_POSTGRES]),
    "shared without key": ("rt", SHARED + [SHARED_KEY]),
    "shared without key, external database": ("rt", SHARED + [SHARED_KEY, NO_POSTGRES]),
    "no key": ("rt", [SHARED_KEY]),
    "shared external database": ("rt", SHARED + [NO_POSTGRES]),
    "own login and service key": ("rt", ["user_manager" + OWN_LOGIN + "my-db", OWN_SERVICE_KEY]),
    "own signing and service key": ("rt", [SIGNING + "generate=false", SIGNING + "existingSecretName=my-signing",
                                           OWN_SERVICE_KEY]),
    "external and shared": ("rt", EXT_OK + SHARED),
    "external and own login": ("rt", EXT_OK + ["file_vault" + OWN_LOGIN + "my-db"]),
    "same name, RustFS": ("rt", ["rustfs.secret.generate=false", "rustfs.secret.existingSecret=file-vault"]),
    "same name, Postgres": ("rt", ["service_key.existingSecretName=rt-postgresql"]),
    "same name, generated RustFS": ("rt", ["service_key.existingSecretName=" + GENERATED]),
} | {
    f"same name, {name}": ("rt", values) for name, values in SAME_NAME.items()
} | {
    f"same name, {name}, own service key": ("rt", values + [OWN_SERVICE_KEY]) for name, values in SAME_NAME.items()
} | {
    f"shared, {service} secret": ("rt", SHARED + [
        values_key(service) + ".database.credentials.existingSecretName=my-db"]) for service in SERVICES
} | {
    f"dependencies {kind}": ("rt", [f"valkey.service.type={kind}", f"rustfs.service.type={kind}"])
    for kind in ("LoadBalancer", "NodePort")
} | {
    f"monitored {kind}": ("rt", MONITORED + [f"{values_key(service)}.service.type={kind}" for service in COMPONENTS])
    for kind in ("LoadBalancer", "NodePort")
} | {f"{service} secret": ("rt", [service.replace("-", "_") + ".database.credentials.existingSecretName=my-db"])
     for service in SERVICES}


# The metrics of the exporters that a dashboard may use: the useful part of what Prometheus read from the
# versions this chart pins, on 2026-12-30. Take a new name from a real scrape, not from a dashboard.
EXPORTED = set("""
pg_up pg_database_size_bytes pg_locks_count pg_settings_max_connections pg_settings_shared_buffers_bytes
pg_stat_activity_count pg_stat_activity_max_tx_duration pg_stat_bgwriter_buffers_alloc_total
pg_stat_database_blks_hit pg_stat_database_blks_read pg_stat_database_conflicts pg_stat_database_deadlocks
pg_stat_database_numbackends pg_stat_database_temp_bytes pg_stat_database_temp_files
pg_stat_database_tup_deleted pg_stat_database_tup_fetched pg_stat_database_tup_inserted
pg_stat_database_tup_returned pg_stat_database_tup_updated pg_stat_database_xact_commit
pg_stat_database_xact_rollback pg_wal_segments pg_wal_size_bytes

redis_up redis_blocked_clients redis_commands_duration_seconds_total redis_commands_failed_calls_total
redis_commands_processed_total redis_commands_total redis_connected_clients redis_connections_received_total
redis_cpu_sys_seconds_total redis_cpu_user_seconds_total redis_db_avg_ttl_seconds redis_db_keys
redis_db_keys_expiring redis_evicted_keys_total redis_expired_keys_total redis_keyspace_hits_total
redis_keyspace_misses_total redis_mem_fragmentation_ratio redis_memory_max_bytes redis_memory_used_bytes
redis_memory_used_peak_bytes redis_memory_used_rss_bytes redis_net_input_bytes_total
redis_net_output_bytes_total redis_rejected_connections_total redis_uptime_in_seconds

rustfs_cluster_capacity_free_bytes rustfs_cluster_capacity_raw_total_bytes
rustfs_cluster_capacity_usable_total_bytes rustfs_cluster_capacity_used_bytes rustfs_cluster_drive_free_bytes
rustfs_cluster_drive_total_bytes rustfs_cluster_drive_used_bytes rustfs_cluster_health_drives_count
rustfs_cluster_health_drives_offline_count rustfs_cluster_health_drives_online_count
rustfs_drive_runtime_state rustfs_http_server_active_requests rustfs_http_server_failures_total
rustfs_http_server_request_body_bytes_total rustfs_http_server_requests_total
rustfs_http_server_response_body_bytes_total rustfs_process_cpu_percent rustfs_process_memory_bytes
rustfs_process_uptime_seconds rustfs_s3_get_object_total rustfs_s3_http_requests_total
rustfs_s3_put_object_total
""".split())
EXPORTED_HISTOGRAMS = {"rustfs_http_server_request_duration_seconds", "rustfs_s3_get_object_duration_ms",
                       "rustfs_s3_put_object_duration_ms"}
# What the Go client adds by itself.
RUNTIME = set("""go_gc_duration_seconds go_goroutines go_info go_memstats_alloc_bytes go_memstats_heap_alloc_bytes
go_memstats_heap_inuse_bytes go_memstats_sys_bytes go_threads process_cpu_seconds_total process_max_fds
process_network_receive_bytes_total process_network_transmit_bytes_total process_open_fds
process_resident_memory_bytes process_start_time_seconds process_virtual_memory_bytes""".split())
# Every replica reports the same number for these, because it comes from what they share.
SHARED_GAUGES = set("""receipts_stored receipts_owners receipts_with_files receipts_attached_files
receipts_by_deadline files_stored files_stored_bytes files_owners files_largest_owner_bytes users_accounts
cache_stored_keys settings_users_with_own_settings""".split())
GRAFANA_VARIABLES = set("""__all __interval __interval_ms __rate_interval __range __range_s __range_ms __from __to
__url_time_range __field __value __data __series __dashboard __org __user""".split())
SOURCE = {"type": "prometheus", "uid": "${datasource}"}
STRING = r'"(?:[^"\\]|\\.)*"'
SELECTOR = re.compile(r"([a-zA-Z_:][\w:]*)?\{((?:[^{}\"]|%s)*)\}" % STRING)
MATCHER = re.compile(r"(\w+)\s*(=~|!~|!=|=)\s*(%s)" % STRING)
AGGREGATIONS = {"sum", "min", "max", "avg", "count", "group", "stddev", "stdvar", "quantile", "count_values"}
# A function before its bracket, with the labels it keeps or drops, if those come first.
CALL = re.compile(r"(\w*)\s*(?:\b(by|without)\s*\(([^()]*)\)\s*)?$")
MODIFIERS = {"by", "without", "on", "ignoring", "group_left", "group_right"}


def dashboard_files():
    folder = os.path.join(CHART, "dashboards")
    texts = {}
    for name in sorted(os.listdir(folder)):
        with open(os.path.join(folder, name)) as file:
            texts[name] = file.read()
    return texts


def panels(dashboard):
    """All panels, also those inside a closed row."""
    for panel in dashboard.get("panels", []):
        yield panel
        yield from panels(panel)


def variables(dashboard):
    return dashboard["templating"]["list"]


def panel_queries(dashboard):
    """(panel title, legend, query) of every target."""
    return [(p["title"], t.get("legendFormat") or "", t["expr"]) for p in panels(dashboard)
            for t in p.get("targets", [])]


def variable_queries(dashboard):
    return [v["query"]["query"] for v in variables(dashboard) if v["type"] == "query"]


def split(query):
    """The query with each selector as metric{} and each string as "number", the matchers and the strings."""
    selectors, strings = [], []

    def replace(match):
        if match[0][0] == '"':
            strings.append(match[0][1:-1])
            return f'"{len(strings) - 1}"'
        selectors.append((match[1] or "", [(k, op, v[1:-1]) for k, op, v in MATCHER.findall(match[2])]))
        return f"{match[1] or ''}{{}}"

    return re.sub(f"{STRING}|{SELECTOR.pattern}", replace, query), selectors, strings


def calls(text):
    """The outermost brackets in a split query: function, by or without or None, its labels, arguments."""
    depth = start = 0
    for at, char in enumerate(text):
        if char == "(":
            start, depth = (start if depth else at), depth + 1
        elif char == ")":
            depth -= 1
            name, how, labels = CALL.search(text[:start]).groups()
            if depth == 0 and name not in MODIFIERS:
                after = re.match(r"\s*(by|without)\s*\(([^()]*)\)", text[at + 1:])
                how, labels = after.groups() if after else (how, labels)
                yield name, how, re.findall(r"\w+", labels or ""), text[start + 1:at]


def survives(label, text, strings):
    """Whether the label is still there in the result of a split query, as far as the query decides that."""
    for name, how, labels, arguments in calls(text):
        if name == "label_replace" and strings[int(re.findall(r'"(\d+)"', arguments)[-4])] == label:
            continue
        if name in ("vector", "scalar") or (name == "histogram_quantile" and label == "le"):
            return False
        if name in AGGREGATIONS and (how is None or (label in labels) != (how == "by")):
            return False
        if not survives(label, arguments, strings):
            return False
    return True


def aggregation(text, at):
    """The innermost aggregation around a position in a split query."""
    depth = 0
    for i in range(at - 1, -1, -1):
        depth += (text[i] == ")") - (text[i] == "(")
        if depth < 0:
            depth, name = 0, CALL.search(text[:i])[1]
            if name in AGGREGATIONS:
                return name
    return None


def defined_metrics():
    """The metrics that the code of this repository defines, with their types."""
    source, found = os.path.join(CHART, "../../src"), {}
    for folder, _, names in os.walk(source):
        for name in names:
            if name.endswith(".go") and not name.endswith("_test.go"):
                with open(os.path.join(folder, name)) as file:
                    text = file.read()
                found |= {metric: kind.lower() for kind, metric in
                          re.findall(r'(Counter|Gauge|Histogram)Opts\{\s*Name:\s*"(\w+)"', text)}
                found |= dict.fromkeys(re.findall(r'NewDesc\(\s*"(\w+)"', text), "other")
    with open(os.path.join(source, "services/landing-page/metrics.js")) as file:
        text = file.read()
    return found | dict(re.findall(r"^  (\w+): \['(counter|gauge|histogram)'", text, re.M)
                        + re.findall(r"# TYPE (\w+) (counter|gauge|histogram)", text))


class Cluster(BaseHTTPRequestHandler):
    """The little of the Kubernetes API that Helm needs. The names after /at/ in the address are its content."""
    # Helm 4 refuses to render a kind that the cluster does not know.
    kinds = {"v1": ("ConfigMap", "PersistentVolumeClaim", "Pod", "Secret", "Service", "ServiceAccount"),
             "apps/v1": ("Deployment", "StatefulSet"), "gateway.networking.k8s.io/v1": ("HTTPRoute",)}
    secrets = {
        "old": {"rt-postgresql": {"POSTGRES_USER": "postgres", "POSTGRES_PASSWORD": "postgres"},
                "rt-service-key": {"SERVICE_KEY": "kept-service-key"}, "authorization-server": {"HASHING_KEY": "123"}},
        "volume": {}, "empty": {}}
    secrets["old-names"] = secrets["old"] | {
        "receipt-tracker-rustfs-credentials": {"RUSTFS_ACCESS_KEY": "old-access", "RUSTFS_SECRET_KEY": "old-secret"}}
    secrets["new-names"] = {
        "rt-postgresql": {"POSTGRES_USER": "postgres", "POSTGRES_PASSWORD": "new-password"},
        "authorization-server": {"HASHING_KEY": "456", "SERVICE_KEY": "new-service-key"},
        "user-manager": {"DATABASE_USERNAME": "postgres", "DATABASE_PASSWORD": "new-password",
                         "SERVICE_KEY": "new-service-key"},
        "receipt-tracker-rustfs": {"RUSTFS_ACCESS_KEY": "new-access", "RUSTFS_SECRET_KEY": "new-secret"}}
    secrets["both-names"] = secrets["old-names"] | secrets["new-names"]
    for name in ("user-manager", "authorization-server"):
        secrets[f"only-{name}"] = {"rt-postgresql": secrets["old"]["rt-postgresql"],
                                   name: {"SERVICE_KEY": f"key-of-{name}"}}

    def do_GET(self):
        _, _, state, path = self.path.split("?")[0].split("/", 3)
        kind, name = path.split("/")[-2:] if "/" in path else ("", path)
        found = None
        # Helm refuses to take over objects that do not belong to the release.
        metadata = {"name": name, "namespace": "shop", "labels": {"app.kubernetes.io/managed-by": "Helm"},
                    "annotations": {"meta.helm.sh/release-name": "rt", "meta.helm.sh/release-namespace": "shop"}}
        version = path.removeprefix("apis/").removeprefix("api/")
        if path == "version":
            found = {"major": "1", "minor": "33", "gitVersion": "v1.33.0"}
        elif path == "api":
            found = {"kind": "APIVersions", "versions": ["v1"]}
        elif path == "apis":
            found = {"kind": "APIGroupList", "apiVersion": "v1", "groups": [
                {"name": group.split("/")[0], "versions": [{"groupVersion": group, "version": "v1"}],
                 "preferredVersion": {"groupVersion": group, "version": "v1"}} for group in self.kinds if "/" in group]}
        elif version in self.kinds:
            found = {"kind": "APIResourceList", "groupVersion": version, "resources": [
                {"name": kind.lower() + "s", "singularName": "", "namespaced": True, "kind": kind, "verbs": ["get"]}
                for kind in self.kinds[version]]}
        elif kind == "secrets" and name in self.secrets[state]:
            found = {"kind": "Secret", "apiVersion": "v1", "metadata": metadata, "data": {
                key: base64.b64encode(value.encode()).decode() for key, value in self.secrets[state][name].items()}}
        elif name == "postgres-data-rt-postgresql-0" and state != "empty":
            found = {"kind": "PersistentVolumeClaim", "apiVersion": "v1", "metadata": metadata}
        body = json.dumps(found or {"kind": "Status", "apiVersion": "v1", "status": "Failure",
                                    "reason": "NotFound", "code": 404}).encode()
        self.send_response(200 if found else 404)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


def helm(*args, values=()):
    command = [HELM, *args]
    for value in values:
        command += ["--set", value]
    return subprocess.run(command, capture_output=True, text=True, timeout=50)


pool = ThreadPoolExecutor()
RESULTS = {name: pool.submit(helm, "template", release, CHART, "-n", "shop", values=values)
           for name, (release, values) in RENDERS.items()}
LINTS = {name: pool.submit(helm, "lint", CHART, "-n", "shop", values=RENDERS[name][1])
         for name in ("default", "external")}

server = ThreadingHTTPServer(("127.0.0.1", 0), Cluster)
threading.Thread(target=server.serve_forever, daemon=True).start()


def helm_in(state, values, chart=CHART, args=()):
    """Renders against the pretended cluster, never against a real one."""
    with tempfile.NamedTemporaryFile("w", suffix=".yaml") as file:
        yaml.safe_dump({
            "apiVersion": "v1", "kind": "Config", "current-context": "test", "users": [{"name": "test", "user": {}}],
            "clusters": [{"name": "test", "cluster": {"server": f"http://127.0.0.1:{server.server_port}/at/{state}"}}],
            "contexts": [{"name": "test", "context": {"cluster": "test", "user": "test"}}]}, file)
        file.flush()
        # Helm 4 validates against the cluster's OpenAPI schema here, which the pretended cluster does not have.
        return helm("--kubeconfig", file.name, "template", "rt", chart, "-n", "shop", "--dry-run=server",
                    "--disable-openapi-validation", *args, values=[METRICS + "enabled=false", *values])


CLUSTERS = {
    "upgrade": ("old", []),
    "upgrade with a password": ("old", [LOGIN[1] + "chosen"]),
    "volume without password": ("volume", []),
    "volume and password": ("volume", [LOGIN[1] + "chosen"]),
    "volume not used": ("volume", ["postgresql.persistence.enabled=false"]),
    "first install": ("empty", []),
    "shared, volume": ("volume", SHARED),
    "shared, upgrade": ("old", SHARED),
} | {state: (state, []) for state in ("old-names", "new-names", "both-names", "only-user-manager",
                                     "only-authorization-server")}
RESULTS |= {name: pool.submit(helm_in, state, values) for name, (state, values) in CLUSTERS.items()}


def readme_example():
    """The values that the README gives for rendering without access to the cluster."""
    with open(os.path.join(CHART, "../../README.md")) as file:
        blocks = re.findall(r"^( *)```yaml\n(.*?)^\1```", file.read(), re.M | re.S)
    [example] = [text for _, text in blocks if "existingSecretPasswordKey" in text]
    return yaml.safe_load(textwrap.dedent(example))


def helm_with(values):
    """Renders like the README's Argo CD example: a values file, and no cluster."""
    with tempfile.NamedTemporaryFile("w", suffix=".yaml") as file:
        yaml.safe_dump(values, file)
        file.flush()
        return helm("template", "receipt-tracker", CHART, "-n", "shop", "-f", file.name,
                    values=["route.extraHosts={receipt-tracker.eu}"])


def notes(*values, state=None):
    """The text shown after installing. helm template leaves it out, so this renders it as a manifest."""
    with tempfile.TemporaryDirectory() as folder:
        chart = os.path.join(folder, "chart")
        shutil.copytree(CHART, chart)
        os.rename(os.path.join(chart, "templates/NOTES.txt"), os.path.join(chart, "notes"))
        with open(os.path.join(chart, "templates/notes.yaml"), "w") as file:
            file.write('{apiVersion: v1, kind: ConfigMap, metadata: {name: notes}, '
                       'data: {text: {{ tpl (.Files.Get "notes") . | quote }}}}')
        only = ("--show-only", "templates/notes.yaml")
        result = helm_in(state, values, chart, only) if state else helm("template", "rt", chart, *only, values=values)
    if result.returncode:
        raise AssertionError(result.stderr)
    [found] = [doc for doc in yaml.safe_load_all(result.stdout) if doc]
    return found["data"]["text"]


def containers(doc):
    spec = doc["spec"]
    pod = spec if doc["kind"] == "Pod" else spec.get("template", {}).get("spec", {})
    return (pod.get("initContainers") or []) + (pod.get("containers") or [])


def with_image(docs, text):
    """The workloads and bare pods with an image that contains the text."""
    return [d for d in docs if d["kind"] in ("Pod", "Deployment", "StatefulSet", "DaemonSet", "Job")
            and any(text in c["image"] for c in containers(d))]


def selected(docs, service):
    """The names of the workloads and bare pods whose pod labels the Service selects."""
    selector = service["spec"]["selector"].items()
    return [d["metadata"]["name"] for d in docs if d["kind"] == "Pod" or "template" in d.get("spec", {})
            if selector <= ((d if d["kind"] == "Pod" else d["spec"]["template"])["metadata"].get("labels")
                            or {}).items()]


def decoded(secret):
    values = {key: base64.b64decode(value or "").decode()
              for key, value in (secret.get("data") or {}).items()}
    return values | (secret.get("stringData") or {})


def labelled(docs, selector):
    """The Services that have the labels."""
    return [d for d in docs if d["kind"] == "Service"
            and selector.items() <= (d["metadata"].get("labels") or {}).items()]


def without_hooks(docs):
    """Without the pods of Helm's tests, which exist only while a test runs."""
    return [d for d in docs if "helm.sh/hook" not in (d["metadata"].get("annotations") or {})]


def ids(docs):
    return sorted((d["kind"], d["metadata"].get("namespace", "shop"), d["metadata"]["name"]) for d in docs)


def monitor_names(release="rt", without=()):
    return sorted(f"{release}-{name}" for name in (*COMPONENTS, *DEPENDENCIES) if name not in without)


def env_from(container, kind):
    return [source[kind]["name"] for source in container.get("envFrom", []) if kind in source]


class ChartTest(unittest.TestCase):
    maxDiff = None

    def docs(self, name):
        result = RESULTS[name].result()
        self.assertEqual(result.returncode, 0, f"render '{name}': {result.stderr}")
        return [doc for doc in yaml.safe_load_all(result.stdout) if doc]

    def named(self, docs, kind, name):
        found = [d for d in docs if (d["kind"], d["metadata"]["name"]) == (kind, name)]
        self.assertEqual(len(found), 1, f"{kind} {name}")
        return found[0]

    def names(self, docs, kind):
        return [d["metadata"]["name"] for d in docs if d["kind"] == kind]

    def container(self, docs, deployment, name):
        found = [c for c in containers(self.named(docs, "Deployment", deployment)) if c["name"] == name]
        self.assertEqual(len(found), 1, f"container {name} in {deployment}")
        return found[0]

    def settings(self, docs, release="rt"):
        return self.named(docs, "ConfigMap", f"{release}-file-vault")["data"]

    def assert_storage_env(self, container, secret, access_key, secret_key):
        env = {e["name"]: e for e in container["env"]}
        for name, key in (("MINIO_ACCESS_KEY", access_key), ("MINIO_SECRET_KEY", secret_key)):
            ref = env[name]["valueFrom"]["secretKeyRef"]
            self.assertFalse(ref.get("optional", False), name)
            self.assertEqual((ref["name"], ref["key"]), (secret, key), name)

    def assert_rustfs_secret(self, docs, secret):
        """RustFS, file-vault and its init container all take the keys from this Secret."""
        self.assertEqual(env_from(self.container(docs, "rt-rustfs", "rustfs"), "secretRef"), [secret])
        for name in ("file-vault", "create-bucket"):
            self.assert_storage_env(self.container(docs, "rt-file-vault", name), secret,
                                    "RUSTFS_ACCESS_KEY", "RUSTFS_SECRET_KEY")

    def assert_fails(self, name, path):
        result = RESULTS[name].result()
        self.assertNotEqual(result.returncode, 0, f"render '{name}' succeeded")
        self.assertIn(path, result.stderr)

    def postgres(self, docs):
        """The StatefulSet of Postgres and its container."""
        found = with_image(docs, "/postgres:")
        self.assertEqual([(d["kind"], d["spec"]["replicas"]) for d in found], [("StatefulSet", 1)])
        return found[0], next(c for c in containers(found[0]) if "/postgres:" in c["image"])

    def login(self, docs, secret, prefix="DATABASE", user="USERNAME"):
        values = decoded(self.named(docs, "Secret", secret))
        return values[f"{prefix}_{user}"], values[f"{prefix}_PASSWORD"]

    def backends(self, docs, release="rt"):
        """The backendRefs of all rules of the HTTPRoute."""
        return [backend for rule in self.named(docs, "HTTPRoute", release)["spec"]["rules"]
                for backend in rule["backendRefs"]]

    def api_rules(self, docs):
        """The rules of the HTTPRoute that match a path under /api, and the other rules."""
        rules = self.named(docs, "HTTPRoute", "rt")["spec"]["rules"]
        api = [rule for rule in rules
               if any(m.get("path", {}).get("value", "/").startswith("/api") for m in rule.get("matches") or [])]
        return api, [rule for rule in rules if rule not in api]

    def test_tc01_defaults_are_valid(self):
        docs = self.docs("default")
        lint = LINTS["default"].result()
        self.assertEqual(lint.returncode, 0, lint.stdout + lint.stderr)
        wrong = [f"{d['metadata']['name']}: {key} is {value!r}" for d in docs if d["kind"] == "ConfigMap"
                 for key, value in (d.get("data") or {}).items() if not isinstance(value, str)]
        with self.subTest("ConfigMap values are strings"):
            self.assertEqual(wrong, [])
        ids = [(d["kind"], d["metadata"].get("namespace", "shop"), d["metadata"]["name"]) for d in docs]
        self.assertEqual(sorted(ids), sorted(set(ids)))

    def test_tc02_rustfs_is_one_private_pod(self):
        docs = self.docs("default")
        workloads = [(d["kind"], d["metadata"]["name"], d["spec"].get("replicas")) for d in docs
                     if d["kind"] in ("Deployment", "StatefulSet", "DaemonSet")
                     and any("rustfs" in c["image"] for c in d["spec"]["template"]["spec"]["containers"])]
        self.assertEqual(workloads, [("Deployment", "rt-rustfs", 1)])
        self.assertEqual(self.names(docs, "PersistentVolumeClaim"), ["rt-rustfs-data"])
        claim = self.named(docs, "PersistentVolumeClaim", "rt-rustfs-data")
        self.assertNotIn("storageClassName", claim["spec"])
        config = self.named(docs, "ConfigMap", "rt-rustfs-config")["data"]
        self.assertEqual(config["RUSTFS_CONSOLE_ENABLE"], "false")
        self.assertEqual(self.names(docs, "Ingress"), [])
        self.assertEqual(self.names(docs, "HTTPRoute"), ["rt"])
        self.assertNotIn("rustfs.com", yaml.safe_dump([d for d in docs if d["kind"] == "HTTPRoute"]))
        self.assertEqual([b["name"] for b in self.backends(docs) if "rustfs" in b["name"]], [])

    def test_tc03_address_is_the_rustfs_service(self):
        for name, service in (("default", "rt-rustfs-svc"), ("receipt-tracker", "receipt-tracker-rustfs-svc"),
                              ("my-rustfs", "my-rustfs-svc")):
            with self.subTest(name):
                docs = self.docs(name)
                settings = self.settings(docs, RENDERS[name][0])
                self.assertEqual(settings["MINIO_ADDRESS"], f"{service}.shop.svc.cluster.local:9000")
                self.assertEqual(settings["MINIO_SECURE"], "false")
                ports = {p["name"]: p["port"] for p in self.named(docs, "Service", service)["spec"]["ports"]}
                self.assertEqual(ports["endpoint"], 9000)

    def test_tc04_address_follows_rustfs_overrides(self):
        docs = self.docs("renamed")
        self.assertEqual(self.settings(docs)["MINIO_ADDRESS"], "store-svc.shop.svc.cluster.local:9100")
        ports = {p["name"]: p["port"] for p in self.named(docs, "Service", "store-svc")["spec"]["ports"]}
        self.assertEqual(ports["endpoint"], 9100)
        for name in ("create-bucket", "file-vault"):
            self.assertEqual(env_from(self.container(docs, "rt-file-vault", name), "configMapRef"),
                             ["rt-file-vault"])
        init = self.container(docs, "rt-file-vault", "create-bucket")
        self.assertIn('"http://$MINIO_ADDRESS"', " ".join(init["command"]))

    def test_tc05_init_container_creates_the_bucket(self):
        docs = self.docs("bucket")
        self.assertEqual(self.settings(docs)["MINIO_BUCKET_NAME"], "my-bucket")
        init = self.container(docs, "rt-file-vault", "create-bucket")
        self.assertEqual(env_from(init, "configMapRef"), ["rt-file-vault"])
        self.assertIn("$MINIO_BUCKET_NAME", " ".join(init["command"]))
        self.assert_rustfs_secret(docs, GENERATED)

    def test_tc06_keys_are_generated_and_kept(self):
        secrets = []
        for name in ("default", "again"):
            docs = self.docs(name)
            self.assert_rustfs_secret(docs, GENERATED)
            secret = self.named(docs, "Secret", GENERATED)
            self.assertEqual(secret["metadata"]["annotations"]["helm.sh/resource-policy"], "keep")
            keys = decoded(secret)
            self.assertTrue(keys["RUSTFS_ACCESS_KEY"] and keys["RUSTFS_SECRET_KEY"])
            self.assertNotEqual(keys["RUSTFS_ACCESS_KEY"], keys["RUSTFS_SECRET_KEY"])
            secrets.append(keys["RUSTFS_SECRET_KEY"])
        self.assertNotEqual(*secrets)

    def test_tc07_existing_rustfs_secret(self):
        docs = self.docs("existing")
        self.assertFalse({"my-s3", GENERATED} & set(self.names(docs, "Secret")))
        self.assert_rustfs_secret(docs, "my-s3")

    def test_tc08_rustfs_keys_as_values(self):
        docs = self.docs("own keys")
        keys = decoded(self.named(docs, "Secret", "rt-rustfs-secret"))
        self.assertEqual(keys, {"RUSTFS_ACCESS_KEY": "AKtest", "RUSTFS_SECRET_KEY": "SKtest"})
        self.assert_rustfs_secret(docs, "rt-rustfs-secret")
        self.assert_fails("no own keys", "secret.rustfs.access_key")

    def test_tc09_secure_is_only_for_external_storage(self):
        self.assertEqual(self.settings(self.docs("secure ignored"))["MINIO_SECURE"], "false")

    def test_tc10_external_storage(self):
        lint = LINTS["external"].result()
        self.assertEqual(lint.returncode, 0, lint.stdout + lint.stderr)
        for name, address, secure in (("external", "s3.example.com:9443", "true"),
                                      ("external http", "s3.example.com", "false")):
            with self.subTest(name):
                docs = self.docs(name)
                settings = self.settings(docs)
                self.assertEqual((settings["MINIO_ADDRESS"], settings["MINIO_SECURE"]), (address, secure))
                user, password = self.login(docs, "rt-postgresql", "POSTGRES", "USER")
                self.assertEqual(decoded(self.named(docs, "Secret", "file-vault")),
                                 {"MINIO_ACCESS_KEY": "AKtest", "MINIO_SECRET_KEY": "SKtest",
                                  "DATABASE_USERNAME": user, "DATABASE_PASSWORD": password})
                self.assert_storage_env(self.container(docs, "rt-file-vault", "file-vault"),
                                        "file-vault", "MINIO_ACCESS_KEY", "MINIO_SECRET_KEY")
                pod = self.named(docs, "Deployment", "rt-file-vault")["spec"]["template"]["spec"]
                self.assertFalse(pod.get("initContainers"))
                self.assertNotIn("rustfs", yaml.safe_dump(docs).lower())

    def test_tc11_external_storage_with_existing_secret(self):
        for name, keys in (("external secret", ("MINIO_ACCESS_KEY", "MINIO_SECRET_KEY")),
                           ("external mapped", ("id", "key"))):
            with self.subTest(name):
                docs = self.docs(name)
                self.assert_storage_env(self.container(docs, "rt-file-vault", "file-vault"), "aws", *keys)
                self.assertFalse({"aws", "file-vault-object-storage"} & set(self.names(docs, "Secret")))

    def test_tc12_wrong_address_is_refused(self):
        for name in ("address empty", "address https", "address http", "address with rustfs"):
            with self.subTest(name):
                self.assert_fails(name, "object_storage.address")

    def test_tc13_missing_credentials_are_refused(self):
        for name in ("no credentials", "only access key", "only secret key"):
            with self.subTest(name):
                self.assert_fails(name, "object_storage.credentials")

    def test_tc14_no_default_credentials(self):
        for name in ("default", "own keys", "external", "external http", "external secret", "external mapped"):
            with self.subTest(name):
                docs = self.docs(name)
                text = RESULTS[name].result().stdout + str([decoded(d) for d in docs if d["kind"] == "Secret"])
                for word in ("minioadmin", "rustfsadmin"):
                    self.assertNotIn(word, text.lower())

    def test_tc15_signing_key(self):
        docs = self.docs("default")
        key = decoded(self.named(docs, "Secret", "authorization-server"))["HASHING_KEY"]
        self.assertGreaterEqual(len(key), 40)
        server = self.container(docs, "rt-authorization-server", "authorization-server")
        self.assertIn("authorization-server", env_from(server, "secretRef"))

    def test_tc16_database_and_cache_addresses(self):
        def addresses(docs, release):
            return {s: self.named(docs, "ConfigMap", f"{release}-{s}")["data"]["DATABASE_ADDRESS"]
                    for s in SERVICES}

        for name in ("default", "receipt-tracker"):
            with self.subTest(name):
                docs, release = self.docs(name), RENDERS[name][0]
                self.assertEqual(addresses(docs, release),
                                 dict.fromkeys(SERVICES, f"{release}-postgresql.shop.svc.cluster.local"))
                self.named(docs, "Service", f"{release}-postgresql")
                cache = self.named(docs, "ConfigMap", f"{release}-authorization-server")["data"]["CACHE_ADDRESS"]
                self.assertEqual(cache, f"{release}-valkey.shop.svc.cluster.local")
                self.named(docs, "Service", f"{release}-valkey")
        docs = self.docs("external database")
        self.assertEqual(addresses(docs, "rt"),
                         dict.fromkeys(SERVICES, "rt-postgresql.shop.svc.cluster.local")
                         | {"file-vault": "db.example.com"})

    def test_tc17_images_that_still_exist(self):
        images = [c["image"] for d in self.docs("default")
                  if d["kind"] in ("Pod", "Deployment", "StatefulSet", "DaemonSet", "Job")
                  for c in containers(d)]
        for name, official in (("postgres", r"docker\.io/library/postgres:17($|[.-])"),
                               ("valkey", r"docker\.io/valkey/valkey:")):
            found = [i for i in images if f"/{name}:" in i]
            self.assertTrue(found, name)
            for image in found:
                self.assertRegex(image, "^" + official)
        self.assertEqual([i for i in images if "bitnami" in i.lower()], [])

    def test_tc18_chart_metadata(self):
        with open(os.path.join(CHART, "Chart.yaml")) as file:
            chart = yaml.safe_load(file)
        rustfs = [d for d in chart["dependencies"] if d["name"] == "rustfs"]
        self.assertEqual([(d["version"], d["repository"], d["condition"]) for d in rustfs],
                         [("1.1.0", "https://charts.rustfs.com", "rustfs.enabled")])
        self.assertGreater(tuple(map(int, chart["version"].split("."))), (0, 1, 61))

    def test_tc19_no_bitnami(self):
        paths = [os.path.join(CHART, name) for name in ("Chart.yaml", "values.yaml")]
        paths += [os.path.join(folder, name) for folder, _, names in os.walk(os.path.join(CHART, "templates"))
                  for name in names]
        texts = {"render": RESULTS["default"].result().stdout}
        for path in paths:
            with open(path) as file:
                texts[path] = file.read()
        self.docs("default")
        self.assertEqual([name for name, text in texts.items() if "bitnami" in text.lower()], [])
        chart, values = (yaml.safe_load(texts[path]) for path in paths[:2])
        self.assertNotIn("allowInsecureImages", (values.get("global") or {}).get("security") or {})
        self.assertEqual(sorted(d["name"] for d in chart["dependencies"]), ["rustfs", "valkey"])
        valkey = next(d for d in chart["dependencies"] if d["name"] == "valkey")
        self.assertEqual((valkey["version"], valkey["repository"], valkey["condition"]),
                         ("1.1.1", "https://valkey.io/valkey-helm", "valkey.enabled"))

    def test_tc20_valkey_is_one_pod_without_volume_or_password(self):
        docs = self.docs("default")
        # valkey.conf is written by the init script in one of these.
        config = yaml.safe_dump([d["data"] for d in docs if d["kind"] == "ConfigMap"
                                 and "valkey" in d["metadata"]["name"]], width=10**6)
        self.assertIn("valkey.conf", config)
        self.assertNotRegex(config, r"(?i)aclfile|requirepass|masterauth|primaryauth")
        found = with_image(docs, "/valkey:")
        self.assertEqual([(d["kind"], d["metadata"]["name"], d["spec"].get("replicas")) for d in found],
                         [("Deployment", "rt-valkey", 1)])
        self.assertEqual([n for n in self.names(docs, "PersistentVolumeClaim") if "valkey" in n], [])
        pod = found[0]["spec"]["template"]["spec"]
        mounts = {m["mountPath"]: m["name"] for m in self.container(docs, "rt-valkey", "valkey")["volumeMounts"]}
        self.assertIn("emptyDir", {v["name"]: v for v in pod["volumes"]}[mounts["/data"]])

    def test_tc21_cache_address_follows_valkey(self):
        for name, service, port in (("my-valkey", "my-valkey", "6379"), ("cache renamed", "cache", "6379"),
                                    ("cache port", "rt-valkey", "6380")):
            with self.subTest(name):
                docs = self.docs(name)
                config = self.named(docs, "ConfigMap", f"{RENDERS[name][0]}-authorization-server")["data"]
                self.assertEqual((config["CACHE_ADDRESS"], config["CACHE_PORT"]),
                                 (f"{service}.shop.svc.cluster.local", port))
                found = self.named(docs, "Service", service)
                self.assertIn(int(port), [p["port"] for p in found["spec"]["ports"]])
                workload = with_image(docs, "/valkey:")[0]
                self.assertIn(workload["metadata"]["name"], selected(docs, found))

    def test_tc22_postgres_server_and_service(self):
        docs = self.docs("default")
        server, container = self.postgres(docs)
        service = self.named(docs, "Service", "rt-postgresql")
        self.assertEqual(selected(docs, service), [server["metadata"]["name"]])
        port = next(p for p in service["spec"]["ports"] if p["port"] == 5432)
        target = port.get("targetPort", port["port"])
        ports = {p.get("name"): p["containerPort"] for p in container["ports"]}
        self.assertEqual(ports.get(target, target), 5432)
        self.assertIn(5432, ports.values())
        self.named(docs, "Service", server["spec"]["serviceName"])

    def test_tc23_postgres_data_is_on_the_volume(self):
        data = "/var/lib/postgresql/data"
        for name, claim in (("default", ("10Gi", None)), ("volume", ("3Gi", "fast")), ("no volume", None)):
            with self.subTest(name):
                server, container = self.postgres(self.docs(name))
                env = {e["name"]: e.get("value") for e in container.get("env", [])}
                pgdata = env.get("PGDATA", data) + "/"
                mounts = [m for m in container["volumeMounts"]
                          if pgdata.startswith(m["mountPath"].rstrip("/") + "/")]
                self.assertEqual(len(mounts), 1, "volumes that hold PGDATA")
                # The image declares a volume of its own at this path, which would hide one mounted above it.
                self.assertTrue((mounts[0]["mountPath"] + "/").startswith(data + "/"), mounts[0]["mountPath"])
                claims = {c["metadata"]["name"]: c["spec"]
                          for c in server["spec"].get("volumeClaimTemplates") or []}
                if claim is None:
                    self.assertEqual(claims, {})
                    volumes = {v["name"]: v for v in server["spec"]["template"]["spec"]["volumes"]}
                    self.assertIn("emptyDir", volumes[mounts[0]["name"]])
                    continue
                self.assertEqual(list(claims), [mounts[0]["name"]])
                spec = claims[mounts[0]["name"]]
                self.assertEqual(spec["resources"]["requests"]["storage"], claim[0])
                self.assertEqual("storageClassName" in spec, claim[1] is not None)
                self.assertEqual(spec.get("storageClassName"), claim[1])

    def test_tc24_services_and_server_share_credentials(self):
        for name, expected in (("login", ("app", "p@ss:/?#%")), ("numeric password", ("postgres", "12345"))):
            with self.subTest(name):
                docs = self.docs(name)
                [secret] = env_from(self.postgres(docs)[1], "secretRef")
                self.assertEqual(self.login(docs, secret, "POSTGRES", "USER"), expected)
                for service in SERVICES:
                    self.assertEqual(self.login(docs, service), expected, service)
        found = []
        for name in ("default", "again", "empty password", "receipt-tracker"):
            with self.subTest(name):
                docs = self.docs(name)
                [secret] = env_from(self.postgres(docs)[1], "secretRef")
                user, password = self.login(docs, secret, "POSTGRES", "USER")
                self.assertEqual(user, "postgres")
                self.assertRegex(password, r"^[A-Za-z0-9]{40}$")
                for service in SERVICES:
                    self.assertEqual(self.login(docs, service), (user, password), service)
                found.append(password)
        self.assertEqual(len(set(found)), 4)

    def test_tc25_existing_database_secret(self):
        for changed in SERVICES:
            with self.subTest(changed):
                docs = self.docs(f"{changed} secret")
                secrets = self.names(docs, "Secret")
                self.assertNotIn("my-db", secrets)
                for service in SERVICES:
                    self.assertEqual(env_from(self.container(docs, f"rt-{service}", service), "secretRef"),
                                     ["my-db" if service == changed else service])
                    # user-manager keeps its Secret, for the service key.
                    self.assertEqual(service in secrets, service != changed or service == "user-manager", service)
                [secret] = env_from(self.postgres(docs)[1], "secretRef")
                self.assertIn(secret, secrets)

    def test_tc26_external_database(self):
        docs = self.docs("external database login")
        self.assertEqual(with_image(docs, "/postgres:"), [])
        for kind in ("StatefulSet", "Service", "Secret"):
            self.assertNotIn("rt-postgresql", self.names(docs, kind), kind)
        for service in SERVICES:
            self.assertEqual(self.login(docs, service), ("app", "secret"), service)

    def test_tc27_route_parent_refs(self):
        before, after = (self.named(self.docs(name), "HTTPRoute", "rt")["spec"]
                         for name in ("default", "other gateway"))
        self.assertEqual(before["parentRefs"], [{"name": "lan", "namespace": "envoy-gateway-system"}])
        self.assertEqual(after["parentRefs"], [{"name": "other", "namespace": "infra"}])
        self.assertTrue(before["rules"])
        for key in ("hostnames", "rules"):
            self.assertEqual(before[key], after[key], key)

    def test_tc28_without_valkey(self):
        docs = self.docs("no valkey")
        self.assertEqual(with_image(docs, "/valkey:"), [])
        config = self.named(docs, "ConfigMap", "rt-authorization-server")["data"]
        self.assertEqual(config["CACHE_ADDRESS"], "rt-valkey.shop.svc.cluster.local")

    def test_tc29_cache_change_restarts_authorization_server(self):
        def checksum(name):
            pod = self.named(self.docs(name), "Deployment", "rt-authorization-server")["spec"]["template"]
            return (pod["metadata"].get("annotations") or {}).get("checksum/cache")

        default = checksum("default")
        self.assertTrue(default)
        for name in ("again", "other gateway"):
            self.assertEqual(checksum(name), default, name)
        self.assertEqual(len({default, checksum("cache renamed"), checksum("cache port")}), 3)

    def test_tc30_api_paths_go_to_their_service(self):
        api, _ = self.api_rules(self.docs("default"))
        found = [(rule["matches"], [b["name"] for b in rule["backendRefs"]], rule.get("filters")) for rule in api]
        rewrite = {"type": "URLRewrite",
                   "urlRewrite": {"path": {"type": "ReplacePrefixMatch", "replacePrefixMatch": "/"}}}
        expected = [([{"path": {"type": "PathPrefix", "value": f"/api/{service}"}}], [f"rt-{service}"], [rewrite])
                    for service in ROUTED]
        self.assertEqual(sorted(found, key=str), sorted(expected, key=str))

    def test_tc31_other_paths_go_to_the_landing_page(self):
        _, others = self.api_rules(self.docs("default"))
        self.assertEqual(len(others), 1)
        self.assertIn(others[0].get("matches") or [], ([], [{"path": {"type": "PathPrefix", "value": "/"}}]))
        self.assertEqual([b["name"] for b in others[0]["backendRefs"]], ["rt-landing-page"])
        self.assertFalse(others[0].get("filters"))

    def test_tc32_backends_are_rendered_services(self):
        for name in ("default", "service ports"):
            with self.subTest(name):
                docs = self.docs(name)
                backends = self.backends(docs)
                self.assertTrue(backends)
                for backend in backends:
                    ports = [p["port"] for p in self.named(docs, "Service", backend["name"])["spec"]["ports"]]
                    self.assertIn(backend["port"], ports, backend["name"])
        # Also shows that the values above reached the chart.
        self.assertEqual({b["name"]: b["port"] for b in self.backends(self.docs("service ports"))},
                         {f"rt-{service}": port for service, port in PORTS.items()})

    def test_tc33_route_host_and_names(self):
        for name, host in (("default", "receipt-tracker.lan"), ("route host", "r.example.com"),
                           ("receipt-tracker", "receipt-tracker.lan")):
            with self.subTest(name):
                docs, release = self.docs(name), RENDERS[name][0]
                self.assertEqual(self.names(docs, "HTTPRoute"), [release])
                route = self.named(docs, "HTTPRoute", release)
                self.assertEqual(route["spec"]["hostnames"], [host])
                self.assertEqual((route["apiVersion"], route["metadata"]["namespace"]),
                                 ("gateway.networking.k8s.io/v1", "shop"))
                for backend in self.backends(docs, release):
                    self.assertTrue(backend["name"].startswith(f"{release}-"), backend["name"])

    def test_tc33_extra_hosts_follow_the_host(self):
        route = self.named(self.docs("extra hosts"), "HTTPRoute", "rt")
        self.assertEqual(route["spec"]["hostnames"], ["receipt-tracker.lan", "a.example.com", "b.example.com"])

    def test_tc34_without_route(self):
        def ids(name):
            return sorted((d["kind"], d["metadata"]["name"]) for d in self.docs(name))

        expected = [i for i in ids("default") if i[0] != "HTTPRoute"]
        self.assertTrue(expected)
        for name in ("no route", "no route or gateway"):
            with self.subTest(name):
                self.assertEqual(ids(name), expected)
                self.assertNotIn("Ingress", [kind for kind, _ in ids(name)])

    def test_tc35_missing_gateway_is_refused(self):
        for name in ("gateway null", "gateway empty"):
            with self.subTest(name):
                self.assert_fails(name, "route.parentRefs")

    def monitors(self, docs):
        return [d for d in docs if d["kind"] == "ServiceMonitor"]

    # The cases of the metrics have numbers of their own, given in the comments.

    def test_tc36_no_metrics_objects_when_switched_off(self):  # Metrics TC20
        docs = self.docs("not monitored")
        self.assertEqual(self.monitors(docs), [])
        self.assertEqual([n for n in self.names(docs, "Service") if n.endswith("-metrics")], [])

    def test_tc37_a_monitor_for_each_component_and_dependency(self):  # Metrics TC21
        docs = self.docs("monitored")
        monitors = self.monitors(docs)
        self.assertEqual(sorted(d["metadata"]["name"] for d in monitors), monitor_names())
        self.assertEqual(len(monitor_names()), 10)
        for monitor in monitors:
            self.assertEqual((monitor["apiVersion"], monitor["metadata"]["namespace"]),
                             ("monitoring.coreos.com/v1", "shop"))
        ids = [(d["kind"], d["metadata"].get("namespace", "shop"), d["metadata"]["name"]) for d in docs]
        self.assertEqual(sorted(ids), sorted(set(ids)))

    def test_tc38_monitors_lead_to_the_metrics_port(self):  # Metrics TC22
        root = os.path.join(CHART, "../..")
        with open(os.path.join(root, "src/services/landing-page/nginx.conf")) as file:
            nginx_ports = re.findall(r"^\s*listen (\d+);", file.read(), re.M)
        for name in ("monitored", "monitored again", "monitored ports"):
            docs, release = self.docs(name), RENDERS[name][0]
            for component in COMPONENTS:
                with self.subTest(f"{name}: {component}"):
                    monitor = self.named(docs, "ServiceMonitor", f"{release}-{component}")
                    [endpoint] = monitor["spec"]["endpoints"]
                    self.assertEqual(endpoint["path"], "/metrics")
                    self.assertNotIn("namespaceSelector", monitor["spec"])
                    [service] = labelled(docs, monitor["spec"]["selector"]["matchLabels"])
                    self.assertEqual(service["metadata"]["namespace"], "shop")
                    [port] = [p for p in service["spec"]["ports"] if p["name"] == endpoint["port"]]
                    self.assertEqual(selected(docs, service), [f"{release}-{component}"])
                    container = self.container(docs, f"{release}-{component}", component)
                    [target] = [p["containerPort"] for p in container["ports"] if p.get("name") == port["targetPort"]]
                    self.assertEqual(target, 9090)
                    if component == "landing-page":
                        self.assertIn(str(target), nginx_ports)
                        continue
                    env = {e["name"]: e.get("value") for e in container.get("env") or []}
                    for config in env_from(container, "configMapRef"):
                        env = self.named(docs, "ConfigMap", config)["data"] | env
                    self.assertEqual(env["METRICS_PORT"], str(target))
                    self.assertNotEqual(env["PORT"], env["METRICS_PORT"])

    def test_tc39_releases_do_not_scrape_each_other(self):  # Metrics TC23
        first, second = self.docs("monitored"), self.docs("monitored again")
        for own, other in ((first, second), (second, first)):
            for monitor in self.monitors(own):
                selector = monitor["spec"]["selector"]["matchLabels"]
                self.assertEqual(labelled(other, selector), [], monitor["metadata"]["name"])
                [service] = labelled(own, selector)
                self.assertEqual(selected(other, service), [], monitor["metadata"]["name"])

    def test_tc40_metrics_stay_inside_the_cluster(self):  # Metrics TC24
        for kind in ("LoadBalancer", "NodePort"):
            with self.subTest(kind):
                docs = self.docs(f"monitored {kind}")
                services = [d for d in docs if d["kind"] == "Service"]
                exposed = [s for s in services if s["spec"].get("type") == kind]
                self.assertEqual(sorted(s["metadata"]["name"] for s in exposed),
                                 sorted(f"rt-{c}" for c in COMPONENTS))
                for service in exposed:
                    for port in service["spec"]["ports"]:
                        self.assertFalse({9090, "metrics"} & {port["port"], port["targetPort"]},
                                         service["metadata"]["name"])
                private = [s for s in services if s["metadata"]["name"].endswith("-metrics")]
                self.assertEqual(sorted((s["metadata"]["name"], s["spec"]["type"]) for s in private),
                                 [(f"{name}-metrics", "ClusterIP") for name in monitor_names()])
                for backend in self.backends(docs):
                    self.assertFalse(backend["name"].endswith("-metrics"), backend["name"])
                    self.assertNotEqual(backend["port"], 9090, backend["name"])
        local = os.path.join(CHART, "../local")
        for name in ("nginx/default.conf", "gateway/services.yaml"):
            with open(os.path.join(local, name)) as file:
                self.assertNotRegex(file.read(), r"\b(810[0-5]|8190|9090)\b", name)

    def test_tc41_monitor_settings(self):  # Metrics TC25
        before = {d["metadata"]["name"]: d for d in self.monitors(self.docs("monitored"))}
        after = {d["metadata"]["name"]: d for d in self.monitors(self.docs("monitored settings"))}
        self.assertEqual(sorted(after), monitor_names())
        self.assertEqual(set(before), set(after))
        for name, monitor in after.items():
            with self.subTest(name):
                [old], [new] = (d["spec"]["endpoints"] for d in (before[name], monitor))
                self.assertEqual((old["interval"], old["scrapeTimeout"]), ("30s", "10s"))
                self.assertEqual((new["interval"], new["scrapeTimeout"]), ("1m", "20s"))
                self.assertEqual(monitor["metadata"]["labels"], before[name]["metadata"]["labels"] | {"release": "prom"})
                self.assertEqual(monitor["spec"]["selector"], before[name]["spec"]["selector"])

    def test_tc42_deployments_and_services_are_as_before(self):  # Metrics TC26
        for name, port_of in (("default", {}), ("monitored", {}), ("monitored ports", PORTS)):
            docs = self.docs(name)
            for component in COMPONENTS:
                with self.subTest(f"{name}: {component}"):
                    pod_label = {"app.kubernetes.io/name": f"rt-{component}"}
                    deployment = self.named(docs, "Deployment", f"rt-{component}")
                    # A selector cannot be changed, so an upgrade would fail.
                    self.assertEqual(deployment["spec"]["selector"], {"matchLabels": pod_label})
                    service = self.named(docs, "Service", f"rt-{component}")
                    self.assertEqual(service["metadata"]["labels"], {"app": f"rt-{component}"})
                    self.assertEqual(service["spec"]["selector"], pod_label)
                    [port] = service["spec"]["ports"]
                    self.assertEqual({k: v for k, v in port.items() if v is not None},
                                     {"protocol": "TCP", "port": port_of.get(component, 80), "targetPort": 8080})

    def dependency(self, docs, name):
        """The workload of a dependency, its server container and its metrics container, if any."""
        found = [d for d in docs if d["kind"] in ("Deployment", "StatefulSet")
                 and name in [c["name"] for c in d["spec"]["template"]["spec"]["containers"]]]
        self.assertEqual(len(found), 1, f"workloads of {name}")
        by_name = {c["name"]: c for c in found[0]["spec"]["template"]["spec"]["containers"]}
        return found[0], by_name[name], by_name.get("metrics")

    def env(self, docs, container):
        """The environment variables with a plain value, also those from ConfigMaps."""
        env = {}
        for config in env_from(container, "configMapRef"):
            env |= self.named(docs, "ConfigMap", config)["data"]
        return env | {e["name"]: e["value"] for e in container.get("env") or [] if "value" in e}

    def metrics_addresses(self, docs, name):
        """The (host, port) of every address that the metrics of a dependency are read from or sent to."""
        _, server, exporter = self.dependency(docs, name)
        if name == "rustfs":
            urls = [value for key, value in self.env(docs, server).items()
                    if re.fullmatch(r"RUSTFS_OBS_(\w+_)?ENDPOINT", key) and value]
        elif name == "valkey":
            urls = [self.env(docs, exporter)["REDIS_ADDR"]]
        else:
            urls = ["postgresql://" + self.env(docs, exporter)["DATA_SOURCE_URI"]]
        self.assertTrue(urls, name)
        return [(urlsplit(url).hostname, urlsplit(url).port) for url in urls]

    def assert_exporter(self, docs, name):
        """The metrics container reads its own server, and listens on the port it declares, which is returned."""
        _, server, exporter = self.dependency(docs, name)
        self.assertIsNotNone(exporter, f"metrics container of {name}")
        [declared] = [p["containerPort"] for p in exporter["ports"] if p["name"] == "metrics"]
        ports = {p["name"]: p["containerPort"] for p in server["ports"]}
        [(host, port)] = self.metrics_addresses(docs, name)
        self.assertIn(host, ("localhost", "127.0.0.1"), name)
        if name == "postgresql":
            self.assertEqual(port, ports["postgresql"])
            self.assertIn(f"--web.listen-address=:{declared}", exporter["args"])
        elif name == "valkey":
            self.assertEqual(port, ports["tcp"])
            scripts = [d["data"]["init.sh"] for d in docs if d["kind"] == "ConfigMap" and "init.sh" in d["data"]]
            self.assertEqual([re.findall(r'echo "port (\d+)"', script) for script in scripts], [[str(port)]])
            # The default of the exporter, which nothing here changes.
            self.assertEqual((declared, exporter.get("args")), (9121, None))
            self.assertNotIn("REDIS_EXPORTER_WEB_LISTEN_ADDRESS", self.env(docs, exporter))
            # /scrape would show the keys, which contain the tokens of the users.
            self.assertEqual(self.env(docs, exporter)["REDIS_EXPORTER_DISABLE_SCRAPE_ENDPOINT"], "true")
        else:
            self.assertEqual(exporter["args"], ["--config=env:COLLECTOR_CONFIG"])
            config = yaml.safe_load(self.env(docs, exporter)["COLLECTOR_CONFIG"])
            self.assertEqual(config["receivers"]["otlp"]["protocols"]["http"]["endpoint"], f"{host}:{port}")
            self.assertEqual(config["exporters"]["prometheus"]["endpoint"], f"0.0.0.0:{declared}")
            pipeline = config["service"]["pipelines"]["metrics"]
            self.assertEqual((pipeline["receivers"], pipeline["exporters"]), (["otlp"], ["prometheus"]))
        return declared

    def assert_monitored(self, docs, name, monitor_name):
        """The monitor leads to the metrics container of the dependency, and to nothing else."""
        docs = without_hooks(docs)
        monitor = self.named(docs, "ServiceMonitor", monitor_name)
        self.assertIn(monitor["spec"].get("namespaceSelector"), (None, {"matchNames": ["shop"]}))
        [endpoint] = monitor["spec"]["endpoints"]
        self.assertEqual(endpoint["path"], "/metrics")
        services = labelled(docs, monitor["spec"]["selector"]["matchLabels"])
        self.assertEqual([s["metadata"]["name"] for s in services], [f"{monitor_name}-metrics"])
        self.assertEqual(services[0]["metadata"]["namespace"], "shop")
        [port] = [p for p in services[0]["spec"]["ports"] if p["name"] == endpoint["port"]]
        workload = self.dependency(docs, name)[0]
        self.assertEqual(selected(docs, services[0]), [workload["metadata"]["name"]])
        declared = [(c["name"], p["containerPort"]) for c in containers(workload) for p in c.get("ports") or []
                    if port["targetPort"] in (p.get("name"), p["containerPort"])]
        self.assertEqual(declared, [("metrics", self.assert_exporter(docs, name))])
        numbers = [p["containerPort"] for c in containers(workload) for p in c.get("ports") or []]
        self.assertEqual(sorted(numbers), sorted(set(numbers)), "ports used twice in the pod")

    def test_tc43_monitors_are_on_by_default(self):  # TC43
        docs, explicit = self.docs("default"), self.docs("monitored")
        self.assertEqual(ids(self.monitors(docs)), [("ServiceMonitor", "shop", name) for name in monitor_names()])
        self.assertEqual(ids(docs), ids(explicit))
        self.assertEqual(self.names(docs, "PodMonitor"), [])
        self.assertEqual(ids(docs), sorted(set(ids(docs))))

    def test_tc44_monitors_of_dependencies_lead_to_their_exporter(self):  # TC44
        for name in ("default", "receipt-tracker"):
            for dependency in DEPENDENCIES:
                with self.subTest(f"{name}: {dependency}"):
                    self.assert_monitored(self.docs(name), dependency, f"{RENDERS[name][0]}-{dependency}")

    def test_tc45_switching_monitors_off(self):  # TC45
        on, off = self.docs("default"), self.docs("not monitored")
        for kind in ("ServiceMonitor", "PodMonitor"):
            self.assertEqual(self.names(off, kind), [])
        self.assertEqual([n for n in self.names(off, "Service") if n.endswith("-metrics")], [])
        self.assertTrue(with_image(on, "postgres-exporter"))
        self.assertEqual(with_image(off, "postgres-exporter"), [])
        self.assertIsNone(self.dependency(off, "postgresql")[2])
        # Otherwise RustFS would keep trying to send its metrics to nothing.
        for docs in (on, off):
            self.assert_exporter(docs, "rustfs")
            self.assert_exporter(docs, "valkey")

        def fixed(docs):
            """What Kubernetes refuses to change in an upgrade."""
            return {(d["kind"], d["metadata"]["name"]):
                    [d["spec"].get(key) for key in ("selector", "serviceName", "volumeClaimTemplates")]
                    for d in docs if d["kind"] in ("Deployment", "StatefulSet")}

        self.assertEqual(len(fixed(on)), 10)
        self.assertEqual(fixed(on), fixed(off))
        claims = [[d for d in docs if d["kind"] == "PersistentVolumeClaim"] for docs in (on, off)]
        self.assertTrue(claims[0])
        self.assertEqual(*claims)

    def test_tc46_no_monitor_for_a_disabled_dependency(self):  # TC46
        for name, dependency, exporter in (("no valkey", "valkey", "redis_exporter"),
                                           ("external", "rustfs", "opentelemetry-collector"),
                                           ("external database", "postgresql", "postgres-exporter")):
            with self.subTest(name):
                self.assertTrue(with_image(self.docs("default"), exporter))
                docs = self.docs(name)
                expected = monitor_names(without=(dependency,))
                self.assertEqual(len(expected), 9)
                self.assertEqual(sorted(self.names(docs, "ServiceMonitor")), expected)
                self.assertEqual(sorted(n for n in self.names(docs, "Service") if n.endswith("-metrics")),
                                 [f"{n}-metrics" for n in expected])
                self.assertEqual(with_image(docs, exporter), [])

    def test_tc47_monitors_follow_names_and_ports(self):  # TC47
        for name, valkey, rustfs in (("dependencies renamed", "cache", "store"),
                                     ("my-valkey", "my-valkey", "my-valkey-rustfs"),
                                     ("my-rustfs", "my-rustfs-valkey", "my-rustfs")):
            docs, release = self.docs(name), RENDERS[name][0]
            expected = {"postgresql": f"{release}-postgresql", "valkey": valkey, "rustfs": rustfs}
            for dependency, monitor in expected.items():
                with self.subTest(f"{name}: {dependency}"):
                    self.assert_monitored(docs, dependency, monitor)
            with self.subTest(name):
                self.assertEqual(sorted(self.names(docs, "ServiceMonitor")),
                                 sorted([*monitor_names(release, DEPENDENCIES), *expected.values()]))
        docs = self.docs("dependencies renamed")
        self.assertEqual(self.metrics_addresses(docs, "valkey"), [("localhost", 6380)])

    def test_tc48_monitors_follow_name_overrides(self):  # TC48
        docs = self.docs("dependencies nicknamed")
        for dependency, monitor in (("valkey", "rt-kv"), ("rustfs", "rt-s3")):
            with self.subTest(dependency):
                self.assert_monitored(docs, dependency, monitor)

    def test_tc49_published_dependencies_keep_metrics_inside(self):  # TC49
        for kind in ("NodePort", "LoadBalancer"):
            with self.subTest(kind):
                docs = self.docs(f"dependencies {kind}")
                services = [d for d in docs if d["kind"] == "Service"]
                exposed = [s for s in services if s["spec"].get("type", "ClusterIP") != "ClusterIP"]
                self.assertEqual(sorted((s["metadata"]["name"], s["spec"]["type"]) for s in exposed),
                                 [("rt-rustfs-svc", kind), ("rt-valkey", kind)])
                for service in exposed:
                    for port in service["spec"]["ports"]:
                        self.assertFalse({9090, 9121, 4318, "metrics"} & set(port.values()),
                                         service["metadata"]["name"])
                private = {s["metadata"]["name"]: s["spec"]["type"] for s in services
                           if s["metadata"]["name"].endswith("-metrics")}
                self.assertEqual(private, {f"{name}-metrics": "ClusterIP" for name in monitor_names()})
                self.assertFalse(set(private) & {b["name"] for b in self.backends(docs)})
                self.assertEqual(self.names(docs, "HTTPRoute"), ["rt"])
                self.assertEqual(self.names(docs, "Ingress"), [])

    def test_tc50_exporters_use_only_their_own_pod(self):  # TC50
        for name in ("default", "receipt-tracker"):
            for dependency in DEPENDENCIES:
                with self.subTest(f"{name}: {dependency}"):
                    for host, _ in self.metrics_addresses(self.docs(name), dependency):
                        self.assertIn(host, ("localhost", "127.0.0.1"))

    def test_tc51_credentials_are_only_in_secrets(self):  # TC51
        for name, secrets in (("login", ["p@ss:/?#%"]), ("own keys", ["AKtest", "SKtest"])):
            docs = self.docs(name)
            stored = [value for d in docs if d["kind"] == "Secret" for value in decoded(d).values()]
            others = yaml.safe_dump([d for d in docs if d["kind"] != "Secret"], width=10**6)
            for secret in secrets:
                with self.subTest(f"{name}: {secret}"):
                    self.assertIn(secret, stored)
                    for form in (secret, quote(secret, safe=""), base64.b64encode(secret.encode()).decode()):
                        self.assertNotIn(form, others)

    def test_tc52_postgres_exporter_login(self):  # TC52
        for name, expected in (("login", ("app", "p@ss:/?#%")), ("numeric password", ("postgres", "12345"))):
            with self.subTest(name):
                docs = self.docs(name)
                _, server, exporter = self.dependency(docs, "postgresql")
                [secret] = env_from(server, "secretRef")
                refs = {e["name"]: e["valueFrom"]["secretKeyRef"] for e in exporter["env"] if "valueFrom" in e}
                self.assertEqual({key: (ref["name"], ref["key"]) for key, ref in refs.items()},
                                 {"DATA_SOURCE_USER": (secret, "POSTGRES_USER"),
                                  "DATA_SOURCE_PASS": (secret, "POSTGRES_PASSWORD")})
                self.assertEqual(self.login(docs, secret, "POSTGRES", "USER"), expected)
                self.assertEqual(self.env(docs, exporter),
                                 {"DATA_SOURCE_URI": "127.0.0.1:5432/postgres?sslmode=disable"})

    def test_tc53_valkey_exporter_password(self):  # TC53
        docs = self.docs("cache login")
        exporter = self.dependency(docs, "valkey")[2]
        [ref] = [e["valueFrom"]["secretKeyRef"] for e in exporter["env"] if e["name"] == "REDIS_PASSWORD"]
        self.assertEqual((ref["name"], ref["key"]), ("my-users", "default"))
        self.assertNotIn("my-users", self.names(docs, "Secret"))
        self.assert_monitored(docs, "valkey", "rt-valkey")

    def test_tc54_rustfs_is_otherwise_unchanged(self):  # TC54
        keys = []
        for name in ("default", "not monitored"):
            with self.subTest(name):
                docs = self.docs(name)
                server = self.dependency(docs, "rustfs")[1]
                env = self.env(docs, server)
                # RustFS 1.1.0 was run with these values: it still logs to the pod's output, because
                # USE_STDOUT is only about a copy of logs that are sent elsewhere.
                expected = {"RUSTFS_OBS_LOG_DIRECTORY": "", "RUSTFS_OBS_LOG_ENDPOINT": "",
                            "RUSTFS_OBS_USE_STDOUT": "false", "RUSTFS_CONSOLE_ENABLE": "false"} | {
                    f"RUSTFS_OBS_{kind}_EXPORT_ENABLED": "false" for kind in ("TRACES", "LOGS", "PROFILING")}
                self.assertEqual({key: env.get(key) for key in expected}, expected)
                self.assertEqual(env_from(server, "secretRef"), [GENERATED])
                keys.append(sorted(decoded(self.named(docs, "Secret", GENERATED))))
        self.assertEqual(keys, [["RUSTFS_ACCESS_KEY", "RUSTFS_SECRET_KEY"]] * 2)

    def test_tc55_distributed_rustfs(self):  # TC55
        docs = self.docs("distributed")
        self.assertEqual(self.dependency(docs, "rustfs")[0]["kind"], "StatefulSet")
        self.assert_monitored(docs, "rustfs", "rt-rustfs")

    def test_tc56_exporters_can_be_removed_one_by_one(self):  # TC56
        for name, dependency in (("no cache exporter", "valkey"), ("no collector", "rustfs")):
            with self.subTest(name):
                docs = self.docs(name)
                removed = {("ServiceMonitor", "shop", f"rt-{dependency}"),
                           ("Service", "shop", f"rt-{dependency}-metrics")}
                before = set(ids(self.docs("default")))
                self.assertLessEqual(removed, before)
                self.assertEqual(set(ids(docs)), before - removed)
                _, server, exporter = self.dependency(docs, dependency)
                self.assertIsNone(exporter)
                self.assertFalse(self.env(docs, server).get("RUSTFS_OBS_METRIC_ENDPOINT"))

    def dashboards(self, docs):
        """The ConfigMaps of the dashboards, by file name."""
        found = [d for d in docs if d["kind"] == "ConfigMap" and any(k.endswith(".json") for k in d.get("data") or {})]
        for doc in found:
            self.assertEqual(len(doc["data"]), 1, doc["metadata"]["name"])
        by_file = {next(iter(d["data"])): d for d in found}
        self.assertEqual(len(by_file), len(found), "file names used twice")
        return by_file

    def parsed_dashboards(self):
        parsed = [json.loads(text) for text in dashboard_files().values()]
        self.assertTrue(parsed)
        return parsed

    def test_tc57_dashboards_are_on_by_default(self):  # TC57
        files = dashboard_files()
        self.assertTrue(files)
        for name in ("default", "receipt-tracker"):
            with self.subTest(name):
                found = self.dashboards(self.docs(name))
                self.assertEqual(sorted(found), sorted(files))
                for file, doc in found.items():
                    metadata = doc["metadata"]
                    self.assertRegex(file, r"^receipt-tracker-.+\.json$")
                    self.assertEqual(metadata["namespace"], "shop")
                    self.assertTrue(metadata["name"].startswith(RENDERS[name][0] + "-"), metadata["name"])
                    self.assertEqual(metadata["labels"]["grafana_dashboard"], "1")
                    self.assertEqual(json.loads(doc["data"][file]), json.loads(files[file]))

    def test_tc58_switching_dashboards_off(self):  # TC58
        docs = self.docs("default")
        removed = ids(self.dashboards(docs).values())
        self.assertTrue(removed)
        self.assertEqual(ids(self.docs("no dashboards")), [i for i in ids(docs) if i not in removed])

    def test_tc59_dashboards_do_not_need_the_monitors(self):  # TC59
        self.assertEqual(self.dashboards(self.docs("not monitored")), self.dashboards(self.docs("default")))

    def test_tc60_dashboard_labels_and_annotations(self):  # TC60
        docs, before = self.docs("dashboard settings"), self.dashboards(self.docs("default"))
        after = self.dashboards(docs)
        self.assertTrue(after)
        self.assertEqual({f: d["data"] for f, d in after.items()}, {f: d["data"] for f, d in before.items()})
        for file, doc in after.items():
            with self.subTest(file):
                labels = before[file]["metadata"]["labels"] | {"team": "ops", "grafana_dashboard": "2"}
                self.assertEqual(doc["metadata"]["labels"], labels)
                self.assertEqual(doc["metadata"]["annotations"], {"grafana_folder": "Receipts"})
                self.assertNotIn("annotations", before[file]["metadata"])
        others = yaml.safe_dump([d for d in docs if d not in after.values()])
        self.assertNotRegex(others, r"team: ops|grafana_dashboard|grafana_folder")

    def test_tc61_no_rustfs_dashboard_without_rustfs(self):  # TC61
        expected = set(dashboard_files()) - {"receipt-tracker-rustfs.json"}
        self.assertEqual(len(expected), len(dashboard_files()) - 1)
        self.assertEqual(set(self.dashboards(self.docs("external"))), expected)

    def test_tc62_dashboards_can_be_loaded_together(self):  # TC62
        dashboards = self.parsed_dashboards()
        for key in ("uid", "title"):
            values = [d[key] for d in dashboards]
            self.assertTrue(all(values), key)
            self.assertEqual(sorted(values), sorted(set(values)), key)
        for dashboard in dashboards:
            with self.subTest(dashboard["uid"]):
                self.assertLessEqual(len(dashboard["uid"]), 40)
                self.assertIsNone(dashboard.get("id"))
                numbers = [p["id"] for p in panels(dashboard)]
                self.assertEqual(sorted(numbers), sorted(set(numbers)))
                self.assertNotRegex(json.dumps(dashboard), r"__inputs|\$\{DS_")

    def test_tc63_queries_follow_the_variables(self):  # TC63
        for dashboard in self.parsed_dashboards():
            defined = {v["name"]: v for v in variables(dashboard)}
            with self.subTest(dashboard["uid"]):
                self.assertLessEqual({"datasource", "namespace", "release"}, set(defined))
                self.assertEqual((defined["datasource"]["type"], defined["datasource"]["query"]),
                                 ("datasource", "prometheus"))
                users = [p for p in panels(dashboard) if p["type"] != "row"]
                users += [t for p in panels(dashboard) for t in p.get("targets", [])]
                users += [v for v in defined.values() if v["type"] == "query"]
                users += [a for a in dashboard.get("annotations", {}).get("list", []) if not a.get("builtIn")]
                self.assertEqual([u for u in users if u.get("datasource") != SOURCE], [])
                used = {a or b for a, b in re.findall(r"\$(?:([a-zA-Z_]\w*)|\{([a-zA-Z_]\w*))", json.dumps(dashboard))}
                self.assertLessEqual(used, set(defined) | GRAFANA_VARIABLES)
            for name, variable in defined.items():
                if variable["type"] != "query" or name == "namespace":
                    continue
                with self.subTest(f"{dashboard['uid']}: ${name}"):
                    query = variable["query"]["query"]
                    _, selectors, _ = split(query)
                    self.assertTrue(selectors, query)
                    for metric, matchers in selectors:
                        self.assertIn(("namespace", "=", "$namespace"), matchers, metric)
                        if name == "component":
                            jobs = [value for key, op, value in matchers if key == "job" and op in ("=", "=~")]
                            self.assertEqual([v.startswith("$release-") for v in jobs], [True], jobs)
                    # The names of these two can be overridden, so they are found by a metric only they have.
                    if name in ("valkey", "rustfs"):
                        metric = {"valkey": "redis_up", "rustfs": "rustfs_process_uptime_seconds"}[name]
                        self.assertRegex(query, r"^label_values\(%s\{[^{}]*\}, *job\)$" % metric)
            self.assertTrue(panel_queries(dashboard))
            for title, _, query in panel_queries(dashboard):
                with self.subTest(f"{dashboard['uid']}: {title}"):
                    text, selectors, _ = split(query)
                    self.assertTrue(selectors)
                    for metric, matchers in selectors:
                        self.assertIn(("namespace", "=", "$namespace"), matchers, metric)
                        jobs = [(op, value) for key, op, value in matchers if key == "job"]
                        self.assertEqual(len(jobs), 1, metric)
                        [(op, value)] = jobs
                        self.assertRegex(op + value, r"^=~?\$(release-.+|component|valkey|rustfs)$", metric)
                        if defined.get(value[1:], {}).get("multi"):
                            self.assertEqual(op, "=~", metric)
                    # A metric without a selector has no filter at all.
                    rest = re.sub(r"\b(%s)\s*\([^()]*\)|\[[^]]*\]|[\w:]*\{\}" % "|".join(MODIFIERS), " ", text)
                    names = set(re.findall(r"(?<![\w:$.])[a-zA-Z_:][\w:]*\b(?!\s*\()", rest))
                    self.assertLessEqual(names, {"and", "or", "unless", "bool", "offset"})

    def test_tc64_job_matchers_find_the_monitors(self):  # TC64
        docs = self.docs("default")
        jobs = set()
        for monitor in self.monitors(docs):
            [service] = labelled(docs, monitor["spec"]["selector"]["matchLabels"])
            jobs.add(service["metadata"]["labels"][monitor["spec"]["jobLabel"]])
        self.assertEqual(sorted(jobs), monitor_names())
        patterns = {value if op == "=~" else re.escape(value).replace(r"\$", "$").replace(r"\-", "-")
                    for dashboard in self.parsed_dashboards()
                    for query in [q for *_, q in panel_queries(dashboard)] + variable_queries(dashboard)
                    for _, matchers in split(query)[1]
                    for key, op, value in matchers if key == "job" and "$release" in value}
        covered = set()
        for pattern in patterns:
            with self.subTest(pattern):
                # Each name in $release-(a|b) has to match, or one with a typo would go unnoticed.
                for name in re.sub(r"^\$release-\(?|\)$", "", pattern).split("|"):
                    self.assertTrue([job for job in jobs if re.fullmatch(f"rt-{name}", job)], name)
                pattern = pattern.replace("$release", "rt")
                found = {job for job in jobs if re.fullmatch(pattern, job)}
                covered |= found
                self.assertEqual([j for j in monitor_names("rt-2") if re.fullmatch(pattern, j)], [])
        self.assertEqual(sorted(covered), monitor_names(without=("valkey", "rustfs")))

    def test_tc65_metrics_exist(self):  # TC65
        defined = defined_metrics()
        histograms = {name for name, kind in defined.items() if kind == "histogram"} | EXPORTED_HISTOGRAMS
        known = {"up"} | RUNTIME | EXPORTED | (set(defined) - histograms)
        known |= {name + end for name in histograms for end in ("_bucket", "_sum", "_count")}
        for dashboard in self.parsed_dashboards():
            queries = [q for *_, q in panel_queries(dashboard)] + variable_queries(dashboard)
            used = {metric for query in queries for metric, _ in split(query)[1]}
            with self.subTest(dashboard["uid"]):
                self.assertTrue(used)
                self.assertEqual(sorted(used - known), [])

    def test_tc66_aggregations(self):  # TC66
        for dashboard in self.parsed_dashboards():
            for title, legend, query in panel_queries(dashboard):
                with self.subTest(f"{dashboard['uid']}: {title}: {legend}"):
                    text, _, strings = split(query)
                    for match in re.finditer(r"([\w:]+)\{\}", text):
                        if match[1] in SHARED_GAUGES:
                            self.assertEqual(aggregation(text, match.start()), "max", match[1])
                    for label in re.findall(r"\{\{\s*(\w+)\s*\}\}", legend):
                        self.assertTrue(survives(label, text, strings), f"{label} in {query}")
                    pending = [text]
                    while pending:
                        for name, _, _, arguments in calls(pending.pop()):
                            pending.append(arguments)
                            if name == "histogram_quantile":
                                self.assertIn("_bucket{}", arguments)
                                self.assertTrue(survives("le", arguments, strings), query)

    def service_key_refs(self, docs):
        """Where each container that has a SERVICE_KEY takes it from."""
        return {c["name"]: e["valueFrom"]["secretKeyRef"] for d in docs if d["kind"] in ("Deployment", "StatefulSet")
                for c in containers(d) for e in c.get("env") or [] if e["name"] == "SERVICE_KEY"}

    def test_tc67_service_key_is_generated(self):  # TC67, TC110
        keys, users = [], ("authorization-server", "user-manager")
        for name in ("default", "again", "receipt-tracker"):
            with self.subTest(name):
                docs = self.docs(name)
                key, other = (decoded(self.named(docs, "Secret", user))["SERVICE_KEY"] for user in users)
                self.assertEqual(key, other)
                self.assertRegex(key, r"^[A-Za-z0-9]{40,}$")
                self.assertEqual(self.service_key_refs(docs),
                                 {user: {"name": user, "key": "SERVICE_KEY"} for user in users})
                others = [d for d in docs if d["kind"] != "Secret" or d["metadata"]["name"] not in users]
                text = yaml.safe_dump(others, width=10**6)
                for form in (key, base64.b64encode(key.encode()).decode()):
                    self.assertNotIn(form, text)
                keys.append(key)
        self.assertEqual(len(set(keys)), 3)

    def test_tc68_service_key_from_an_existing_secret(self):  # TC68
        for name, key in (("own service key", "key"), ("own service key, default name", "SERVICE_KEY")):
            with self.subTest(name):
                docs = self.docs(name)
                self.assertFalse({"my-key", "rt-service-key"} & set(self.names(docs, "Secret")))
                self.assertEqual(self.service_key_refs(docs), dict.fromkeys(
                    ("authorization-server", "user-manager"), {"name": "my-key", "key": key}))

    def test_tc69_service_key_is_nowhere_else(self):  # TC69
        for name in ("default", "own service key"):
            docs = self.docs(name)
            for component in COMPONENTS:
                with self.subTest(f"{name}: {component}"):
                    container = self.container(docs, f"rt-{component}", component)
                    self.assertNotIn("SERVICE_KEY", self.env(docs, container))
                    self.assertNotIn("rt-service-key", env_from(container, "secretRef"))

    def test_tc70_trusted_proxies(self):  # TC70
        for name, expected in (("default", "1"), ("no proxies", "0"), ("two proxies", "2")):
            docs = self.docs(name)
            for component in COMPONENTS:
                with self.subTest(f"{name}: {component}"):
                    found = self.env(docs, self.container(docs, f"rt-{component}", component)).get("TRUSTED_PROXIES")
                    self.assertEqual(found, expected if component in ("authorization-server", "user-manager") else None)

    def test_tc71_system_settings_are_the_same_everywhere(self):  # TC71
        def config(name):
            return yaml.safe_load(self.named(self.docs(name), "ConfigMap", "rt-config-store-config")["data"]["config.yaml"])

        with open(os.path.join(CHART, "../../config.yaml")) as file:
            self.assertEqual(config("default"), yaml.safe_load(file))
        for name, key, expected in (("quota", "storage_quota_mib", 2000000), ("no quota", "storage_quota_mib", 0),
                                    ("many accounts", "max_accounts", 2000000), ("no accounts", "max_accounts", 0)):
            with self.subTest(name):
                self.assertIs(type(config(name)[key]), int)
                self.assertEqual(config(name)[key], expected)

    def test_tc72_local_nginx_passes_the_client_address(self):  # TC72
        with open(os.path.join(CHART, "../local/nginx/default.conf")) as file:
            text = re.sub(r"#.*", "", file.read())
        before_locations = text[:text.index("location")]
        self.assertIn("proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;", before_locations)
        # nginx drops the inherited headers in a location that sets one itself.
        self.assertEqual(text.count("proxy_set_header"), 1)

    def test_tc73_services_know_the_gateway(self):  # TC73
        docs = self.docs("default")
        for service in ROUTED:
            self.assertEqual(self.env(docs, self.container(docs, f"rt-{service}", service))["GATEWAY_URL"],
                             "http://rt-gateway.shop.svc.cluster.local:80", service)

    def test_tc74_upgrades_keep_passwords_and_keys(self):  # TC74
        for name, expected in (("upgrade", "postgres"), ("upgrade with a password", "chosen"),
                               ("volume and password", "chosen")):
            with self.subTest(name):
                docs = self.docs(name)
                self.assertEqual(self.login(docs, "rt-postgresql", "POSTGRES", "USER"), ("postgres", expected))
                for service in SERVICES:
                    self.assertEqual(self.login(docs, service), ("postgres", expected), service)
        docs = self.docs("upgrade")
        self.assertEqual(decoded(self.named(docs, "Secret", "authorization-server"))["HASHING_KEY"], "123")
        for name in ("authorization-server", "user-manager"):
            self.assertEqual(decoded(self.named(docs, "Secret", name))["SERVICE_KEY"], "kept-service-key", name)
        for name in ("first install", "volume not used"):
            with self.subTest(name):
                self.assertRegex(self.login(self.docs(name), "rt-postgresql", "POSTGRES", "USER")[1], r"^\w{40}$")

    def test_tc75_lost_postgres_password(self):  # TC75
        self.assert_fails("volume without password", "postgresql.auth.password")
        secret = self.named(self.docs("default"), "Secret", "rt-postgresql")
        self.assertEqual(secret["metadata"]["annotations"]["helm.sh/resource-policy"], "keep")

    def test_tc76_external_database_needs_a_password(self):  # TC76
        self.assert_fails("external database without password", "postgresql.auth.password")
        docs = self.docs("external database with secrets")
        self.assertEqual([name for name in self.names(docs, "Secret") if name.endswith("-postgresql")], [])

    def test_tc77_signing_key_from_an_existing_secret(self):  # TC77
        docs = self.docs("own signing key")
        self.assertNotIn("my-signing", self.names(docs, "Secret"))
        self.assertEqual(set(decoded(self.named(docs, "Secret", "authorization-server"))), {"SERVICE_KEY"})
        server = self.container(docs, "rt-authorization-server", "authorization-server")
        self.assertEqual(env_from(server, "secretRef"), [])
        self.assertEqual([e["valueFrom"] for e in server["env"] if e["name"] == "HASHING_KEY"],
                         [{"secretKeyRef": {"name": "my-signing", "key": "key"}}])
        self.assert_fails("no signing key", "authorization_server.hashingKey")

    def test_tc78_file_vault_timeout(self):  # TC78
        for name, expected in (("default", {"request": "180s"}), ("file timeout", {"request": "10m"}),
                               ("no file timeout", None)):
            with self.subTest(name):
                timeouts = {rule["backendRefs"][0]["name"]: rule["timeouts"]
                            for rule in self.named(self.docs(name), "HTTPRoute", "rt")["spec"]["rules"]
                            if "timeouts" in rule}
                self.assertEqual(timeouts, {"rt-file-vault": expected} if expected else {})

    def test_tc79_https_redirect(self):  # TC79
        docs = self.docs("redirect")
        gateway = {"name": "lan", "namespace": "envoy-gateway-system"}
        self.assertEqual(self.named(docs, "HTTPRoute", "rt")["spec"]["parentRefs"], [gateway | {"sectionName": "https"}])
        self.assertEqual(self.named(docs, "HTTPRoute", "rt-https-redirect")["spec"], {
            "parentRefs": [gateway | {"sectionName": "http"}], "hostnames": ["r.example.com"],
            "rules": [{"filters": [{"type": "RequestRedirect",
                                    "requestRedirect": {"scheme": "https", "statusCode": 301}}]}]})
        self.assertEqual(self.names(self.docs("redirect without route"), "HTTPRoute"), [])
        for name, path in (("redirect without gateway", "route.httpsRedirect.parentRefs"),
                           ("redirect without listener", "route.httpsRedirect.parentRefs"),
                           ("redirect but app on all listeners", "route.parentRefs"),
                           ("redirect to itself", "route.httpsRedirect.parentRefs")):
            with self.subTest(name):
                self.assert_fails(name, path)

    def test_tc100_redirect_covers_extra_hosts(self):  # TC100
        docs = self.docs("redirect extra hosts")
        for name in ("rt", "rt-https-redirect"):
            with self.subTest(name):
                self.assertEqual(self.named(docs, "HTTPRoute", name)["spec"]["hostnames"],
                                 ["receipt-tracker.lan", "a.example.com"])

    def test_tc80_notes(self):  # TC80
        default, safe, old, no_route = pool.map(lambda values: notes(*values), (
            [], HTTPS + ["trusted_proxies=2", "max_accounts=0", "route.extraHosts={a.example.com}"],
            [LOGIN[1] + "postgres"], ["route.enabled=false"]))
        self.assertRegex(default, r"trusted_proxies: 1\n(.*\n)*.*max_accounts: 20\n")
        self.assertRegex(safe, r"trusted_proxies: 2\n(.*\n)*.*max_accounts: 0\n")
        self.assertEqual(re.findall(r"https://(\S+)", default), ["receipt-tracker.lan"])
        self.assertEqual(re.findall(r"https://(\S+)", safe), ["receipt-tracker.lan", "a.example.com"])
        self.assertNotIn("https://", no_route)
        self.assertIn('"lan" in route.parentRefs has no sectionName', default)
        for text in (safe, no_route):
            self.assertNotIn("WARNING", text)
        self.assertEqual(default.count("WARNING"), 1)
        self.assertIn("password of Postgres", old)

    def database_logins(self, docs):
        """The username and the source of the password of each container that has them in env."""
        found = {}
        for container in (c for d in docs if d["kind"] in ("Deployment", "StatefulSet") for c in containers(d)):
            env = {e["name"]: e for e in container.get("env") or []}
            self.assertEqual(len(env), len(container.get("env") or []), f"variables set twice in {container['name']}")
            for user, password in (("POSTGRES_USER", "POSTGRES_PASSWORD"), ("DATA_SOURCE_USER", "DATA_SOURCE_PASS"),
                                   ("DATABASE_USERNAME", "DATABASE_PASSWORD")):
                if user in env or password in env:
                    found[container["name"]] = (env.get(user, {}).get("value"), env.get(password, {}).get("valueFrom"))
        return found

    def assert_shared_login(self, docs, names, secret="my-pg", key="password", user="app"):
        """Exactly these containers have the login. A reference with "optional" is not equal either."""
        self.assertEqual(self.database_logins(docs),
                         dict.fromkeys(names, (user, {"secretKeyRef": {"name": secret, "key": key}})))

    def test_tc101_one_secret_for_every_database_login(self):  # TC101
        everyone = ("postgresql", "metrics", *SERVICES)
        for name, expected in (("shared", {}), ("shared key", {"key": "pw"}),
                               ("shared numeric username", {"user": "12345"})):
            with self.subTest(name):
                self.assert_shared_login(self.docs(name), everyone, **expected)

    def test_tc102_shared_secret_replaces_the_generated_ones(self):  # TC102
        docs, before = self.docs("shared"), ids(self.docs("default"))
        removed = {"rt-postgresql", "file-vault", "receipt-manager", "config-store"}
        gone = [("Secret", "shop", name) for name in removed]
        self.assertLessEqual(set(gone), set(before))
        self.assertEqual(ids(docs), [i for i in before if i not in gone])
        self.assertFalse(DATABASE_KEYS & set(decoded(self.named(docs, "Secret", "user-manager"))))
        used = set()
        for container in (c for d in docs if d["kind"] in ("Deployment", "StatefulSet") for c in containers(d)):
            used |= set(env_from(container, "secretRef"))
            used |= {e["valueFrom"]["secretKeyRef"]["name"] for e in container.get("env") or []
                     if "secretKeyRef" in e.get("valueFrom", {})}
        self.assertIn("my-pg", used)
        self.assertEqual(used & removed, set())

    def test_tc103_own_secret_of_a_service_wins(self):  # TC103
        for changed in SERVICES:
            with self.subTest(changed):
                docs = self.docs(f"shared, {changed} secret")
                # env would override envFrom, so the changed service must have no login there.
                self.assert_shared_login(docs, ("postgresql", "metrics", *(s for s in SERVICES if s != changed)))
                for service in SERVICES:
                    self.assertEqual(env_from(self.container(docs, f"rt-{service}", service), "secretRef"),
                                     ["my-db"] if service == changed else [], service)

    def test_tc104_contradicting_login_is_refused(self):  # TC104
        for end in ("", ", external database"):
            with self.subTest(end):
                self.assert_fails("shared and password" + end, "postgresql.auth.password")
                self.assert_fails("shared and password" + end, "existingSecretName")
                self.assert_fails("shared without key" + end, "postgresql.auth.existingSecretPasswordKey")
        self.docs("no key")

    def test_tc105_shared_secret_for_an_external_database(self):  # TC105
        docs = self.docs("shared external database")
        self.assertEqual(with_image(docs, "/postgres:"), [])
        self.assertEqual([i for i in ids(docs) if i[0] in ("StatefulSet", "Service", "Secret")
                          and "postgresql" in i[2]], [])
        self.assert_shared_login(docs, SERVICES)

    def test_tc106_shared_secret_in_a_cluster_with_data(self):  # TC106
        for name in ("shared, volume", "shared, upgrade"):
            with self.subTest(name):
                docs = self.docs(name)
                self.assert_shared_login(docs, ("postgresql", *SERVICES))
                self.assertEqual([d["metadata"]["name"] for d in docs if d["kind"] == "Secret"
                                  and {"POSTGRES_PASSWORD", "DATABASE_PASSWORD"} & set(decoded(d))], [])
        # Without the shared Secret, the old release does get the warning.
        old, shared, no_cluster = pool.map(lambda a: notes(*a[0], state=a[1]),
                                           (([], "old"), (SHARED, "old"), (SHARED, None)))
        self.assertIn("password of Postgres", old)
        for text in (shared, no_cluster):
            self.assertIn("trusted_proxies", text)
            self.assertNotIn("password of Postgres", text)

    def test_tc107_readme_example_renders_the_same_each_time(self):  # TC107
        values = readme_example()
        first, second = pool.map(helm_with, (values, values))
        self.assertEqual((first.returncode, second.returncode), (0, 0), first.stderr + second.stderr)
        self.assertEqual(first.stdout, second.stdout)
        docs = [doc for doc in yaml.safe_load_all(first.stdout) if doc]
        self.assertEqual(self.names(docs, "Secret"), [])
        self.assertIn("receipt-tracker.eu", self.named(docs, "HTTPRoute", "receipt-tracker")["spec"]["hostnames"])
        auth, service_key = values["postgresql"]["auth"], values["service_key"]
        signing, storage = values["authorization_server"]["hashingKey"], values["rustfs"]["secret"]["existingSecret"]
        self.assert_shared_login(docs, ("postgresql", "metrics", *SERVICES), auth["existingSecretName"],
                                 auth["existingSecretPasswordKey"], "postgres")
        self.assertEqual(self.service_key_refs(docs), dict.fromkeys(
            ("authorization-server", "user-manager"),
            {"name": service_key["existingSecretName"], "key": service_key["existingSecretKey"]}))
        server = self.container(docs, "receipt-tracker-authorization-server", "authorization-server")
        self.assertEqual([e["valueFrom"] for e in server["env"] if e["name"] == "HASHING_KEY"],
                         [{"secretKeyRef": {"name": signing["existingSecretName"], "key": signing["secretKey"]}}])
        rustfs = self.container(docs, "receipt-tracker-rustfs", "rustfs")
        self.assertEqual(env_from(rustfs, "secretRef"), [storage])
        for name in ("file-vault", "create-bucket"):
            self.assert_storage_env(self.container(docs, "receipt-tracker-file-vault", name), storage,
                                    "RUSTFS_ACCESS_KEY", "RUSTFS_SECRET_KEY")

    def secret_keys(self, name):
        """The keys of every rendered Secret, by its name. None may be empty."""
        found = {d["metadata"]["name"]: set(decoded(d)) for d in self.docs(name) if d["kind"] == "Secret"}
        self.assertEqual([secret for secret, keys in found.items() if not keys], [], name)
        return found

    def secret_refs(self, docs):
        """(workload, Secret, key) of every reference in a container. The key is None for a whole Secret."""
        for doc in docs:
            if doc["kind"] in ("Pod", "Deployment", "StatefulSet", "DaemonSet", "Job"):
                for container in containers(doc):
                    for secret in env_from(container, "secretRef"):
                        yield doc["metadata"]["name"], secret, None
                    for variable in container.get("env") or []:
                        ref = (variable.get("valueFrom") or {}).get("secretKeyRef")
                        if ref:
                            yield doc["metadata"]["name"], ref["name"], ref["key"]

    def test_tc108_one_secret_for_each_application(self):  # TC108
        for name in ("default", "receipt-tracker"):
            with self.subTest(name):
                release = RENDERS[name][0]
                self.assertEqual(self.secret_keys(name), dict.fromkeys(SERVICES, DATABASE_KEYS) | {
                    "authorization-server": {"HASHING_KEY", "SERVICE_KEY"},
                    "user-manager": DATABASE_KEYS | {"SERVICE_KEY"},
                    f"{release}-postgresql": {"POSTGRES_USER", "POSTGRES_PASSWORD"},
                    "receipt-tracker-rustfs": {"RUSTFS_ACCESS_KEY", "RUSTFS_SECRET_KEY"}})
                old = {f"{release}-service-key", "file-vault-object-storage", "receipt-tracker-rustfs-credentials",
                       *(f"{service}-postgresql" for service in SERVICES)}
                self.assertEqual(old & {secret for _, secret, _ in self.secret_refs(self.docs(name))}, set())

    def test_tc109_references_and_secrets_match(self):  # TC109
        for name in ("default", "login", "external", "external database login", "own service key", "own signing key",
                     "shared", *(f"{service} secret" for service in SERVICES)):
            with self.subTest(name):
                rendered, refs = self.secret_keys(name), list(self.secret_refs(self.docs(name)))
                own = {value.split("=")[1] for value in RENDERS[name][1] if "existingSecretName=" in value}
                self.assertEqual([ref for ref in refs if ref[1] not in own and (
                    ref[1] not in rendered or ref[2] and ref[2] not in rendered[ref[1]])], [])
                self.assertEqual(set(rendered) - {secret for _, secret, _ in refs}, set(), "unused")
                for component in COMPONENTS:
                    allowed = own | {component} | ({GENERATED} if component == "file-vault" else set())
                    self.assertLessEqual({s for user, s, _ in refs if user == f"rt-{component}"}, allowed, component)

    def test_tc111_secrets_hold_only_what_is_generated(self):  # TC111
        service_key, login = {"SERVICE_KEY"}, DATABASE_KEYS
        for name, expected in (
                ("user-manager secret", {"user-manager": service_key}),
                ("own service key", {"authorization-server": {"HASHING_KEY"}, "user-manager": login}),
                ("own signing key", {"authorization-server": service_key}),
                ("own login and service key", {"authorization-server": {"HASHING_KEY"}, "user-manager": None}),
                ("own signing and service key", {"authorization-server": None, "user-manager": login}),
                *((name, {"user-manager": service_key, "file-vault": None, "receipt-manager": None,
                          "config-store": None})
                  for name in ("shared", "shared external database", "external database with secrets"))):
            with self.subTest(name):
                found = self.secret_keys(name)
                self.assertEqual({secret: found.get(secret) for secret in expected}, expected)
        docs = self.docs("user-manager secret")
        self.assertEqual(env_from(self.container(docs, "rt-user-manager", "user-manager"), "secretRef"), ["my-db"])
        self.assertEqual(self.service_key_refs(docs)["user-manager"], {"name": "user-manager", "key": "SERVICE_KEY"})

    def test_tc112_external_storage_login_is_in_the_secret_of_file_vault(self):  # TC112
        for name, expected in (("external", DATABASE_KEYS | STORAGE_KEYS), ("external and shared", STORAGE_KEYS),
                               ("external and own login", STORAGE_KEYS), ("external secret", DATABASE_KEYS)):
            with self.subTest(name):
                self.assertEqual(self.secret_keys(name)["file-vault"], expected)
                if STORAGE_KEYS <= expected:
                    self.assert_storage_env(self.container(self.docs(name), "rt-file-vault", "file-vault"),
                                            "file-vault", "MINIO_ACCESS_KEY", "MINIO_SECRET_KEY")

    def test_tc113_own_secret_with_a_name_of_the_chart(self):  # TC113
        for name, setting in (("authorization-server", SIGNING + "existingSecretName"),
                              ("user-manager", "user_manager.database.credentials.existingSecretName")):
            with self.subTest(name):
                self.assert_fails(f"same name, {name}", setting)
                docs = self.docs(f"same name, {name}, own service key")
                self.assertNotIn(name, self.names(docs, "Secret"))
                self.assertIn((f"rt-{name}", name), [ref[:2] for ref in self.secret_refs(docs)])
        self.assert_fails("same name, RustFS", "rustfs.secret.existingSecret")
        for name in ("Postgres", "generated RustFS"):
            self.assert_fails(f"same name, {name}", "service_key.existingSecretName")

    def test_tc114_upgrades_keep_what_is_in_old_and_new_secrets(self):  # TC114
        # The signing key, the service key, the database password and the start of the RustFS keys.
        for name, signing, service_key, password, storage in (
                ("old-names", "123", "kept-service-key", "postgres", "old"),
                ("new-names", "456", "new-service-key", "new-password", "new"),
                ("both-names", "456", "new-service-key", "new-password", "new"),
                ("only-user-manager", None, "key-of-user-manager", "postgres", None),
                ("only-authorization-server", None, "key-of-authorization-server", "postgres", None)):
            with self.subTest(name):
                docs = self.docs(name)
                server, users, rustfs = (self.named(docs, "Secret", secret) for secret in (
                    "authorization-server", "user-manager", GENERATED))
                self.assertEqual([decoded(d)["SERVICE_KEY"] for d in (server, users)], [service_key] * 2)
                self.assertEqual(self.login(docs, "rt-postgresql", "POSTGRES", "USER"), ("postgres", password))
                for service in SERVICES:
                    self.assertEqual(self.login(docs, service), ("postgres", password), service)
                self.assertEqual(rustfs["metadata"]["annotations"]["helm.sh/resource-policy"], "keep")
                if signing:
                    self.assertEqual(decoded(server)["HASHING_KEY"], signing)
                    self.assertEqual(decoded(rustfs), {"RUSTFS_ACCESS_KEY": f"{storage}-access",
                                                       "RUSTFS_SECRET_KEY": f"{storage}-secret"})


if __name__ == "__main__":
    unittest.main(verbosity=2)
