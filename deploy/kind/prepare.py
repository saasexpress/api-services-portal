"""Create fresh sandbox secrets once. Never rotate live database credentials on upgrade."""
import json
import os
import secrets
import subprocess
from pathlib import Path

here = Path(__file__).resolve().parent
kubectl = ["kubectl", "-n", os.environ.get("APS_NAMESPACE","aps")]
context = subprocess.check_output(["kubectl", "config", "current-context"], text=True).strip()
if context != "kind-aps-chart":
    raise SystemExit("Use the dedicated kind-aps-chart context for the demo")

def create(name, data):
    obj = {"apiVersion": "v1", "kind": "Secret", "metadata": {"name": name}, "stringData": data}
    subprocess.run(kubectl + ["create", "-f", "-"], input=json.dumps(obj), text=True, check=True)

names = {"aps-gateway", "aps-credentials", "aps-realm", "aps-cedar-seed"}
present = names.intersection(subprocess.check_output(
    kubectl + ["get", "secrets", "-o", "jsonpath={.items[*].metadata.name}"], text=True).split())
if present == names:
    raise SystemExit(0)
if present:
    raise SystemExit("Incomplete demo secrets. Restore the missing ones or rebuild the isolated cluster.")

data = {key: secrets.token_hex(24) for key in (
    "kong-password", "postgres-password", "portal-password", "cedar-password", "keycloak-password",
    "redis-password", "rpt-key", "client-secret", "resource-secret")}
data["cookie-secret"] = secrets.token_hex(16)
data["portal-dsn"] = f"postgres://keystonejsuser:{data['portal-password']}@aps-postgres/keystonejs"
data["cedar-dsn"] = f"postgres://cedar:{data['cedar-password']}@aps-postgres/cedar"
data["keycloak-jdbc-url"] = "jdbc:postgresql://aps-postgres/keycloak"
realm = json.loads((here.parents[1] / "local/keycloak/master-realm.json").read_text())
for client in realm["clients"]:
    if client["clientId"] == "aps-portal":
        client["secret"] = data["client-secret"]
        client["redirectUris"] = ["http://localhost:14180/oauth2/callback", "http://localhost:14180/signout"]
        client["attributes"]["post.logout.redirect.uris"] = "http://localhost:14180/signout"
    if client["clientId"] == "gwa-api":
        client["secret"] = data["resource-secret"]
create("aps-credentials", data)
create("aps-realm", {"master-realm.json": json.dumps(realm)})
create("aps-cedar-seed", {"seed.json": (here / "cedar-seed.json").read_text()})

# The Gateway Admin API reads its application config from a mounted JSON file.
local = here.parents[1] / "local"
env = dict(line.split("=", 1) for line in (local / "gwa-api/.env.local").read_text().splitlines()
           if "=" in line and not line.startswith("#"))
issuer = "http://aps-keycloak:19081/auth/"
config = {
    "apiPort": 2000, "logLevel": "INFO", "oidcBaseUrl": issuer+"realms/master",
    "tokenMatch": {"aud": "gwa"}, "workingFolder": "/tmp", "deckCLI": "deck",
    "kongAdminUrl": "http://127.0.0.1:8001", "applyAporetoNSP": False,
    "keycloak": {"serverUrl": issuer, "realm": "master", "userRealm": "master",
                 "clientId": "admin-cli", "clientSecret": "", "username": env["KC_USERNAME"],
                 "password": env["KC_PASSWORD"]},
    "resourceAuthServer": {"serverUrl": "http://aps-cedar:8080/", "realm": "master",
                           "clientId": "gwa-api", "clientSecret": data["resource-secret"]},
    "protectedKubeNamespaces": "[]", "hostTransformation": {"enabled": False, "baseUrl": ""},
    "portal": {"url": "http://127.0.0.1:3000", "token": env["PORTAL_ACTIVITY_TOKEN"]},
    "plugins": {"rate_limiting": {"redis_host": "aps-redis", "redis_port": 6379,
                  "redis_database": 0, "redis_password": data["redis-password"], "redis_timeout": 2000}},
    "defaultDataPlane": "local.dataplane",
}
planes = json.loads((local / "gwa-api/data_planes_config.json").read_text())
planes["data_planes"].pop("sdx-edge", None)
create("aps-gateway", {"production.json": json.dumps(config), "data_planes_config.json": json.dumps(planes)})
