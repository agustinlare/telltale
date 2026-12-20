# Testing

## Unit and HTTP integration tests

```bash
make test        # go test -race ./...
make cover
```

What is covered:

| Area | File |
|---|---|
| AdmissionReview parsing (Namespace, Argo CD Application, dry-run, already terminating, exclusions, user/SA/groups) | `internal/webhook/webhook_test.go` |
| `/validate` HTTP contract (always `allowed: true`, UID echo, 405/415/400/413, TLS round trip) | `internal/webhook/webhook_test.go` |
| Slack, Discord, Teams, generic webhook payloads (`httptest`) | `internal/notifier/transports_test.go` |
| SMTP delivery, missing AUTH, header injection, context deadline (fake SMTP server) | `internal/notifier/smtp/smtp_test.go` |
| Async queue: dedup, overflow, drain on shutdown; URLs never leak into errors | `internal/notifier/notifier_test.go` |
| Configuration validation | `internal/config/config_test.go` |
| Certificate hot-reload, health and readiness | `internal/server/server_test.go` |

## Helm chart

```bash
make helm-lint
helm plugin install --verify=false https://github.com/helm-unittest/helm-unittest   # Helm 4; drop --verify=false on Helm 3
make helm-test
```

## Contract test against a real API server

`envtest` is not included: it would add `controller-runtime` as a dependency to verify one
thing, which is that the API server calls the webhook with the payload the unit tests assume.
A real cluster from [kind](https://kind.sigs.k8s.io/) covers that end to end, including TLS
and CA injection:

```bash
kind create cluster --name telltale
helm repo add jetstack https://charts.jetstack.io
helm install cert-manager jetstack/cert-manager -n cert-manager --create-namespace --set crds.enabled=true --wait

make docker-build VERSION=e2e
kind load docker-image ghcr.io/agustinlare/telltale:e2e --name telltale

# Point the webhook transport at any request bin you control, or watch the logs only.
helm install telltale charts/telltale -n telltale --create-namespace --wait \
  --set image.tag=e2e --set config.transport=webhook \
  --set secrets.webhookUrl=http://example.invalid/

kubectl create namespace e2e
kubectl delete namespace e2e --dry-run=server   # must NOT notify
kubectl delete namespace e2e
kubectl -n telltale logs deploy/telltale | grep '"deletion detected"'

kind delete cluster --name telltale
```

Expected: exactly one `deletion detected` line for `e2e`, attributed to your kubeconfig user,
and none for the dry-run or for the namespace controller's final delete.
