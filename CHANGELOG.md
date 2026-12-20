# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.0] - 2026-12-20

### Added
- Helm chart (`charts/telltale`) with `values.schema.json`, cert-manager, OpenShift service CA
  or manual TLS, PodDisruptionBudget, NetworkPolicy and `existingSecret` support.
- `slack` and `discord` transports. Slack previously received a Discord payload and failed.
- Exclusion of namespaces by prefix (`EXCLUDED_NAMESPACE_PREFIXES`, default `openshift-`) and
  by exact name (`EXCLUDED_NAMESPACES`), enforced in code.
- Namespace of the deleted Argo CD `Application` in every notification.
- Optional per-object dedup window (`DEDUP_WINDOW`), bounded queue (`QUEUE_SIZE`) and
  per-send timeout (`NOTIFY_TIMEOUT`).
- `/healthz` and `/readyz`, graceful shutdown that drains pending notifications.
- TLS certificate hot-reload, so rotations need no restart.
- Structured JSON logging (`LOG_LEVEL`, `LOG_FORMAT`).
- Unit and HTTP integration tests, golangci-lint, CI workflow, ADR 0001, and the LICENSE,
  CONTRIBUTING and SECURITY files.

### Changed
- **Breaking:** project layout moved to `cmd/telltale` and `internal/...`.
- **Breaking:** metrics. `telltale_deleted_total{resource_type,deleted_by,transport}` is
  replaced by `telltale_admission_reviews_total`, `telltale_notifications_total` and
  `telltale_notification_duration_seconds`. The username label was unbounded cardinality.
- **Breaking:** an invalid configuration (unknown `TRANSPORT_TYPE`, missing `EMAIL_TO` or
  `WEBHOOK_URL`) now stops the process at startup instead of silently falling back to `mail`.
- **Breaking:** missing TLS certificates are a startup error. Plain HTTP requires `TLS_DISABLED=true`.
- Teams notifications use an Adaptive Card, accepted by Teams Workflows and legacy connectors.
- Container image: distroless static, non-root, multi-arch, `-trimpath`.
- `generate-certs.sh` moved to `hack/` and is documented as development only.

### Fixed
- Dry-run deletions (`--dry-run=server`) no longer send notifications, as promised by
  `sideEffects: NoneOnDryRun`.
- The namespace controller's final `DELETE` no longer produces a second notification
  attributed to `system:serviceaccount:kube-system:namespace-controller`.
- Webhook URLs (credentials) are no longer written to logs or error messages.
- HTTP and SMTP delivery have timeouts, and an unbounded goroutine per event is gone.
- Request bodies are size-limited, and `Content-Type` and `apiVersion` are validated.
- Email subject is MIME-encoded and header values are protected against CRLF injection.

## [0.1.0]

- Initial version: validating webhook for Namespace and Argo CD Application deletions, with
  mail, generic webhook and Teams transports.
