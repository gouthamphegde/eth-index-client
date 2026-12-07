# syntax=docker/dockerfile:1
# Multi-stage build for the indexer binary. The runtime image is a small
# Alpine base running as a non-root user; migrations are embedded in the
# binary, so `indexer migrate up` works from the same image.

FROM golang:1.25-alpine AS build
WORKDIR /src
ARG VERSION=v0.0.0-dev
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/indexer ./cmd/indexer

FROM alpine:3.22
# CA roots for TLS to RPC providers, taken from the build image so the runtime
# stage needs no package download.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN adduser -D -H -u 10001 indexer
COPY --from=build /out/indexer /usr/local/bin/indexer
USER indexer
EXPOSE 8080
ENTRYPOINT ["indexer"]
