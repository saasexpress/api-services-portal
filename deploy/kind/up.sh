#!/usr/bin/env bash
# Build and install a disposable local Portal. Never use the caller's current cluster.
set -euo pipefail
cd "$(dirname "$0")/../.."
export KIND_EXPERIMENTAL_PROVIDER="${KIND_EXPERIMENTAL_PROVIDER:-docker}"
engine=$KIND_EXPERIMENTAL_PROVIDER
export KUBECONFIG="${APS_KUBECONFIG:-$HOME/.kube/aps-chart}"
namespace=${APS_NAMESPACE:-aps}
for program in "$engine" kind kubectl helm git python3; do command -v "$program" >/dev/null; done
case "$engine" in
  docker|podman) ;;
  *) echo "Use Docker or Podman" >&2; exit 1 ;;
esac
umask 077
mkdir -p "$(dirname "$KUBECONFIG")"
if ! kind get clusters | grep -qx aps-chart; then
  kind create cluster --name aps-chart --wait 180s
fi
kind export kubeconfig --name aps-chart --kubeconfig "$KUBECONFIG"
test "$(kubectl config current-context)" = kind-aps-chart
kubectl get namespace "$namespace" >/dev/null 2>&1 || kubectl create namespace "$namespace"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

load_image() {
  if [[ $engine == podman ]]; then
    podman save --format docker-archive "$1" | podman exec -i aps-chart-control-plane ctr -n k8s.io images import - >/dev/null
  else
    kind load docker-image --name aps-chart "$1"
  fi
}
if [[ ${APS_REUSE_LOADED_IMAGES:-0} != 1 ]]; then
  cedar=keycloak-authz-cedar
  if [[ ! -f $cedar/go.mod ]]; then
    ref=b43ba9529fffe010f2db4348de377003877b99d3
    git cat-file -e "$ref^{commit}" 2>/dev/null || git fetch origin "$ref"
    git archive "$ref" "$cedar" | tar -x -C "$work"
    cedar=$work/keycloak-authz-cedar
  fi
  "$engine" build -t localhost/portal-frontend:ci-check frontend
  "$engine" build -f services/backend/Dockerfile -t localhost/portal-backend:chart .
  "$engine" build -f services/backend/Dockerfile --target migration -t localhost/portal-migrate:ci-check .
  "$engine" build -t localhost/keycloak-authz-cedar:ci-check "$cedar"
  "$engine" build -t localhost/keycloak-authz-cedar-migrate:ci-check -f tools/cedar-migrate/Dockerfile "$(dirname "$cedar")"
  "$engine" build -t localhost/feeder:chart services/feeder
  if ! "$engine" image inspect localhost/kong:kong-local >/dev/null 2>&1; then
    "$engine" build -t localhost/kong:kong-local local/kong
  fi
  if ! "$engine" image inspect localhost/gwa-api:e2e >/dev/null 2>&1; then
    git init -q "$work/gwa"
    git -C "$work/gwa" fetch --depth 1 https://github.com/bcgov/gwa-api.git 5147e8b93ba6303c73c11aa8e0a273ae76034ca6
    git -C "$work/gwa" checkout -q FETCH_HEAD
    arch=$(uname -m)
    case "$arch" in aarch64|arm64) arch=arm64 ;; x86_64) arch=amd64 ;; esac
    "$engine" build --build-arg "TARGETARCH=$arch" -t localhost/gwa-api:e2e "$work/gwa/microservices/gatewayApi"
  fi
  for image in portal-frontend:ci-check portal-backend:chart portal-migrate:ci-check \
    keycloak-authz-cedar:ci-check keycloak-authz-cedar-migrate:ci-check feeder:chart kong:kong-local gwa-api:e2e; do
    load_image "localhost/$image"
  done
  for image in docker.io/library/postgres:14 docker.io/library/redis:7-alpine \
    quay.io/keycloak/keycloak:26.5.3 quay.io/oauth2-proxy/oauth2-proxy:v7.8.1; do
    "$engine" image inspect "$image" >/dev/null 2>&1 || "$engine" pull "$image"
    load_image "$image"
  done
fi

export HELM_REPOSITORY_CONFIG="$work/repositories.yaml" HELM_REPOSITORY_CACHE="$work/repository"
helm repo add bcgov https://bcgov.github.io/helm-charts
helm dependency build charts/portal
helm lint charts/portal -f deploy/kind/values.yaml
python3 deploy/kind/prepare.py
helm upgrade --install aps charts/portal -n "$namespace" -f deploy/kind/values.yaml \
  --set-string "backend.podRevision=$(git rev-parse --short HEAD)" --wait --timeout 8m
if ! kubectl -n "$namespace" get configmap aps-seeded >/dev/null 2>&1; then
  python3 deploy/kind/seed.py
  kubectl -n "$namespace" create configmap aps-seeded --from-literal=complete=true
fi
helm test aps -n "$namespace" --timeout 3m
kubectl -n "$namespace" exec -i deploy/aps-portal -c gateway-api -- python3 - <deploy/kind/verify.py
echo "Run deploy/kind/forward.sh to open the local ports."
