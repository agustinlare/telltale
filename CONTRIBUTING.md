# Contributing

Thanks for helping. Issues and pull requests are welcome.

## Before you open a PR

1. Open an issue first for anything bigger than a bug fix, so we can agree on the approach.
2. Keep the core rule intact: **TellTale must never block or slow down a deletion.**
   Anything on the admission path must be fast and must not fail the request.
3. Run what CI runs:

   ```bash
   make ci          # vet, golangci-lint, tests (race), build, helm lint, helm unittest
   make docker-build
   ```

4. Add or update tests:
   - New transport: a package under `internal/notifier/<name>`, implementing `notifier.Notifier`,
     with an `httptest` case in `internal/notifier/transports_test.go`, wiring in
     `cmd/telltale/main.go` and `internal/config`, a chart enum value in `values.schema.json`,
     and a README row.
   - New chart option: a case in `charts/telltale/tests/`.
5. Update `CHANGELOG.md` under *Unreleased*.

## Conventions

- Commits follow [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:`, `chore:`...).
- Logs are structured (`log/slog`). Never log webhook URLs, SMTP credentials or other secrets.
- No new dependency for something the standard library does in a few lines.
- Architecture changes get an ADR in `docs/adr/`.

## Releasing (maintainers)

One version number is used for the app, the image and the chart.

1. Move *Unreleased* entries in `CHANGELOG.md` to a new `## [X.Y.Z] - YYYY-MM-DD` section.
2. Set both `version` and `appVersion` in `charts/telltale/Chart.yaml` to `X.Y.Z`.
3. Merge to `main`, then `git tag vX.Y.Z && git push origin vX.Y.Z`.

The `Release` workflow refuses the tag if it does not match `Chart.yaml` or the CHANGELOG has no
section for it. Otherwise it runs the tests, then publishes `ghcr.io/agustinlare/telltale:X.Y.Z`
(plus `X.Y` and `latest`, for amd64 and arm64, with SBOM and provenance), the chart at
`oci://ghcr.io/agustinlare/charts/telltale`, and a GitHub release. Tags with a suffix
(`v1.0.0-rc.1`) become pre-releases.

Packages published from this public repository inherit its visibility, so they are public
without extra steps. If a package ever shows up as private (for example in a fork), change it in
its *Package settings*, or `helm install` fails pulling the image.
