# ---- build ----
FROM golang:1.22-alpine AS build
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=1.0.0
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/nacre ./cmd/nacre

# ---- runtime ----
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 -s /sbin/nologin nacre && mkdir -p /data && chown 10001:10001 /data
COPY --from=build /out/nacre /usr/local/bin/nacre
USER 10001:10001
ENV NACRE_DATA=/data \
    NACRE_ADDR=0.0.0.0:8420 \
    NACRE_MODE=docker \
    NACRE_LOCAL_HOST=host.docker.internal
VOLUME ["/data"]
EXPOSE 8420
HEALTHCHECK --interval=30s --timeout=4s --start-period=5s CMD wget -qO- http://127.0.0.1:8420/healthz >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/nacre"]
