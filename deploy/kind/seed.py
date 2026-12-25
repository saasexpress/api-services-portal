"""Load the same developer records as Compose through the loopback feeder."""
import base64
import os
from pathlib import Path
import re
import subprocess

if subprocess.check_output(["kubectl", "config", "current-context"], text=True).strip() != "kind-aps-chart":
    raise SystemExit("Use the dedicated kind-aps-chart context for the demo")
cmd = ["kubectl", "-n", os.environ.get("APS_NAMESPACE", "aps")]
secret = base64.b64decode(subprocess.check_output(cmd + [
    "get", "secret", "aps-credentials", "-o", "jsonpath={.data.resource-secret}"
])).decode()
root = Path(__file__).resolve().parents[2] / "local/feeder-init"
for name in re.findall(r"^\s*curl .*?yaml=@([\w-]+\.yaml)", (root / "init.sh").read_text(), re.M):
    content = (root / name).read_text().replace("keycloak.localtest.me:9081", "keycloak.localtest.me:9081" if os.environ.get("APS_CYPRESS") == "1" else "aps-keycloak:19081")
    content = re.sub(r"(?m)^(\s*clientSecret:) .*", rf"\1 {secret}", content)
    subprocess.run(cmd + ["exec", "-i", "deploy/aps-portal", "-c", "feeder", "--",
                          "curl", "-fsS", "-o", "/dev/null", "-F", "yaml=@-;filename=data.yaml",
                          "http://127.0.0.1:6000/push"], input=content, text=True, check=True)
    print("Submitted", name)
