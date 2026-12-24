"""Run inside the sandbox gateway container. Keep authorization credentials in the pod."""
import json
from pathlib import Path
from urllib.parse import urlencode
from urllib.request import Request, urlopen

def get(url, token=None, form=None):
    headers = {"Authorization": "Bearer " + token} if token else {}
    request = Request(url, headers=headers, data=urlencode(form).encode() if form else None)
    with urlopen(request, timeout=15) as response:
        return json.load(response)

config = json.loads(Path("/gateway/production.json").read_text())
auth = config["resourceAuthServer"]
token = get(config["oidcBaseUrl"] + "/protocol/openid-connect/token", form={
    "grant_type": "client_credentials", "client_id": auth["clientId"], "client_secret": auth["clientSecret"]
})["access_token"]
resources = get(auth["serverUrl"] + "realms/master/authz/protection/resource_set", token)
if not isinstance(resources, list) or not resources:
    raise SystemExit("Missing Cedar bootstrap resources")
print("Keycloak service token accepted by Cedar. Resources found:", len(resources))
get("http://127.0.0.1:8001/status")
with urlopen("http://127.0.0.1:2000/", timeout=10) as response:
    print("Gateway Admin API HTTP status", response.status)
