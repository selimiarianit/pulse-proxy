# Keep in step with go.mod. The CD workflow passes the version from go.mod, and
# the build fails if this one is older than go.mod requires.
ARG GO_VERSION=1.27.5

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/proxy ./cmd/proxy

FROM alpine:3.25
COPY --from=build /out/proxy /usr/local/bin/proxy

# Numeric, so that Kubernetes can verify runAsNonRoot.
USER 65532:65532

ENV LISTEN_ADDR=:8080
EXPOSE 8080

# The port follows LISTEN_ADDR. -Y off ignores HTTP_PROXY, which is meant for
# upstream requests.
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
	CMD wget -q -Y off -O /dev/null "http://127.0.0.1:${LISTEN_ADDR##*:}/healthz" || exit 1

ENTRYPOINT ["/usr/local/bin/proxy"]
