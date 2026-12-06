# Déploiement en production — tcc-ipnet

Guide pas à pas, testé sur Docker 29.10.1. Chaque étape indique **pourquoi** elle
existe. Tout ce qui suit suppose un VPS Linux avec Docker et un nom de domaine
pointant dessus.

> **Résumé** : une seule image, un seul conteneur, un seul port. Le lab ne
> dépend d'aucun service externe — pas de base de données, pas de cluster, pas
> de Redis. Le seul état persisté est `state.json` dans le volume `/data`.

---

## Étape 0 — Prérequis

Sur le VPS :

```bash
docker --version        # >= 24
docker compose version  # optionnel, utile en local seulement
```

Le conteneur tourne en **non-root, rootfs en lecture seule**, avec
`cap_drop: ALL`. Rien d'autre n'est nécessaire sur l'hôte.

---

## Étape 1 — Récupérer le code et vérifier la version de Go

```bash
git clone <dépôt> tcc-ipnet && cd tcc-ipnet
grep '^go ' go.mod          # doit afficher : go 1.27.3
grep 'FROM golang' Dockerfile
```

Les deux **doivent être compatibles** : le tag `golang:X.Y` du Dockerfile doit
être ≥ la version de `go.mod`. Depuis Go 1.21, un compilateur plus ancien
échoue dès `go mod download` avec :

```
go: go.mod requires go >= 1.27.3 (running go 1.22.12; GOTOOLCHAIN=local)
```

Le Dockerfile livré utilise `golang:1.27-bookworm`. Si vous montez `go.mod`,
montez le Dockerfile en même temps.

**Ne construisez pas sur le VPS si vous pouvez éviter** : le build télécharge
Go puis le CLI Kyverno (~2 min). Construisez ailleurs et poussez l'image sur un
registre.

---

## Étape 2 — Régler les réponses et le sel (avant le build)

```bash
python3 tools/hash_flags.py --verify a1-1 "powershell.exe"
python3 tools/hash_flags.py --verify a1-3 "11.0.0.180:8443"
python3 tools/hash_flags.py --new-salt
```

`--new-salt` réécrit le champ `sel` de `content/flags.json`. Les empreintes
sont calculées **à la volée** par le serveur au démarrage, donc changer le sel
ne demande pas de régénérer autre chose — mais `content/` est **copié dans
l'image** : un changement de sel après le build exige un rebuild.

`--verify` est un simple contrôle : il recalcule `sha256(sel|etape|reponse)`
et le compare aux réponses acceptées. Il ne modifie rien.

> Le sel livré se termine par `CHANGEZ-MOI`. `hash_flags.py` vous le signale.
> Un sel réel empêche un étudiant de calculer les empreintes hors ligne.

---

## Étape 3 — Vérifier le contexte de build

```bash
cat .dockerignore
du -sh evidence content
```

`.dockerignore` exclut `evidence/` (8,1 Go de dump) du contexte. Sans lui,
`docker build .` envoie tout le dump au démon à chaque build — lent, et sur
certains hôtes cela échoue en `no space left on device` sur `/var/lib/docker`.

`content/evidence/vol-cache/` (~404 Ko) **doit** rester inclus : c'est la seule
preuve réellement servie en production.

---

## Étape 4 — Construire l'image

```bash
docker build -t tcc-ipnet:1.0.0 .
```

Trois étages :

| Étage | Rôle |
|---|---|
| `golang:1.27-bookworm` | compile le binaire statique (`CGO_ENABLED=0`) |
| `debian:bookworm-slim` | télécharge le CLI Kyverno 1.13.4 épinglé |
| `distroless/static:nonroot` | image finale : binaire + Kyverno + `web/` + `content/` |

L'image finale pèse **~234 Mo**, sans shell, sans gestionnaire de paquets.
Vérification :

```bash
docker images tcc-ipnet:1.0.0
docker run --rm --entrypoint /app/kyverno tcc-ipnet:1.0.0 version
```

---

