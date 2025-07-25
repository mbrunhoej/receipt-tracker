import os

import yaml

application_name = os.getenv("APPLICATION_NAME", "Gateway")
root_path = os.getenv("ROOT_PATH", "")
version = os.getenv("VERSION", "0.0.0")
port = int(os.getenv("PORT", 8000))
services_file_path = os.getenv("SERVICES_FILE_PATH", "../../../deploy/local/gateway/services.yaml")
services = {}
with open(services_file_path, "r") as file:
    services = yaml.safe_load(file.read().strip())
print(services)
