# TellTale

[![CI](https://github.com/agustinlare/telltale/actions/workflows/ci.yml/badge.svg)](https://github.com/agustinlare/telltale/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

> For mismanaged clusters.

TellTale is a Kubernetes **validating admission webhook** that tells you **who deleted**
a Namespace or an Argo CD `Application`, by email, Slack, Discord, Microsoft Teams or any JSON
webhook. It **never blocks** the deletion.

```
🚨 RESOURCE DELETED
Cluster:    prod-eu
Type:       Namespace
Name:       payments
Deleted by: alice@example.com
Groups:     platform-admins, system:authenticated
Date/Time:  2026-12-20T09:16:24Z
```

## How it works

```
kubectl delete ns payments
        │
        ▼
 kube-apiserver ──AdmissionReview (userInfo)──▶ TellTale /validate
        ▲                                         │  1. answers allowed:true immediately
        └──────────── allowed: true ──────────────┘  2. queues the event
                                                      3. worker sends mail / Slack / Teams ...
```

- **Identity comes from the admission request.** That is why this is a webhook and not an
  operator, which could not know who deleted the object. See
  [ADR 0001](docs/adr/0001-validating-webhook-over-operator.md).
- `failurePolicy: Ignore` with a 5s timeout: if TellTale is down, deletions still go through.
- Delivery is asynchronous, with a bounded queue, per-send timeout, optional dedup window and
  drain on shutdown.
- Skipped on purpose: dry-run requests (`--dry-run=server`), repeated `DELETE` calls on objects
  that are already terminating (for example the namespace controller's final delete), and
  excluded namespaces.

### Exclusion matrix

| Deleted object | Default behaviour | Configure with |
|---|---|---|
| Namespace `kube-system`, `kube-public`, `kube-node-lease`, `default`, `openshift` | Not notified. The API server does not even call TellTale (`namespaceSelector`) | `config.excludedNamespaces` |
| Namespace `openshift-*` | Not notified (prefix match in code, since selectors cannot match prefixes) | `config.excludedNamespacePrefixes` |
| Any other Namespace | Notified | |
| Argo CD `Application` in any namespace (including `openshift-gitops`) | Notified | `webhook.applications.namespaceSelector` |
| Any delete with `dryRun: true` | Not notified | |
| `DELETE` on an object that already has `deletionTimestamp` | Not notified | |
| Same object deleted again within `config.dedupWindow` (60s) | Not notified | `config.dedupWindow: 0s` disables |

## Quickstart (Helm)

Prerequisites: Kubernetes 1.25+ or OpenShift 4.12+, Helm 3.8+, and either
[cert-manager](https://cert-manager.io) or OpenShift's service CA.

```bash
kubectl create namespace telltale
kubectl -n telltale create secret generic telltale-creds \
  --from-literal=WEBHOOK_URL='https://hooks.slack.com/services/...'

helm upgrade --install telltale oci://ghcr.io/agustinlare/charts/telltale \
  --version 0.2.0 -n telltale \
  --set config.clusterName=prod-eu \
  --set config.transport=slack \
  --set secrets.existingSecret=telltale-creds
```

From a clone, use `charts/telltale` instead of the OCI reference. Then delete a test namespace:

```bash
kubectl create namespace telltale-smoke && kubectl delete namespace telltale-smoke
```

### TLS options

The API server only calls webhooks over HTTPS, and must trust the serving certificate.

| `tls.mode` | When | What the chart does |
|---|---|---|
| `certManager` (default) | Any cluster with cert-manager | Creates a `Certificate` (self-signed `Issuer`, or your `tls.certManager.issuerRef`) and lets cainjector fill `caBundle` |
| `openshift` | OpenShift, no cert-manager | Annotates the Service (`serving-cert-secret-name`) and the webhook (`inject-cabundle`) so the service CA operator issues and injects |
| `manual` | Local or dev only | Uses `tls.existingSecret` and `tls.caBundle`. Generate them with `hack/generate-certs.sh` |

In every mode, certificates are reloaded from disk when rotated: no restart needed.

```bash
# dev only
NAMESPACE=telltale SERVICE_NAME=telltale hack/generate-certs.sh   # prints the kubectl + helm commands
```

## Configuration

### Helm values (main ones)

| Value | Default | Description |
|---|---|---|
| `config.transport` | `mail` | `mail`, `slack`, `discord`, `teams`, `webhook` |
| `config.clusterName` | `""` | Shown in every notification |
| `config.smtp.host` / `port` / `from` | `smtp.example.com` / `25` / `telltale@example.com` | SMTP relay (STARTTLS is used when offered) |
| `config.smtp.to` | `[]` | Recipients, required for `mail` |
| `secrets.existingSecret` | `""` | Secret with `WEBHOOK_URL`, `SMTP_USER`, `SMTP_PASSWORD` (recommended) |
| `secrets.webhookUrl` / `smtpUser` / `smtpPassword` | `""` | Inline alternative: the chart creates the Secret |
| `config.excludedNamespaces` / `excludedNamespacePrefixes` | see matrix | Exclusions |
| `config.dedupWindow` / `notifyTimeout` / `queueSize` | `60s` / `10s` / `100` | Delivery tuning |
| `webhook.failurePolicy` / `timeoutSeconds` | `Ignore` / `5` | Keep `Ignore` unless you really want deletions blocked when TellTale is down |
| `webhook.namespaces.enabled` / `webhook.applications.enabled` | `true` / `true` | What to watch |
| `webhook.applications.apiGroup` / `apiVersion` | `argoproj.io` / `v1alpha1` | Argo CD CRD |
| `tls.mode` | `certManager` | See above |
| `replicaCount` | `2` | With a PodDisruptionBudget (`minAvailable: 1`) |
| `networkPolicy.enabled` | `false` | Ingress to 8443 only, from `networkPolicy.ingressFrom` |

All values are validated by [`values.schema.json`](charts/telltale/values.schema.json).
`helm template` renders plain manifests if you do not want to run Helm in the cluster.

### Transports

| Transport | Endpoint | Payload |
|---|---|---|
| `mail` | SMTP relay | Plain text, MIME-encoded subject |
| `slack` | Slack incoming webhook | `{"text": ...}` (mrkdwn) |
| `discord` | Discord webhook | `{"content": ...}` |
| `teams` | Teams **Workflows** webhook (legacy Office 365 connectors also work) | Adaptive Card 1.4 |
| `webhook` | Any HTTP endpoint | `{content, event, cluster, resource_type, namespace, resource_name, deleted_by, groups, timestamp}` |

### Environment variables (binary)

| Variable | Default | Description |
|---|---|---|
| `TRANSPORT_TYPE` | `mail` | See transports |
| `CLUSTER_NAME` | `""` | |
| `SMTP_HOST`, `SMTP_PORT` | `localhost`, `25` | |
| `SMTP_USER`, `SMTP_PASSWORD` | `""` | Set both or neither |
| `EMAIL_FROM`, `EMAIL_TO` | `telltale@cluster.local`, `""` | `EMAIL_TO` is comma-separated |
| `WEBHOOK_URL` | `""` | Required for chat and webhook transports |
| `EXCLUDED_NAMESPACES` | `kube-system,kube-public,kube-node-lease,default,openshift` | |
| `EXCLUDED_NAMESPACE_PREFIXES` | `openshift-` | |
| `DEDUP_WINDOW`, `NOTIFY_TIMEOUT`, `QUEUE_SIZE` | `60s`, `10s`, `100` | |
| `LISTEN_ADDR` | `:8443` | |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | `/certs/tls.crt`, `/certs/tls.key` | Missing certs are a startup error |
| `TLS_DISABLED` | `false` | Plain HTTP, local development only |
| `LOG_LEVEL`, `LOG_FORMAT` | `info`, `json` | |

Invalid configuration makes the process exit at startup with every problem listed.

## Observability

All endpoints are served on `:8443` (HTTPS).

| Endpoint | Purpose |
|---|---|
| `/validate` | Admission endpoint |
| `/healthz` | Liveness (`/health` is kept as an alias) |
| `/readyz` | Readiness. Fails during shutdown so the pod leaves the Service first |
| `/metrics` | Prometheus |

| Metric | Labels |
|---|---|
| `telltale_admission_reviews_total` | `kind`, `outcome` = `notified` \| `skipped` \| `invalid` |
| `telltale_notifications_total` | `transport`, `result` = `success` \| `error` \| `dropped` \| `deduplicated` |
| `telltale_notification_duration_seconds` | `transport` |

Alert on `increase(telltale_notifications_total{result=~"error|dropped"}[15m]) > 0`.

## Troubleshooting

| Symptom | Check |
|---|---|
| Deletions work but nothing is notified | `kubectl get validatingwebhookconfiguration telltale -o yaml`: is `caBundle` filled? With `failurePolicy: Ignore`, TLS errors are silent. Look for `failed calling webhook` in the API server logs, or `oc get events -A` |
| `x509: certificate signed by unknown authority` | CA injection did not run. cert-manager: check the cainjector logs and the `Certificate` status. OpenShift: the webhook must have the `service.beta.openshift.io/inject-cabundle: "true"` annotation |
| Pod `CreateContainerConfigError` on OpenShift | Do not set `runAsUser`/`fsGroup`: the chart leaves them empty so `restricted-v2` assigns an arbitrary UID. No custom SCC is needed |
| NetworkPolicy blocks the API server on OpenShift | The API server uses host networking: allow `namespaceSelector: {matchLabels: {policy-group.network.openshift.io/host-network: ""}}` in `networkPolicy.ingressFrom` |
| Teams returns 4xx | Use a Workflows webhook ("Post to a channel when a webhook request is received"). Office 365 connectors are being retired by Microsoft |
| Duplicate messages | Expected only from different replicas within less than `dedupWindow` (dedup is per pod) |
| `notification failed` in logs | The error says why. URLs are deliberately redacted |

## Development

```bash
make help
make test lint build
make helm-lint helm-test
make run        # plain HTTP on 127.0.0.1:8443 for local curl tests
```

See [docs/testing.md](docs/testing.md) for an end-to-end test on kind, and
[CONTRIBUTING.md](CONTRIBUTING.md).

### Layout

```
cmd/telltale/            entrypoint (wiring, graceful shutdown)
internal/config/         env parsing and validation
internal/webhook/        AdmissionReview handling and filters
internal/notifier/       Event, Notifier interface, async dispatcher
internal/notifier/{smtp,slack,discord,teams,webhook}/
internal/server/         routes, health, TLS hot-reload
charts/telltale/         Helm chart (main deployment method)
hack/generate-certs.sh   dev-only certificates
docs/adr/                architecture decisions
```

The `k8s/` directory of older versions is no longer used and stays git-ignored, so local
manifests that contain secrets cannot be committed by mistake.

## License

[Apache-2.0](LICENSE)