## Étape 5 — Choisir le mode de preuves

**Mode production : cache.**

```bash
-e VOL_REAL=0        # ou omis, c'est la valeur par défaut
```

`internal/volcache` sert le fichier correspondant depuis
`content/evidence/vol-cache/index.json`. Quatre commandes consultent le cache
(`windows.pstree`, `windows.cmdline`, `windows.netscan`, `windows.envars`),
plus `windows.info`, avec des alias (`windows.pslist` → `pstree`). Aucun CPU
consommé, aucune concurrence à gérer : 20 équipes simultanées coûtent rien.

**`VOL_REAL=1` ne fonctionne pas dans cette image.** L'image distroless ne
contient ni Python ni le binaire `vol`, et le dump n'est pas copié dedans. En
production, gardez `VOL_REAL=0` — c'est le mode pour lequel le lab est conçu.

Si vous voulez malgré tout du Volatility vivant, il faut une image séparée avec
Python + `volatility3` et le dump monté en volume, puis pointer `EVIDENCE_FILE`
dessus. Ce n'est pas ce que livre le Dockerfile actuel.

---

## Étape 6 — Lancer le conteneur

```bash
export ADMIN_TOKEN="$(openssl rand -hex 32)"

docker run -d --name tcc-ipnet --restart unless-stopped \
  --read-only --tmpfs /tmp:size=64m \
  -v tcc-ipnet-data:/data \
  -e BASE_PATH=/tcc-ipnet \
  -e ADMIN_TOKEN="$ADMIN_TOKEN" \
  --memory=1g --cpus=1 \
  --security-opt no-new-privileges:true --cap-drop ALL \
  --user 65532:65532 \
  -p 127.0.0.1:8080:8080 \
  tcc-ipnet:1.0.0
```

Pourquoi chaque option :

| Option | Raison |
|---|---|
| `--read-only` | le rootfs n'est jamais écrit ; seul `/data` et `/tmp` le sont |
| `--tmpfs /tmp:size=64m` | zone temporaire du CLI Kyverno (politiques évaluées) |
| `-v tcc-ipnet-data:/data` | persiste `state.json` : codes d'équipe, scores |
| `-p 127.0.0.1:8080` | **ne jamais publier sur `0.0.0.0`** : le proxy termine TLS |
| `--user 65532:65532` | l'utilisateur `nonroot` de distroless |
| `--cap-drop ALL` | rien n'est requis ; le binaire n'ouvre aucun port privilégié |

Vérification immédiate :

```bash
curl -s localhost:8080/tcc-ipnet/api/health
# {"ok":true,"projet":"tcc-ipnet"}
docker logs tcc-ipnet
# tcc-ipnet écoute sur :8080 (BASE_PATH="/tcc-ipnet")
```

Le premier `state.json` contient 20 codes d'équipe. Pour en émettre d'autres,
`POST /tcc-ipnet/api/admin/codes` avec `{"n":10}` et l'en-tête `X-Admin-Token`,
ou le bouton **Ajouter des codes** de la console. Rien ne plafonne le nombre
d'équipes.

---

## Étape 7 — Reverse proxy (le WebSocket est le piège)

Le terminal étudiant est un **WebSocket**. Un proxy mal configuré affiche la
page mais laisse le terminal vide. nginx :

```nginx
map $http_upgrade $connection_upgrade { default upgrade; '' close; }

server {
  listen 443 ssl http2;
  server_name lab.example.org;

  location /tcc-ipnet/ {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection $connection_upgrade;
    proxy_read_timeout 3600s;   # sinon le terminal meurt après 60 s d'inactivité
  }
}
```

Les trois lignes indispensables : `proxy_http_version 1.1`, `Upgrade`,
`Connection`. Le `proxy_read_timeout 3600s` n'est pas cosmétique : la valeur par
défaut (60 s) coupe la session pendant que l'équipe réfléchit.

`BASE_PATH` doit correspondre au préfixe de l'URL. Si vous servez à la racine,
mettez `BASE_PATH=""` et adaptez le `location`.

