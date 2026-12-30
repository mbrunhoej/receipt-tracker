"""Render tests for the Helm chart. Run them with render.sh. The TC numbers are the case IDs."""
import base64
import os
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
OWN_KEYS = ["rustfs.secret.generate=false", "rustfs.secret.existingSecret="]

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
    "external database": ("rt", ["postgresql.enabled=false",
                                 "file_vault.database.address=db.example.com"]),
}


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


def decoded(secret):
    values = {key: base64.b64decode(value or "").decode()
              for key, value in (secret.get("data") or {}).items()}
    return values | (secret.get("stringData") or {})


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
        self.assertEqual(sorted(self.names(docs, "Ingress")), ["rt-docs", "rt-file-vault"])
        self.assertNotIn("rustfs.com", yaml.safe_dump([d for d in docs if d["kind"] == "Ingress"]))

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
        services = ("file-vault", "user-manager", "receipt-manager", "config-store")

        def addresses(docs, release):
            return {s: self.named(docs, "ConfigMap", f"{release}-{s}")["data"]["DATABASE_ADDRESS"]
                    for s in services}

        for name in ("default", "receipt-tracker"):
            with self.subTest(name):
                docs, release = self.docs(name), RENDERS[name][0]
                self.assertEqual(addresses(docs, release),
                                 dict.fromkeys(services, f"{release}-postgresql.shop.svc.cluster.local"))
                self.named(docs, "Service", f"{release}-postgresql")
                cache = self.named(docs, "ConfigMap", f"{release}-authorization-server")["data"]["CACHE_ADDRESS"]
                self.assertEqual(cache, f"{release}-valkey-primary.shop.svc.cluster.local")
                self.named(docs, "Service", f"{release}-valkey-primary")
        docs = self.docs("external database")
        self.assertEqual(addresses(docs, "rt"),
                         dict.fromkeys(services, "rt-postgresql.shop.svc.cluster.local")
                         | {"file-vault": "db.example.com"})

    def test_tc17_images_that_still_exist(self):
        images = [c["image"] for d in self.docs("default")
                  if d["kind"] in ("Pod", "Deployment", "StatefulSet", "DaemonSet", "Job")
                  for c in containers(d)]
        for name in ("postgresql", "valkey"):
            found = [i for i in images if f"/{name}:" in i]
            self.assertTrue(found, name)
            for image in found:
                self.assertTrue(image.startswith(f"docker.io/bitnamilegacy/{name}:"), image)
        self.assertEqual([i for i in images if i.startswith(("docker.io/bitnami/", "bitnami/"))], [])

    def test_tc18_chart_metadata(self):
        with open(os.path.join(CHART, "Chart.yaml")) as file:
            chart = yaml.safe_load(file)
        rustfs = [d for d in chart["dependencies"] if d["name"] == "rustfs"]
        self.assertEqual([(d["version"], d["repository"], d["condition"]) for d in rustfs],
                         [("1.1.0", "https://charts.rustfs.com", "rustfs.enabled")])
        self.assertGreater(tuple(map(int, chart["version"].split("."))), (0, 1, 61))


if __name__ == "__main__":
    unittest.main(verbosity=2)
