# Registry prefix: CI points it at a Docker Hub mirror when docker.io is
# rate-limiting shared runner IPs; local builds default to Docker Hub.
ARG REG=docker.io/library

# ---- build ----
FROM --platform=$BUILDPLATFORM ${REG}/golang:1.22-alpine AS build
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=linux GOARCH="${TARGETARCH:-$(go env GOARCH)}" go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/ls-ssh ./cmd/ls-ssh

# ---- runtime ----
FROM ${REG}/alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 -s /sbin/nologin lsssh && mkdir -p /data && chown 10001:10001 /data
COPY --from=build /out/ls-ssh /usr/local/bin/ls-ssh
USER 10001:10001
ENV LS_SSH_DATA=/data \
    LS_SSH_ADDR=0.0.0.0:8420 \
    LS_SSH_MODE=docker \
    LS_SSH_LOCAL_HOST=host.docker.internal
VOLUME ["/data"]
EXPOSE 8420
HEALTHCHECK --interval=30s --timeout=4s --start-period=5s CMD wget -qO- http://127.0.0.1:8420/healthz >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/ls-ssh"]
