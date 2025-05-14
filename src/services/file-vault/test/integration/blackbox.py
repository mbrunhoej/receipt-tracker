import os
import signal
import subprocess
import time

import pytest
import requests
import src.configuration
import src.id


@pytest.fixture(scope="module", autouse=True)
def start_server():
    process = subprocess.Popen("./run.sh", preexec_fn=os.setsid)
    while True:
        time.sleep(2)
        response = requests.get(f"http://localhost:{src.configuration.port}/")
        if response.status_code == 200:
            break
    yield
    os.killpg(process.pid, signal.SIGTERM)


class TestBlackbox:

    product_id = src.id.generate_uuid()

    def test_upload_file(self):
        name = "test_upload_file"
        alias = "upload_file"
        file_path = "test/resources/upload_file.txt"

        response = self._post_test_file(name, alias, file_path)
        assert response.status_code == 200
        assert response.json().get("result") == "success"
        response = self._get_file_count()
        assert response.json().get("count") == 1

    def test_delete_file(self):
        response = self._delete_file(self._get_files().json()[0]["uuid"])
        assert response.status_code == 200
        assert response.json().get("result") == "success"
        response = self._get_file_count()
        assert response.json().get("count") == 0

    @staticmethod
    def _post_test_file(name: str, alias: str, file_path: str) -> requests.Response:
        with open(file_path, "rb") as file:
            response = requests.post(
                url=f"http://localhost:{src.configuration.port}/file",
                params={
                    "product_id": TestBlackbox.product_id,
                    "name": name,
                    "alias": alias,
                },
                headers={"accept": "application/json"},
                files={"file_obj": (os.path.basename(file_path), file, "text/plain")},
            )
        return response

    @staticmethod
    def _get_file_count() -> requests.Response:
        response = requests.get(
            f"http://localhost:{src.configuration.port}/file/count",
            params={"product_id": TestBlackbox.product_id},
            headers={"accept": "application/json"},
        )
        return response

    @staticmethod
    def _get_files() -> requests.Response:
        response = requests.get(
            f"http://localhost:{src.configuration.port}/files",
            params={"product_id": TestBlackbox.product_id},
            headers={"accept": "application/json"},
        )
        return response

    @staticmethod
    def _delete_file(uuid: str) -> requests.Response:
        response = requests.delete(
            f"http://localhost:{src.configuration.port}/file",
            params={"uuid": uuid},
            headers={"accept": "application/json"},
        )
        return response
