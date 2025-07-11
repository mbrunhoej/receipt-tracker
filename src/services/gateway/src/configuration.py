import os

import yaml

application_name = os.getenv("APPLICATION_NAME", "Gateway")
root_path = os.getenv("ROOT_PATH", "/")

with open("/VERSION", "r") as file:
    version = file.read().strip()
version = os.getenv("VERSION", version)
port = int(os.getenv("PORT", 8080))

services = {}
with open("/services.yaml", "r") as file:
    services = yaml.safe_load(file.read().strip())
