"""Run the committed Cypress suite against a fresh kind release using Podman."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time
from contextlib import ExitStack

root = Path(__file__).resolve().parents[2]
os.chdir(root)
os.environ["KUBECONFIG"] = os.environ.get("APS_KUBECONFIG", str(Path.home() / ".kube/aps-chart"))
namespace = "aps-cypress-" + os.urandom(4).hex()
os.environ.update(APS_CYPRESS="1", APS_NAMESPACE=namespace)
kubectl = ["kubectl", "-n", namespace]
runner = os.environ.get("APS_CYPRESS_IMAGE", "localhost/aps-cypress-e2e")
network = "aps-net"


def run(*args):
    subprocess.run(args, check=True)


def output(*args):
    return subprocess.check_output(args, text=True).strip()


def inspect(name):
    return json.loads(output("podman", "container", "inspect", name))[0]


def background(stack, name, *args):
    run("podman", "run", "-d", "--name", name, *args)
    stack.callback(subprocess.run, ["podman", "rm", "--force", name])


def settings(work, tunnel, issuer_ip, stack):
    # Reuse only the external fixtures. Core service names must never resolve to Compose.
    external = {}
    jwks_image = None
    for container in json.loads(output("podman", "network", "inspect", network))[0]["containers"].values():
        info = inspect(container["name"])
        net = info["NetworkSettings"]["Networks"][network]
        for alias in net.get("Aliases") or []:
            if alias.endswith(".localtest.me"):
                external[alias.split(".")[0]] = net["IPAddress"]
                if alias == "cypress-jwks-url.localtest.me":
                    jwks_image = info["Image"]
    if not jwks_image:
        raise SystemExit("Start the Compose cypress-jwks-url fixture first")
    # The JWKS fixture writes keys.json. Keep writes in a disposable container.
    jwks = namespace + "-jwks"
    background(stack, jwks, "--network", network, "--workdir", "/", jwks_image, "node", "index.js")
    external["cypress-jwks-url"] = inspect(jwks)["NetworkSettings"]["Networks"][network]["IPAddress"]
    fixtures = ["mailpit", "step-token-api", "step-token-api-2", "common-sso-api", "sdx-edge-api",
                "oas-validation-api", "upstream-mock-api", "kong-sdx-control", "kong-sdx-edge0", "cypress-jwks-url"]
    hosts = {}
    for name in fixtures:
        hosts.setdefault(external[name], []).append(name + ".localtest.me")
    core = [name + ".localtest.me" for name in ("apsportal", "kong", "feeder", "gwa-api", "oauth2proxy")]
    clients = ["provisioner-api.localtest.me", "sdx-ui.localtest.me"]
    with (work / "hosts").open("w") as f:
        print("127.0.0.1 localhost redis-master keycloak.localtest.me", *core, *clients, file=f)
        for ip, names in hosts.items():
            print(ip, *names, file=f)
    hosts[inspect(tunnel)["NetworkSettings"]["Networks"][network]["IPAddress"]] = clients
    hosts["127.0.0.1"] = core
    hosts[issuer_ip] = ["keycloak.localtest.me"]
    env = dict(line.split("=", 1) for line in Path(".env.local").read_text().splitlines()
               if line.startswith(("SDX_", "OAS_", "NEXT_PUBLIC_HELP_", "KEYCLOAK_AUTH_URL=", "KEYCLOAK_REALM=",
                                   "PROVISIONER_URL=", "APS_ONBOARDING_EMAIL=", "LOCAL_ENV=", "EMAIL_FROM=")))
    env = {name: value.strip("'\"") for name, value in env.items()}
    env.update(EMAIL_ENABLED="true", EMAIL_HOST="mailpit.localtest.me", EMAIL_PORT="1025", EMAIL_SECURE="false",
               FEEDER_URL="http://127.0.0.1:6000", SDX_KONG_ADMIN_URL="http://kong-sdx-control.localtest.me:8001",
               PORTAL_JWKS_ORIGINS="http://cypress-jwks-url.localtest.me:3500")
    values = dict(hostAliases=[dict(ip=ip, hostnames=names) for ip, names in hosts.items()],
                  portalUrl="http://oauth2proxy.localtest.me:4180", keycloak=dict(port=9081, hostname="keycloak.localtest.me"),
                  backend=dict(extraEnv=[dict(name=k, value=v) for k, v in env.items()]))
    (work / "values.json").write_text(json.dumps(values))


def main():
    if output("kubectl", "config", "current-context") != "kind-aps-chart":
        raise SystemExit("Only the dedicated kind-aps-chart context is supported")
    node = inspect("aps-chart-control-plane")["NetworkSettings"]["Networks"]["kind"]["IPAddress"]
    run("podman", "image", "exists", runner)
    results = Path(tempfile.mkdtemp(prefix=namespace + "-"))
    print("Cypress results:", results, flush=True)
    with tempfile.TemporaryDirectory() as tmp, ExitStack() as stack:
        work = Path(tmp)
        run("kubectl", "create", "namespace", namespace)
        stack.callback(subprocess.run, ["kubectl", "delete", "namespace", namespace, "--wait=false"])
        # A stable IP for split DNS before Helm allocates the release Services.
        run(*kubectl, "create", "service", "clusterip", "cy-issuer", "--tcp=9081:9081")
        selector = {"app.kubernetes.io/instance": "aps", "app.kubernetes.io/component": "keycloak"}
        run(*kubectl, "patch", "svc", "cy-issuer", "--type=json", "-p",
            json.dumps([dict(op="replace", path="/spec/selector", value=selector)]))
        tunnel = namespace + "-tunnel"
        background(stack, tunnel, "--network", "kind", "--network", network,
                   "-v", f"{Path(shutil.which('kubectl')).resolve()}:/usr/bin/kubectl:ro",
                   "-v", f"{Path(os.environ['KUBECONFIG']).resolve()}:/config:ro", "-e", "KUBECONFIG=/config",
                   "docker.io/library/python:3.13-alpine3.22", "sleep", "infinity")
        settings(work, tunnel, output(*kubectl, "get", "svc", "cy-issuer", "-o", "jsonpath={.spec.clusterIP}"), stack)
        run("python3", "deploy/kind/prepare.py")
        run("helm", "install", "aps", "charts/portal", "-n", namespace, "-f", "deploy/kind/values.yaml",
            "-f", work / "values.json", "--wait", "--timeout", "8m")
        run("python3", "deploy/kind/seed.py")
        with open("deploy/kind/cypress_admin.py", "rb") as fixture:
            subprocess.run([*kubectl, "exec", "-i", "deploy/aps-portal", "-c", "gateway-api", "--",
                            "python3", "-"], stdin=fixture, check=True)
        shared = ["--network", "container:" + tunnel, "-v", f"{work}/hosts:/etc/hosts:ro"]
        for service, ports in {"portal": "4180 3000 3002 2000 6000 8000 8001 8443",
                               "keycloak": "9081", "redis": "6379"}.items():
            run("podman", "exec", "-d", tunnel, "kubectl", f"--server=https://{node}:6443", "-n", namespace,
                "port-forward", "deploy/aps-" + service, *ports.split())
        for name in ("provisioner", "sdx-ui"):
            # Run separate clients so their callbacks and token requests also reach kind.
            source = inspect(name)
            env = work / (name + ".env")
            env.write_text("\n".join(source["Config"]["Env"]) + "\n")
            mounts = []
            for mount in source["Mounts"]:
                mounts.extend(["-v", f"{mount['Source']}:{mount['Destination']}:ro"])
            background(stack, namespace + "-" + name, *shared, "--env-file", env, *mounts, source["Image"])
        for _ in range(30):
            if subprocess.run(["podman", "exec", tunnel, "python3", "-c",
                               "import socket; [socket.create_connection(('127.0.0.1',p),1).close() "
                               "for p in (4180,9081,6379,3030,3031,5500)]"], stderr=subprocess.DEVNULL).returncode == 0:
                break
            time.sleep(1)
        else:
            raise SystemExit("Regression services did not start")
        # Tests write fixtures. Use a disposable copy of the committed tree.
        run("git", "archive", "-o", work / "tests.tar", "HEAD", "e2e/cypress", "e2e/cypress.config.ts")
        run("tar", "-xf", work / "tests.tar", "-C", work)
        run("podman", "run", "--rm", *shared, "--shm-size=2g", "-v", f"{work}/e2e/cypress:/e2e/cypress",
            "-v", f"{work}/e2e/cypress.config.ts:/e2e/cypress.config.ts:ro", "-v", f"{results}:/e2e/results",
            "--entrypoint", "npx", runner, "cypress", "run", "--browser", "electron",
            "--env", "TransferProtocol=http,ASTRA_SCAN_ENABLED=false")


if __name__ == "__main__":
    main()
