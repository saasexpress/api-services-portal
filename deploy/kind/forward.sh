#!/usr/bin/env bash
set -euo pipefail
export KUBECONFIG="${APS_KUBECONFIG:-$HOME/.kube/aps-chart}"
test "$(kubectl config current-context)" = kind-aps-chart
namespace=${APS_NAMESPACE:-aps}
kubectl -n "$namespace" port-forward service/aps-keycloak 19081:19081 &
keycloak=$!
kubectl -n "$namespace" port-forward service/aps-portal 14180:4180 &
portal=$!
trap 'kill "$keycloak" "$portal" 2>/dev/null || true' EXIT
wait -n
