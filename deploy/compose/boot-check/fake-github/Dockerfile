# syntax=docker/dockerfile:1
# The boot check's fake GitHub API (spec 0003, AC-3). Tests only; never on a real host.
FROM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
ENV CGO_ENABLED=0 GOFLAGS=-trimpath GOWORK=off
WORKDIR /src
COPY go.mod main.go ./
RUN go build -ldflags="-s -w" -o /out/fake-github .

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/fake-github /app/
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/fake-github"]
