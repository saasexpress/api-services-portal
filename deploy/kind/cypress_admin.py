"""Create the Compose admin fixture in the disposable Cypress realm only."""
import json
from pathlib import Path

import requests

config = json.loads(Path("/gateway/production.json").read_text())
kc = config["keycloak"]
if kc["serverUrl"] != "http://keycloak.localtest.me:9081/auth/":
    raise SystemExit("Expected the local Cypress Keycloak issuer")
response = requests.post(config["oidcBaseUrl"] + "/protocol/openid-connect/token", timeout=15,
                         data=dict(client_id="admin-cli", grant_type="password",
                                   username=kc["username"], password=kc["password"]))
response.raise_for_status()
admin = requests.Session()
admin.headers["Authorization"] = "Bearer " + response.json()["access_token"]
url = kc["serverUrl"] + "admin/realms/master"
response = admin.post(url + "/users", timeout=15, json={
    "username": "admin", "enabled": True, "firstName": "Test", "lastName": "Administrator",
    "email": "admin@example.test", "emailVerified": True,
    "credentials": [{"type": "password", "value": "local", "temporary": False}],
})
response.raise_for_status()
user_id = response.headers["Location"].rsplit("/", 1)[-1]
role = admin.get(url + "/roles/admin", timeout=15)
role.raise_for_status()
admin.post(f"{url}/users/{user_id}/role-mappings/realm", json=[role.json()], timeout=15).raise_for_status()
