"""Tests for the landing page's image. Run them with metrics.sh. The TC numbers are the case IDs."""
import os
import re
import subprocess
import time
import unittest

SOURCE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "../../../src/services/landing-page")
NAME = f"receipt-tracker-landing-page-test-{os.getpid()}"
APP, METRICS = "http://127.0.0.1:8080", "http://127.0.0.1:9090"
# Its promtool checks the format. Pinned, so that a new release cannot fail the test by itself.
PROMETHEUS = "prom/prometheus:v3.17.0"
SECURITY = {"x-content-type-options": "nosniff", "referrer-policy": "same-origin",
            "content-security-policy": "default-src 'self'"}


def docker(*args, check=True, **options):
    result = subprocess.run(["docker", *args], capture_output=True, text=True, timeout=600, **options)
    if check and result.returncode:
        raise RuntimeError(f"docker {args[0]} failed: {result.stdout}{result.stderr}")
    return result


def curl(*args):
    """Runs curl inside the container, so that no port has to be published."""
    return docker("exec", NAME, "curl", "-s", "--max-time", "20", *args).stdout


def request(url, *args):
    """The status, headers and body of the answer."""
    head, _, body = curl("-i", *args, url).replace("\r\n", "\n").partition("\n\n")
    status, *lines = head.split("\n")
    headers = {name.lower(): value for name, value in (line.split(": ", 1) for line in lines)}
    return int(status.split()[1]), headers, body


def scrape():
    """The text of a scrape, and the value of each series by its name and labels."""
    text = curl("-f", METRICS + "/metrics")
    series = [line.rsplit(" ", 1) for line in text.splitlines() if not line.startswith("#")]
    return text, {name: float(value) for name, value in series}


def settled():
    """The series once every earlier request is counted, which happens just after its answer was sent."""
    last = None
    while True:
        found = {name: value for name, value in scrape()[1].items() if not name.startswith("nginx_")}
        if found == last:
            return found
        last = found
        time.sleep(0.1)


def setUpModule():
    unittest.addModuleCleanup(docker, "rmi", NAME, check=False)
    docker("build", "-q", "-t", NAME, "-f", os.path.join(SOURCE, "dockerfile"), SOURCE)
    unittest.addModuleCleanup(docker, "rm", "-f", NAME, check=False)
    docker("run", "-d", "--name", NAME, NAME)
    for _ in range(100):
        if docker("exec", NAME, "curl", "-sf", "-o", "/dev/null", METRICS + "/metrics", check=False).returncode == 0:
            return
        time.sleep(0.1)
    raise RuntimeError("the container does not answer: " + docker("logs", NAME).stderr)


