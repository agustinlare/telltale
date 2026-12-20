# Security policy

## Reporting a vulnerability

Please **do not open a public issue**. Report it privately through
[GitHub private vulnerability reporting](https://github.com/agustinlare/telltale/security/advisories/new).

Include the affected version, how to reproduce it and the impact you expect. You should get
a first answer within 7 days. Once a fix is released, the advisory is published with credit to
you, unless you prefer otherwise.

## Supported versions

Only the latest release receives security fixes.

## Security model

- TellTale answers every admission request with `allowed: true`. It cannot be used to deny
  operations, and its failure (with the default `failurePolicy: Ignore`) never blocks the cluster.
- It needs **no RBAC**: its ServiceAccount token is not mounted.
- Admission requests reach it only over TLS, from the API server.
- Notification credentials (SMTP password, chat webhook URLs) are read from a Secret and are
  never written to logs or error messages.
- The container runs non-root with an arbitrary UID, a read-only root filesystem, no
  capabilities and the `RuntimeDefault` seccomp profile, on a distroless base image.
- Notifications contain usernames and group names, which may be personal data in your
  jurisdiction. Choose destinations accordingly.
