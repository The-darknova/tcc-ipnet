# Reverse proxy — tcc-ipnet sur VPS partagé

Le lab écoute en HTTP interne sur `:8080` avec `BASE_PATH=/tcc-ipnet`.
WebSocket : `/tcc-ipnet/api/ws`.

## docker run (recommandé)

```bash
docker run -d --name tcc-ipnet \
  --read-only --tmpfs /tmp:size=64m \
  -v tcc-ipnet-data:/data \
  -e BASE_PATH=/tcc-ipnet \
  -e ADMIN_TOKEN='…secret…' \
  --memory=1g --cpus=1 \
  --security-opt no-new-privileges:true --cap-drop ALL \
  --user 65532:65532 \
  -p 127.0.0.1:8080:8080 \
  tcc-ipnet:latest
```

## nginx

```nginx
location /tcc-ipnet/ {
  proxy_pass http://127.0.0.1:8080;
  proxy_http_version 1.1;
  proxy_set_header Host $host;
  proxy_set_header Upgrade $http_upgrade;
  proxy_set_header Connection $connection_upgrade;
  proxy_read_timeout 3600s;
}
map $http_upgrade $connection_upgrade { default upgrade; '' close; }
```

## Caddy

```caddy
handle_path /tcc-ipnet/* {
  reverse_proxy 127.0.0.1:8080
}
# Remarque : si handle_path retire le préfixe, préférez plutôt :
handle /tcc-ipnet* {
  reverse_proxy 127.0.0.1:8080
}
```

## Traefik

```yaml
labels:
  - traefik.enable=true
  - traefik.http.routers.tcc.rule=PathPrefix(`/tcc-ipnet`)
  - traefik.http.services.tcc.loadbalancer.server.port=8080
```
