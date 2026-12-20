# ADR 0001: Validating admission webhook instead of an operator

- Status: Accepted
- Date: 2026-12-20

## Context

TellTale must report **who** deleted a Namespace or an Argo CD `Application`, close to
when it happened, without ever getting in the way of the deletion.

There are two common designs:

1. **Validating admission webhook.** The API server calls TellTale synchronously for every
   matching `DELETE`, sending an `AdmissionReview` that carries `userInfo` (username, groups, extra).
2. **Operator / controller.** It watches the resources through informers and reacts to
   `deletionTimestamp` or to the object disappearing from the cache.

## Decision

Keep TellTale as a **ValidatingWebhook that always answers `allowed: true`**.

## Rationale

| Concern | Webhook | Operator |
|---|---|---|
| Identity of the requester | In every request (`request.userInfo`) | **Not available.** Objects do not record who deleted them; you would need to correlate with API audit logs, which are often disabled, sampled or not readable from inside the cluster |
| Latency | Synchronous, milliseconds | Depends on watch and resync timing |
| Missed events | Only if the webhook is down (see risks) | Watch gaps: an object created and deleted between relists is never seen |
| RBAC | **None.** It never calls the API | Cluster-wide `list`/`watch` on namespaces and applications |
| Moving parts | Stateless HTTP handler | Informer caches, leader election, reconcile loop |
| Cost on large clusters | Proportional to `DELETE` calls only | Caches every Namespace and Application in memory |

The deciding factor is identity: an operator cannot know who deleted an object, and
that is the whole point of TellTale.

## Consequences and mitigations

- **Availability must never block deletions.** `failurePolicy: Ignore` is the chart default,
  with a short `timeoutSeconds` (5s). If TellTale is down, deletions proceed and that event
  is not notified. Two replicas plus a PodDisruptionBudget reduce that window.
- **Notifications are best-effort.** Delivery is asynchronous (bounded queue, per-send timeout)
  so a slow SMTP or chat endpoint never delays the admission response. Queued events are
  drained on graceful shutdown; overflow is dropped and counted in
  `telltale_notifications_total{result="dropped"}`.
- **Side effects and dry-run.** The webhook declares `sideEffects: NoneOnDryRun` and skips
  `dryRun` requests, so `kubectl delete --dry-run=server` never notifies.
- **Repeated DELETE calls.** The namespace controller sends a final `DELETE` after
  finalization (and users may repeat a delete). Requests for objects that already have a
  `deletionTimestamp` are skipped, plus an optional per-object dedup window.
- **TLS is mandatory.** The API server only calls webhooks over HTTPS. Recommended:
  cert-manager (CA injection through `cert-manager.io/inject-ca-from`) or, on OpenShift, the
  service CA operator. `hack/generate-certs.sh` is for development only. Certificates are
  reloaded from disk on rotation, without a restart.
- **OpenShift.** The image runs as a non-root arbitrary UID with a read-only root filesystem
  and no capabilities, so it works under the default `restricted-v2` SCC without a custom SCC.
- **Secrets.** Chat webhook URLs are credentials: they come from a Secret, and are never
  logged or included in error messages.

## When to revisit

- If an authoritative audit trail with guaranteed delivery is required, consume API server
  audit logs (an audit webhook backend) instead: that is the only source that is both complete
  and identity-aware, at the cost of cluster-level configuration that is not always possible
  (for example on managed control planes).
