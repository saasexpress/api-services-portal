"""Extract only Portal authorization data from the checked-in local realm."""
import json
import sys

realm = json.load(sys.stdin)
client = next(c for c in realm["clients"] if c["clientId"] == "gwa-api")
settings = client["authorizationSettings"]
scopes = {s["name"]: s for s in settings["scopes"]}
resources = {r["name"]: r for r in settings["resources"]}
policies = {p["name"]: p for p in settings["policies"]}
users = {u["username"]: u["id"] for u in realm["users"]}


def flatten(groups):
    for g in groups:
        yield g["path"], g["id"]
        yield from flatten(g.get("subGroups", []))


groups = dict(flatten(realm["groups"]))
for r in resources.values():
    r["owner"] = {"id": client["id"], "name": client["clientId"]}
    r["resource_scopes"] = [scopes[s["name"]] for s in r.pop("scopes", [])]

selected = []
for p in policies.values():
    config = {k: json.loads(v) for k, v in p.pop("config").items() if v.startswith("[")}
    if p["type"] == "group":
        p["groups"] = [{"id": groups[g["path"]]} for g in config["groups"]]
    elif p["type"] == "client":
        p["clients"] = config["clients"]
    elif p["type"] == "user":
        p["users"] = [users[n] for n in config["users"]]
    elif p["type"] == "scope":
        p["resources"] = [resources[n]["_id"] for n in config.get("resources", [])]
        p["scopes"] = [scopes[n]["id"] for n in config["scopes"]]
        p["policies"] = [policies[n]["id"] for n in config["applyPolicies"]]
    else:
        # Keycloak's default wildcard resource permission has no Portal scopes.
        assert p["name"] in ("Default Policy", "Default Permission")
        continue
    selected.append(p)

print(json.dumps(dict(Resources=list(resources.values()), Scopes=list(scopes.values()),
                      Policies=selected), indent=2))
