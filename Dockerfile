# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
WORKDIR /src

RUN apk add --no-cache ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/unbound_exporter .

FROM alpine:3.24

RUN apk add --no-cache ca-certificates \
    && addgroup -g 65532 nonroot \
    && adduser -u 65532 -G nonroot -D -H -s /sbin/nologin nonroot

COPY --from=build /out/unbound_exporter /unbound_exporter

LABEL org.opencontainers.image.title="unbound-exporter" \
      org.opencontainers.image.source="https://github.com/zzhkhyl/unbound-exporter" \
      org.opencontainers.image.licenses="Apache-2.0"

USER nonroot:nonroot
EXPOSE 9167
ENTRYPOINT ["/unbound_exporter"]
