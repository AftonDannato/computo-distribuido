#!/usr/bin/env bash
set -euo pipefail
umask 077

workspace=$(mktemp -d)
trap 'printf "%s\n" "Directorio privado de PKI: $workspace" >&2' EXIT
namespace=security-monitor
kubectl=(kubectl)
if command -v k3s >/dev/null; then
    kubectl=(sudo k3s kubectl)
fi

roles=(frontend gateway-server gateway-client events detection incidents)
for role in "${roles[@]}"; do
    existing=$("${kubectl[@]}" -n "$namespace" get secret "grpc-$role" --ignore-not-found -o name)
    if [[ -n "$existing" ]]; then
        printf '%s\n' "Ya existe grpc-$role. Usa el procedimiento de rotación de certificados." >&2
        exit 1
    fi
done

for authority in servers frontend-clients gateway-clients; do
    openssl req -new -x509 -newkey rsa:3072 -nodes -sha256 -days 365 \
        -subj "/CN=security-monitor-$authority" \
        -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' \
        -addext 'keyUsage=critical,keyCertSign,cRLSign' \
        -keyout "$workspace/$authority.key" -out "$workspace/$authority.crt" 2>"$workspace/openssl.log"
done

issue() {
    local role=$1 common_name=$2 usage=$3 signer=$4 peer_ca=$5
    local directory="$workspace/$role"
    mkdir "$directory"
    printf 'basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=%s\nsubjectAltName=DNS:%s\n' \
        "$usage" "$common_name" >"$directory/extensions"
    openssl req -new -newkey rsa:2048 -nodes -sha256 -subj "/CN=$common_name" \
        -keyout "$directory/tls.key" -out "$directory/request.csr" 2>"$workspace/openssl.log"
    openssl x509 -req -in "$directory/request.csr" -sha256 -days 90 \
        -CA "$workspace/$signer.crt" -CAkey "$workspace/$signer.key" -CAcreateserial \
        -extfile "$directory/extensions" -out "$directory/tls.crt"
    cp "$workspace/$peer_ca.crt" "$directory/ca.crt"
}

issue frontend frontend clientAuth frontend-clients servers
issue gateway-server gateway serverAuth servers frontend-clients
issue gateway-client gateway clientAuth gateway-clients servers
for backend in events detection incidents; do
    issue "$backend" "$backend" serverAuth servers gateway-clients
done

for role in "${roles[@]}"; do
    directory="$workspace/$role"
    "${kubectl[@]}" -n "$namespace" create secret generic "grpc-$role" \
        --from-file="tls.crt=$directory/tls.crt" \
        --from-file="tls.key=$directory/tls.key" \
        --from-file="ca.crt=$directory/ca.crt"
done
