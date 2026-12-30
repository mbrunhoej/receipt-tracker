"""Render tests for the Helm chart. Run them with render.sh. The TC numbers are the case IDs."""
import base64
import os
import re
import subprocess
import unittest
from concurrent.futures import ThreadPoolExecutor

import yaml

CHART, HELM = os.environ["CHART"], os.environ.get("HELM", "helm")
STORAGE = "file_vault.object_storage."
CREDENTIALS = STORAGE + "credentials."
GENERATED = "receipt-tracker-rustfs-credentials"
EXT = ["rustfs.enabled=false", STORAGE + "address=s3.example.com:9443"]
KEYS = [CREDENTIALS + "access_key=AKtest", CREDENTIALS + "secret_key=SKtest"]
EXT_OK = EXT + KEYS
SERVICES = ("file-vault", "user-manager", "receipt-manager", "config-store")
NO_POSTGRES = "postgresql.enabled=false"
LOGIN = ["postgresql.auth.username=app", "postgresql.auth.password="]
ROUTED = ("authorization-server", *SERVICES)
PORTS = {service: 8001 + i for i, service in enumerate((*ROUTED, "landing-page"))}
COMPONENTS = ("gateway", *PORTS)
METRICS = "metrics.serviceMonitor."
MONITORED = [METRICS + "enabled=true"]
OWN_KEYS = ["rustfs.secret.generate=false", "rustfs.secret.existingSecret="]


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
    "external database": ("rt", [NO_POSTGRES,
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
    "no route": ("rt", ["route.enabled=false"]),
    "no route or gateway": ("rt", ["route.enabled=false", "route.parentRefs=null"]),
    "gateway null": ("rt", ["route.parentRefs=null"]),
    "gateway empty": ("rt", ["route.parentRefs={}"]),
    "monitored": ("rt", MONITORED),
    "monitored again": ("receipt-tracker", MONITORED),
    "monitored settings": ("rt", MONITORED + [METRICS + "interval=1m", METRICS + "scrapeTimeout=20s",
                                              METRICS + "labels.release=prom"]),
} | {
    f"monitored {kind}": ("rt", MONITORED + [f"{values_key(service)}.service.type={kind}" for service in COMPONENTS])
    for kind in ("LoadBalancer", "NodePort")
} | {f"{service} secret": ("rt", [service.replace("-", "_") + ".database.credentials.existingSecretName=my-db"])
     for service in SERVICES}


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
                self.assertEqual(decoded(self.named(docs, "Secret", "file-vault-object-storage")),
                                 {"MINIO_ACCESS_KEY": "AKtest", "MINIO_SECRET_KEY": "SKtest"})
                self.assert_storage_env(self.container(docs, "rt-file-vault", "file-vault"),
                                        "file-vault-object-storage", "MINIO_ACCESS_KEY", "MINIO_SECRET_KEY")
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
        for name, expected in (("login", ("app", "p@ss:/?#%")), ("numeric password", ("postgres", "12345")),
                               ("default", ("postgres", "postgres"))):
            with self.subTest(name):
                docs = self.docs(name)
                [secret] = env_from(self.postgres(docs)[1], "secretRef")
                self.assertEqual(self.login(docs, secret, "POSTGRES", "USER"), expected)
                for service in SERVICES:
                    self.assertEqual(self.login(docs, f"{service}-postgresql"), expected, service)
        self.assert_fails("empty password", "postgresql.auth")

    def test_tc25_existing_database_secret(self):
        for changed in SERVICES:
            with self.subTest(changed):
                docs = self.docs(f"{changed} secret")
                secrets = self.names(docs, "Secret")
                self.assertNotIn("my-db", secrets)
                for service in SERVICES:
                    own = f"{service}-postgresql"
                    self.assertEqual(env_from(self.container(docs, f"rt-{service}", service), "secretRef"),
                                     ["my-db" if service == changed else own])
                    self.assertEqual(own in secrets, service != changed, own)
                [secret] = env_from(self.postgres(docs)[1], "secretRef")
                self.assertIn(secret, secrets)

    def test_tc26_external_database(self):
        docs = self.docs("external database login")
        self.assertEqual(with_image(docs, "/postgres:"), [])
        for kind in ("StatefulSet", "Service", "Secret"):
            self.assertNotIn("rt-postgresql", self.names(docs, kind), kind)
        for service in SERVICES:
            self.assertEqual(self.login(docs, f"{service}-postgresql"), ("app", "secret"), service)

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

    def test_tc36_no_metrics_objects_by_default(self):  # Metrics TC20
        docs = self.docs("default")
        self.assertEqual(self.monitors(docs), [])
        self.assertEqual([n for n in self.names(docs, "Service") if n.endswith("-metrics")], [])

    def test_tc37_a_monitor_for_each_component(self):  # Metrics TC21
        docs = self.docs("monitored")
        monitors = self.monitors(docs)
        self.assertEqual(sorted(d["metadata"]["name"] for d in monitors), sorted(f"rt-{c}" for c in COMPONENTS))
        self.assertEqual(len(COMPONENTS), 7)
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
                self.assertEqual([s["spec"]["type"] for s in private], ["ClusterIP"] * 7)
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
        self.assertEqual(len(after), 7)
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


if __name__ == "__main__":
    unittest.main(verbosity=2)
