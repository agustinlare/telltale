#!/usr/bin/env bash
# Development/local only. In real clusters use cert-manager (tls.mode=certManager)
# or the OpenShift service CA (tls.mode=openshift): both rotate certificates for you.
#
# Generates a throwaway CA and a serving certificate for the TellTale Service, then
# prints the commands to load them and install the chart with tls.mode=manual.
set -euo pipefail

SERVICE_NAME="${SERVICE_NAME:-telltale}"   # must match the chart fullname (release name)
NAMESPACE="${NAMESPACE:-telltale}"
CERTS_DIR="${CERTS_DIR:-certs}"
DAYS="${DAYS:-365}"

mkdir -p "${CERTS_DIR}"
umask 077

openssl req -x509 -newkey rsa:2048 -nodes -sha256 -days "${DAYS}" \
  -subj "/CN=${SERVICE_NAME}-dev-ca" \
  -keyout "${CERTS_DIR}/ca.key" -out "${CERTS_DIR}/ca.crt" 2>/dev/null

openssl req -newkey rsa:2048 -nodes -sha256 \
  -subj "/CN=${SERVICE_NAME}.${NAMESPACE}.svc" \
  -keyout "${CERTS_DIR}/tls.key" -out "${CERTS_DIR}/tls.csr" 2>/dev/null

openssl x509 -req -sha256 -days "${DAYS}" \
  -in "${CERTS_DIR}/tls.csr" -CA "${CERTS_DIR}/ca.crt" -CAkey "${CERTS_DIR}/ca.key" -CAcreateserial \
  -extfile <(printf 'basicConstraints=CA:FALSE\nkeyUsage=digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:%s,DNS:%s.%s,DNS:%s.%s.svc,DNS:%s.%s.svc.cluster.local\n' \
    "${SERVICE_NAME}" "${SERVICE_NAME}" "${NAMESPACE}" "${SERVICE_NAME}" "${NAMESPACE}" "${SERVICE_NAME}" "${NAMESPACE}") \
  -out "${CERTS_DIR}/tls.crt" 2>/dev/null

CA_BUNDLE="$(base64 < "${CERTS_DIR}/ca.crt" | tr -d '\n')"

cat <<EOF
Certificates written to ${CERTS_DIR}/ (git-ignored). Next steps:

  kubectl create namespace ${NAMESPACE} --dry-run=client -o yaml | kubectl apply -f -
  kubectl -n ${NAMESPACE} create secret tls ${SERVICE_NAME}-tls \\
    --cert=${CERTS_DIR}/tls.crt --key=${CERTS_DIR}/tls.key --dry-run=client -o yaml | kubectl apply -f -

  helm upgrade --install ${SERVICE_NAME} charts/telltale -n ${NAMESPACE} \\
    --set tls.mode=manual \\
    --set tls.existingSecret=${SERVICE_NAME}-tls \\
    --set tls.caBundle=${CA_BUNDLE} \\
    -f my-values.yaml
EOF