class LandingPageTest(unittest.TestCase):
    maxDiff = None

    def assert_counted(self, before, metric, expected):
        """Which series of the metric changed since the earlier scrape, and by how much. A request is
        counted just after its answer was sent, so this waits a moment for the numbers."""
        for _ in range(20):
            after = scrape()[1]
            changes = {name[len(metric):]: value - before.get(name, 0) for name, value in after.items()
                       if name.startswith(metric + "{") and value != before.get(name, 0)}
            if changes == expected:
                return
            time.sleep(0.1)
        self.assertEqual(changes, expected, metric)

    def test_tc03_public_port_serves_only_the_app(self):
        _, _, app = request(APP + "/")
        self.assertIn("<div id=\"app\"", app)
        for path in ("/metrics", "/stub_status", "/home"):
            with self.subTest(path):
                status, headers, body = request(APP + path)
                self.assertEqual((status, headers["content-type"]), (200, "text/html"))
                self.assertEqual(body, app)
        status, headers, _ = request(APP + "/home")
        for name, value in SECURITY.items():
            self.assertTrue(headers.get(name, "").startswith(value), name)
        self.assertEqual(request(APP + "/assets/missing.js")[0], 404)

    def test_tc03_metrics_port_serves_only_metrics(self):
        status, headers, body = request(METRICS + "/metrics")
        self.assertEqual((status, headers["content-type"]), (200, "text/plain; version=0.0.4; charset=utf-8"))
        self.assertIn("# TYPE http_requests_total counter\n", body)
        for path in ("/", "/home", "/index.html", "/stub_status", "/metrics/"):
            with self.subTest(path):
                self.assertEqual(request(METRICS + path)[0], 404)
        self.assertEqual(request(METRICS + "/metrics", "-X", "POST")[0], 403)

    def test_tc03_requests_are_counted_by_route(self):
        before = settled()
        for path in ("/", "/home", "/home?marker=1", "/login", "/register"):
            self.assertEqual(request(APP + path)[0], 200, path)
        for path in ("/marker-1", "/marker-2/x", "/metrics"):
            self.assertEqual(request(APP + path)[0], 200, path)
        for method in ("BREW", "MARKER"):
            self.assertEqual(request(APP + "/home", "-X", method)[0], 405, method)
        self.assertEqual(request(APP + "/login", "-X", "POST")[0], 405)
        self.assertEqual(request(APP + "/login", "--head")[0], 200)

        def key(code, method, route):
            return f'{{method="{method}",route="{route}",code="{code}"}}'

        self.assert_counted(before, "http_requests_total", {
            key(200, "GET", "/"): 1, key(200, "GET", "/home"): 2, key(200, "GET", "/login"): 1,
            key(200, "GET", "/register"): 1, key(200, "GET", "other"): 3, key(405, "other", "/home"): 2,
            key(405, "POST", "/login"): 1, key(200, "HEAD", "/login"): 1})
        self.assert_counted(before, "http_request_duration_seconds_count", {
            '{route="/"}': 1, '{route="/home"}': 4, '{route="/login"}': 3, '{route="/register"}': 1,
            '{route="other"}': 3})
        self.assert_counted(before, "landing_page_app_loads_total", {'{result="full"}': 8})
        self.assertNotIn("marker", scrape()[0].lower())

    def test_tc03_assets_are_counted_by_type(self):
        script = re.search(r'/assets/[^"]+\.js', request(APP + "/")[2]).group()
        modified = request(APP + "/")[1]["last-modified"]
        before = settled()
        status, _, body = request(APP + script)
        self.assertEqual(status, 200)
        for path in ("/assets/missing.js", "/assets/marker.marker", "/assets/marker"):
            self.assertEqual(request(APP + path)[0], 404, path)
        self.assertEqual(request(APP + "/", "-H", "If-Modified-Since: " + modified)[0], 304)
        self.assert_counted(before, "landing_page_asset_requests_total", {
            '{type="js",result="full"}': 1, '{type="js",result="missing"}': 1,
            '{type="other",result="missing"}': 2})
        self.assert_counted(before, "landing_page_app_loads_total", {'{result="not_modified"}': 1})
        after = settled()
        self.assertGreaterEqual(after['http_response_body_bytes_total{route="/assets/"}']
                                - before.get('http_response_body_bytes_total{route="/assets/"}', 0), len(body))
        self.assertNotIn("marker", scrape()[0])

    def test_tc05_unknown_paths_and_methods_add_no_series(self):
        curl("-o", "/dev/null", APP + "/unknown")
        curl("-o", "/dev/null", "-X", "BREW", APP + "/unknown")
        before = settled()
        curl("-o", "/dev/null", APP + "/unknown[1-50]")
        curl("-o", "/dev/null", "-X", "OTHER", APP + "/unknown[1-50]")
        self.assert_counted(before, "http_request_duration_seconds_count", {'{route="other"}': 100})
        self.assertEqual(sorted(settled()), sorted(before))

    def test_tc18_concurrent_requests_are_all_counted(self):
        before = settled()
        curl("-Z", "--parallel-max", "50", "-o", "/dev/null", APP + "/login?[1-300]")
        self.assert_counted(before, "http_requests_total", {'{method="GET",route="/login",code="200"}': 300})

    def test_tc03_histogram_is_ordered_and_cumulative(self):
        for path in ("/", "/home"):
            request(APP + path)
        settled()
        text, series = scrape()
        buckets = {}
        for route, limit, value in re.findall(
                r'^http_request_duration_seconds_bucket\{route="([^"]+)",le="([^"]+)"\} (\S+)$', text, re.M):
            buckets.setdefault(route, []).append((float(limit), float(value)))
        self.assertLessEqual({"/", "/home"}, set(buckets))
        for route, found in buckets.items():
            with self.subTest(route):
                limits, counts = zip(*found)
                self.assertEqual(limits, (0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5, 30, float("inf")))
                self.assertEqual(list(counts), sorted(counts))
                self.assertEqual(counts[-1], series[f'http_request_duration_seconds_count{{route="{route}"}}'])
                self.assertIn(f'http_request_duration_seconds_sum{{route="{route}"}}', series)

    def test_tc03_format_is_valid(self):
        for path in ("/", "/assets/missing.js"):
            request(APP + path)
        settled()
        text, series = scrape()
        self.assertEqual(len(series), sum(not line.startswith("#") for line in text.splitlines()), "duplicates")
        for name in ('nginx_connections{state="active"}', 'landing_page_app_loads_total{result="full"}'):
            self.assertIn(name, series)
        self.assertTrue(any(name.startswith('nginx_info{version="1.') for name in series))
        # Apart from the run, which would mix the progress of a download with the output of promtool.
        if docker("image", "inspect", PROMETHEUS, check=False).returncode:
            docker("pull", "-q", PROMETHEUS)
        result = docker("run", "--rm", "-i", "--entrypoint", "promtool", PROMETHEUS, "check", "metrics",
                        input=text, check=False)
        self.assertEqual((result.returncode, result.stdout + result.stderr), (0, ""))

    # TC1
    def test_i18n_tc01_language_addresses_serve_the_app(self):
        _, _, app = request(APP + "/")
        for path in ("/en", "/da", "/en/home", "/da/home", "/da/login", "/en/register"):
            with self.subTest(path):
                status, headers, body = request(APP + path)
                self.assertEqual((status, headers["content-type"]), (200, "text/html"))
                self.assertNotIn("location", headers)
                self.assertEqual(body, app)
        plain, danish = request(APP + "/home")[1], request(APP + "/da/home")[1]
        for name, value in SECURITY.items():
            with self.subTest(name):
                self.assertTrue(danish.get(name, "").startswith(value))
                self.assertEqual(danish[name], plain[name])
        # A relative address would be looked up below /da/.
        scripts = re.findall(r'<script\b[^>]*\bsrc="([^"]+)"', app)
        styles = [re.search(r'\bhref="([^"]+)"', tag).group(1)
                  for tag in re.findall(r"<link\b[^>]*>", app) if 'rel="stylesheet"' in tag]
        self.assertTrue(scripts)
        self.assertTrue(styles)
        for url in scripts + styles:
            self.assertTrue(url.startswith("/assets/"), url)

    # TC2
    def test_i18n_tc02_a_page_is_one_route_in_every_language(self):
        before = settled()
        for path in ("/en", "/da", "/da?marker=1", "/en/home", "/da/home", "/da/home?marker=1", "/en/login",
                     "/da/login", "/en/register", "/da/register"):
            self.assertEqual(request(APP + path)[0], 200, path)
        self.assert_counted(before, "http_requests_total", {
            f'{{method="GET",route="{route}",code="200"}}': count
            for route, count in (("/", 3), ("/home", 3), ("/login", 2), ("/register", 2))})
        self.assert_counted(before, "landing_page_app_loads_total", {'{result="full"}': 10})
        for name in settled():
            for value in re.findall(r'="([^"]*)"', name):
                for text in ("marker", "/en", "/da"):
                    self.assertNotIn(text, value, name)

    # TC3
    def test_i18n_tc03_other_prefixes_are_not_languages(self):
        before = settled()
        for path in ("/de/home", "/english", "/enhome", "/en-US/home", "/en/en/home", "/da/unknown", "/home/en",
                     "/constructor/home", "/__proto__/home"):
            self.assertEqual(request(APP + path)[0], 200, path)
        self.assert_counted(before, "http_requests_total", {'{method="GET",route="other",code="200"}': 9})

    # TC4
    def test_i18n_tc04_assets_below_a_language_are_the_app(self):
        _, _, app = request(APP + "/")
        before = settled()
        status, _, body = request(APP + "/en/assets/missing.js")
        self.assertEqual((status, body), (200, app))
        # The exact changes also show that the route /assets/ did not change.
        self.assert_counted(before, "http_requests_total", {'{method="GET",route="other",code="200"}': 1})
        self.assert_counted(before, "landing_page_app_loads_total", {'{result="full"}': 1})
        self.assert_counted(before, "landing_page_asset_requests_total", {})

    # TC5
    def test_i18n_tc05_unknown_paths_below_a_language_add_no_series(self):
        curl("-o", "/dev/null", APP + "/da/unknown")
        curl("-o", "/dev/null", "-X", "BREW", APP + "/da/unknown")
        curl("-o", "/dev/null", APP + "/da/home")
        before = settled()
        for path in ("/da/unknown[1-50]", "/xx[1-50]/home", "/da/home?[1-50]"):
            curl("-o", "/dev/null", APP + path)
        curl("-o", "/dev/null", "-X", "OTHER", APP + "/da/unknown[1-50]")
        self.assert_counted(before, "http_request_duration_seconds_count", {
            '{route="other"}': 150, '{route="/home"}': 50})
        self.assertEqual(sorted(settled()), sorted(before))

    # TC6
    def test_i18n_tc06_methods_are_counted_below_a_language(self):
        before = settled()
        self.assertEqual(request(APP + "/da/login", "-X", "POST")[0], 405)
        self.assertEqual(request(APP + "/en/login", "--head")[0], 200)
        self.assertEqual(request(APP + "/da/home", "-X", "BREW")[0], 405)
        self.assert_counted(before, "http_requests_total", {
            '{method="POST",route="/login",code="405"}': 1, '{method="HEAD",route="/login",code="200"}': 1,
            '{method="other",route="/home",code="405"}': 1})
        self.assert_counted(before, "landing_page_app_loads_total", {})

    # TC21
    def test_i18n_tc21_trailing_slashes(self):
        before = settled()
        for path in ("/en/", "/da/", "/en/home/", "/home/"):
            self.assertEqual(request(APP + path)[0], 200, path)
        self.assert_counted(before, "http_requests_total", {
            '{method="GET",route="/",code="200"}': 2, '{method="GET",route="other",code="200"}': 2})

    # TC22
    def test_i18n_tc22_metrics_know_every_language_of_the_app(self):
        def find(path, pattern):
            with open(os.path.join(SOURCE, path), encoding="utf-8") as file:
                found = re.search(pattern, file.read(), re.M)
            self.assertIsNotNone(found, f"{path} no longer has the list where this test looks for it")
            return found.group(1)

        counted = re.findall(r"""['"]([^'"]+)['"]""", find("metrics.js", r"^const LANGUAGES = \[([^\]]*)\]"))
        entries = find("src/i18n/index.ts", r"^const messages = \{([^}]*)\}").split(",")
        # An entry is a code by itself, or a code and the name of its map, as in 'pt-BR': ptBR.
        shown = [entry.split(":")[0].strip().strip("'\"") for entry in entries if entry.strip()]
        self.assertTrue(shown)
        self.assertEqual(sorted(counted), sorted(shown))


if __name__ == "__main__":
    unittest.main(verbosity=2)
