#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
kubectl_path=$(find /var/lib/minikube/binaries -name kubectl | sort -V | tail -n 1)
test -x "$kubectl_path"
export PATH="$(dirname "$kubectl_path"):$PATH"
export KUBECONFIG=/etc/kubernetes/admin.conf
namespace=security-monitor

k() { kubectl -n "$namespace" "$@"; }
kubectl wait --for=condition=Ready node --all --timeout=120s
kubectl apply -f - <<'EOF'
apiVersion: v1
kind: Namespace
metadata:
  name: security-monitor
EOF

umask 077
temporary=$(mktemp -d)
trap 'rm -f -- "$temporary/password" "$temporary/dsn"; rmdir -- "$temporary"' EXIT

postgres=$(k get secret postgres-credentials --ignore-not-found -o name)
if [[ -z "$postgres" ]]; then
    if [[ -n "$(k get pvc postgres-data --ignore-not-found -o name)" ]]; then
        printf '%s\n' 'Existe el volumen de PostgreSQL, pero falta su Secret original.' >&2
        exit 1
    fi
    openssl rand -hex 24 | tr -d '\n' >"$temporary/password"
    printf "host=db port=5432 dbname=security_monitor user=postgres password='%s' sslmode=disable" "$(cat "$temporary/password")" >"$temporary/dsn"
    k create secret generic postgres-credentials \
        --from-file=POSTGRES_PASSWORD="$temporary/password" --from-file=DATABASE_URL="$temporary/dsn"
fi

count=0
for role in frontend gateway-server gateway-client events detection incidents; do
    existing=$(k get secret "grpc-$role" --ignore-not-found -o name)
    if [[ -n "$existing" ]]; then count=$((count + 1)); fi
done
case "$count" in
    0) bash provision.sh ;;
    6) ;;
    *) printf '%s\n' 'Los Secrets mTLS existentes estan incompletos.' >&2; exit 1 ;;
esac

if [[ -z "$(k get secret grafana-admin --ignore-not-found -o name)" ]]; then
    openssl rand -hex 24 | tr -d '\n' >"$temporary/password"
    k create secret generic grafana-admin --from-file=password="$temporary/password"
fi

kubectl apply --dry-run=server -f manifest.yaml
kubectl apply -f manifest.yaml
for dependency in consul db kafka; do
    k rollout status "deployment/$dependency" --timeout=360s
done

for backend in events events-2 events-3 detection detection-2 detection-3 incidents incidents-2 incidents-3; do
    if [[ -z "$(k get "deployment/$backend" -o jsonpath='{.status.readyReplicas}')" ]]; then
        k rollout restart "deployment/$backend"
    fi
done
for deployment in events events-2 events-3 detection detection-2 detection-3 incidents incidents-2 incidents-3 gateway frontend prometheus jaeger grafana; do
    k rollout status "deployment/$deployment" --timeout=360s
done
k get deployments,pvc