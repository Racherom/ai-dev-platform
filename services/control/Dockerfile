# syntax=docker/dockerfile:1
# The control image (spec 0003, Images). The build context is the repo root:
#   docker build -f services/control/Dockerfile .
# Base images match ModularPlatform's pins (catalog/modules/renderer/Dockerfile).

FROM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
ENV CGO_ENABLED=0 GOFLAGS=-trimpath GOWORK=off
WORKDIR /src/services/control
COPY services/control/go.mod services/control/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY services/control/ ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -ldflags="-s -w" -o /out/control ./cmd/control && \
    mkdir -p /out/workspace/.git

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/control /app/
# fresh adp-workspace and adp-gitdir volumes copy these folders, so they start owned by nonroot (65532)
COPY --from=build --chown=65532:65532 /out/workspace /var/lib/adp/workspace
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/control"]