Caddy (plus simple, gère le WebSocket seul) :

```caddy
lab.example.org {
  handle /tcc-ipnet/* {
    reverse_proxy 127.0.0.1:8080
  }
}
```

> **Attention avec `handle_path`** : il retire le préfixe avant de transmettre,
> alors que le serveur l'attend. Utilisez `handle` (sans `path`).

---

## Étape 8 — Vérifier de bout en bout, à travers le proxy

Ne testez pas seulement `/api/health` : testez le WebSocket.

```bash
curl -s https://lab.example.org/tcc-ipnet/api/health
```

Puis dans un navigateur, sur `https://lab.example.org/tcc-ipnet/` : saisir un
code, rejoindre, et taper `help` dans le terminal. Si `help` répond, le
WebSocket passe. S'il ne se passe rien, le proxy est en cause, pas l'application.

Test complet en une commande, côté hôte :

```bash
CODE=$(curl -s -H "X-Admin-Token: $ADMIN_TOKEN" \
  localhost:8080/tcc-ipnet/api/admin/codes | python3 -c 'import json,sys;print(json.load(sys.stdin)["codes"][0])')
curl -s -X POST -H 'Content-Type: application/json' \
  -d "{\"code\":\"$CODE\",\"nom\":\"Recette\"}" localhost:8080/tcc-ipnet/api/join
```

---

## Étape 9 — Sauvegarde et remise à zéro

L'état vit dans un volume :

```bash
docker run --rm -v tcc-ipnet-data:/data -v "$PWD":/out alpine \
  tar czf /out/state-$(date +%F).tgz -C /data .
```

Entre deux groupes, pas besoin de redémarrer le conteneur : la console
formateur (`/tcc-ipnet/admin`) a un bouton **Réinitialisation complète** qui
régénère les codes et efface les équipes.

Après une mise à jour d'image :

```bash
docker stop tcc-ipnet && docker rm tcc-ipnet
# relancer l'étape 6 avec le nouveau tag ; le volume est conservé
```

---

## Étape 10 — Contrôles de sécurité avant le jour J

```bash
# 1. les réponses ne sont jamais servies
curl -s localhost:8080/tcc-ipnet/api/config | grep -c 'compta-backup'   # 0 attendu

# 2. la console formateur exige le jeton
curl -s -o /dev/null -w '%{http_code}\n' localhost:8080/tcc-ipnet/api/admin/codes   # 403

# 3. l'image ne contient ni shell ni dump
docker run --rm --entrypoint /app/tcc-ipnet tcc-ipnet:1.0.0 --help 2>&1 | head -2
docker run --rm tcc-ipnet:1.0.0 ls /app 2>&1 | head -3   # doit échouer : pas de shell
```

Ce qui est vérifié : `content/flags.json` reste côté serveur, le client ne
reçoit que des empreintes SHA-256 ; les routes `/api/admin/*` comparent
`X-Admin-Token` ; le dump `evidence/memory.elf` n'est pas dans l'image.

---

## Récapitulatif

| # | Action | Piège |
|---|---|---|
| 1 | `go.mod` ↔ Dockerfile | versions Go incompatibles = build mort |
| 2 | `--new-salt` | à faire **avant** le build |
| 3 | `.dockerignore` | sans lui, 8,1 Go dans le contexte |
| 4 | `docker build` | image finale ~234 Mo |
| 5 | `VOL_REAL=0` | `VOL_REAL=1` ne marche pas dans cette image |
| 6 | `docker run` | publier sur `127.0.0.1`, pas `0.0.0.0` |
| 7 | proxy | `proxy_http_version 1.1` + `Upgrade` + `read_timeout 3600s` |
| 8 | recette | tester `help` dans le terminal, pas juste `/api/health` |
| 9 | sauvegarde | volume `tcc-ipnet-data` |
| 10 | sécurité | `/api/config` ne doit jamais contenir une réponse |
