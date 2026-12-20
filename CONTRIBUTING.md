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

1. Move *Unreleased* entries in `CHANGELOG.md` to the new version.
2. Bump `version` and `appVersion` in `charts/telltale/Chart.yaml`.
3. Tag `vX.Y.Z` and push the image `ghcr.io/agustinlare/telltale:X.Y.Z`.
