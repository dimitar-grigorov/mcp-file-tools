FROM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
# The release this source is, e.g. --build-arg VERSION=4.7.0; "dev" turns the update check off.
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o server ./cmd/mcp-file-tools

FROM alpine:latest@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e

WORKDIR /app
COPY --from=builder /app/server ./

ENTRYPOINT ["./server"]
