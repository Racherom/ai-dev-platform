# syntax=docker/dockerfile:1
# The runner image (spec 0003, Images). The build context is the repo root:
#   docker build -f services/runner/Dockerfile .
# Base images match ModularPlatform's pins (catalog/modules/renderer/Dockerfile).

FROM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
ENV CGO_ENABLED=0 GOFLAGS=-trimpath GOWORK=off
WORKDIR /src/services/runner
COPY services/runner/go.mod services/runner/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY services/runner/ ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -ldflags="-s -w" -o /out/runner ./cmd/runner && \
    mkdir -p /out/run-logs

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/runner /app/
# a fresh run-logs volume copies this folder, so it starts owned by nonroot (65532)
COPY --from=build --chown=65532:65532 /out/run-logs /var/lib/adp/run-logs
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/runner"]
