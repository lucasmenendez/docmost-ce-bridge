# syntax=docker/dockerfile:1
ARG GO_VERSION=1.27.4

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION} AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=dev
ARG COMMIT=unknown

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    set -eu; \
    export CGO_ENABLED=0; \
    export GOOS="${TARGETOS}" GOARCH="${TARGETARCH}"; \
    export GOAMD64=v1 GOARM64=v8.0; \
    if [ "${TARGETARCH}" = "arm" ]; then export GOARM="${TARGETVARIANT#v}"; fi; \
    if [ "${TARGETARCH}" = "386" ]; then export GO386=softfloat; fi; \
    go build -trimpath -buildvcs=false \
        -ldflags="-s -w \
            -X github.com/lucasmenendez/docmost-ce-bridge/internal/version.Version=${VERSION} \
            -X github.com/lucasmenendez/docmost-ce-bridge/internal/version.Commit=${COMMIT}" \
        -o /out/docmost-bridge ./cmd/docmost-bridge

FROM scratch
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/docmost-bridge /docmost-bridge
USER 65532:65532
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/docmost-bridge", "healthcheck"]
ENTRYPOINT ["/docmost-bridge"]
CMD ["serve"]
