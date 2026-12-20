# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/telltale ./cmd/telltale

# distroless/static ships CA certificates and tzdata, no shell, no package manager.
# The binary is world-executable and writes nothing to disk, so it runs under the
# arbitrary UID that OpenShift's restricted-v2 SCC assigns, and with readOnlyRootFilesystem.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/telltale /telltale
USER 65532:65532
EXPOSE 8443
ENTRYPOINT ["/telltale"]
