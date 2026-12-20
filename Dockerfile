# tcc-ipnet — un seul conteneur non privilégié
# Construction : docker build -t tcc-ipnet:latest .
# Exécution    : voir README / deploy/

FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tcc-ipnet ./cmd/server

# Kyverno CLI épinglé
FROM debian:bookworm-slim AS kyverno
ARG KYVERNO_VERSION=1.13.4
RUN apt-get update && apt-get install -y --no-install-recommends curl ca-certificates \
 && curl -fsSL -o /tmp/k.tgz "https://github.com/kyverno/kyverno/releases/download/v${KYVERNO_VERSION}/kyverno-cli_v${KYVERNO_VERSION}_linux_$(uname -m | sed 's/x86_64/x86_64/;s/aarch64/arm64/').tar.gz" \
 && tar -xzf /tmp/k.tgz -C /usr/local/bin kyverno \
 && chmod +x /usr/local/bin/kyverno

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/tcc-ipnet /app/tcc-ipnet
COPY --from=kyverno /usr/local/bin/kyverno /app/kyverno
COPY web /app/web
COPY content /app/content

ENV LISTEN=:8080 \
    BASE_PATH=/tcc-ipnet \
    DATA_DIR=/data \
    CONTENT_DIR=/app/content \
    WEB_DIR=/app/web \
    KYVERNO_BIN=/app/kyverno \
    MAX_TEAMS=20 \
    ADMIN_TOKEN=changez-moi

# Système de fichiers racine en lecture seule à l'exécution (docker run --read-only)
# Seul /data est inscriptible (volume ou tmpfs)
VOLUME ["/data"]
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/tcc-ipnet"]
