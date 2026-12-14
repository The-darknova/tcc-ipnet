# tcc-ipnet

**Nordik Logistics : de l'attaque à la résilience**

> **MasterClass Cybersécurité « De l'attaque à la résilience »**  
> Tech Campus Clubs (TCC) IPNET · Samedi 19 décembre 2026 · Hôtel Mirambeau, Lomé  
> **Séquence 2 — Blue Team**
>
> Ce scénario peut être livré de deux façons, selon le public (60 étudiants,
> professionnels IT et décideurs) :
>
> - **démonstration Blue Team commentée en direct + Q&R** ;
> - **lab guidé de 40 minutes**, en équipes.

Lab SOC autonome : investigation mémoire (Volatility) → pivot Kubernetes simulé →
confinement → politique Kyverno. Le même scénario se rejoue à volonté, et chaque
équipe travaille dans un état isolé.

Un seul binaire Go, un seul conteneur, un seul port. Le lab ne dépend d'aucun
service externe — ni base de données, ni cluster, ni Redis. Tout ce qui tourne à
l'exécution est **simulé**, sauf le dump mémoire, qui est une vraie capture
Windows (`evidence/memory.elf`, 8,1 Go).

Ce dépôt est aussi un exemple : l'architecture (terminal à liste blanche, état
par équipe, preuves servies depuis un cache) se réutilise pour construire
d'autres scénarios d'investigation.

> **Langues.** Le contenu pédagogique est en français (questions, indices,
> preuves, interface). Les identifiants techniques restent en anglais : routes
> `/api/…`, variables d'environnement, cibles Make, sorties `kubectl` et
> Kyverno, noms MITRE ATT&CK, options CLI de `tools/hash_flags.py`.

---

## Le scénario

Une PME fictive, **Nordik Logistics**. Le pare-feu remonte des connexions
sortantes inhabituelles depuis un poste de comptabilité ; l'utilisateur dit
« avoir juste ouvert une facture ». Un dump mémoire du poste a été capturé.

Le parcours noté tient en trois actes :

| Acte | Durée | Ce qu'on y fait |
|---|---|---|
| 1 — L'attaque | 12 min | 4 questions : `v windows.pstree`, `cmdline`, `netscan`, `envars` |
| 2 — Pivot cloud | 10 min | journal d'audit k8s, alertes Falco, `kubectl` simulé |
| 3 — Réponse → Résilience | 12 min | 3 actions de confinement, puis une politique Kyverno |

Le barème vit dans `content/flags.json` → `parametres` : 100 pts par étape,
indices à 15 puis 25, deux essais gratuits puis −5 par erreur, plancher à 20.
Le confinement rapporte 50 pts par action, la résilience jusqu'à 200. Score
maximal **1150** avec le vrai CLI Kyverno (1130 si le CLI est absent et que le
score devient heuristique).

- **Fil conducteur : l'IA en cybersécurité.** Le scénario illustre les deux
  faces du thème de la MasterClass : l'IA côté attaquant (leurre de phishing,
  script obfusqué) et l'IA comme assistante de l'analyste SOC, toujours sous
  vérification humaine. Détail dans `docs/scenario.md`.

Pour le déroulé détaillé, les réponses et le débrief, voir
`docs/scenario.md` et `docs/answer-key.md`.

---

## Comment ça marche

```
Navigateur (web/)
   │  HTTP + WebSocket
   ▼
Serveur Go (cmd/server → internal/api)
   ├── scoring    vérifie les réponses par empreinte SHA-256, calcule le barème
   ├── state      équipes + cluster simulé, persisté dans state.json
   ├── terminal   interpréteur à liste blanche (aucun shell système)
   │     ├── volcache   sert les sorties Volatility pré-enregistrées
   │     └── kubectl    cluster simulé, isolé par équipe
   └── kyverno    exécute le CLI Kyverno sur la politique de l'équipe
```

Trois idées portent l'ensemble.

**Le terminal n'exécute rien.** `internal/terminal/shell.go` implémente à la
main `ls`, `cat`, `grep`, `jq`, `base64`, `iconv`, `decodeb64`, `v`/`vol`,
`kubectl`, `echo`, `sha256sum`. Une commande inconnue est refusée. C'est ce qui
permet d'exposer un semblant de shell sans jamais donner accès à l'hôte.

**Les preuves sont un cache.** `v windows.pstree` ne lance pas Volatility : il
lit le fichier correspondant dans `content/evidence/vol-cache/index.json`. Le
dump réel sert une fois à générer ce cache (voir `docs/build-the-dump.md`), puis
l'exécution est un simple accès disque. C'est pourquoi une vingtaine d'équipes
simultanées ne coûtent quasiment pas de CPU.

**Chaque équipe a son propre état.** Le cluster simulé (pods, secrets, politiques
réseau, jeton) est dupliqué à l'inscription. Supprimer le pod d'une équipe ne
touche pas celui de sa voisine.

---

## Contenu du dépôt

```text
tcc-ipnet/
├── README.md                 ← vous y êtes
├── Dockerfile                ← build golang → kyverno → distroless
├── .dockerignore             ← exclut evidence/ (8,1 Go) du contexte de build
├── docker-compose.yml        ← démo locale uniquement
├── .env.example              ← variables disponibles
├── Makefile                  ← build / test / run / loadtest / hash / zip
├── cmd/server                ← entrée Go
├── internal/
│   ├── api/                  ← routes HTTP + WebSocket
│   ├── config/               ← variables d'environnement
│   ├── state/                ← équipes, codes, cluster simulé
│   ├── terminal/             ← interpréteur à liste blanche
│   ├── volcache/             ← cache Volatility
│   ├── kubectl/              ← cluster simulé
│   ├── kyverno/              ← évaluation des politiques
│   └── scoring/              ← empreintes et barème
├── web/                      ← interface + console /admin
├── content/
│   ├── flags.json            ← réponses et barème (côté serveur uniquement)
│   ├── steps.json            ← questions, indices, ATT&CK
│   ├── evidence/             ← vol-cache servi, audit k8s, Falco, manifestes
│   └── policies/             ← modèle Kyverno + manifeste d'attaque
├── simulation/               ← scripts bénins pour fabriquer le dump
├── evidence/                 ← dump réel (non versionné)
├── docs/
│   ├── scenario.md           ← histoire, 3 actes, débrief, ATT&CK
│   ├── build-the-dump.md     ← fabriquer le dump (dont KVM)
│   ├── answer-key.md         ← corrigé
│   └── presenter-checklist.md ← déroulé d'une session
├── deploy/
│   ├── production.md         ← déploiement pas à pas
│   └── reverse-proxy.md      ← extraits nginx / Caddy / Traefik
└── tools/                    ← hash_flags, gen_vol_cache, loadtest, ws_smoke, make_zip
```

**Non versionné** (`.gitignore`) : `evidence/*` (le dump), `.env`, `data/`,
`bin/`, `*.zip`. En revanche `content/evidence/` **est** versionné : c'est la
preuve réellement servie, et elle est assez petite (~404 Ko) pour tenir dans le
dépôt.

---

## Démarrage local

```bash
# 1. construire le binaire
CGO_ENABLED=0 go build -o bin/tcc-ipnet ./cmd/server

# 2. lancer
mkdir -p data
ADMIN_TOKEN=dev BASE_PATH=/tcc-ipnet DATA_DIR=./data CONTENT_DIR=./content \
  KYVERNO_BIN=./bin/kyverno LISTEN=:8080 ./bin/tcc-ipnet
```

- Interface : <http://127.0.0.1:8080/tcc-ipnet/>
- Administration : <http://127.0.0.1:8080/tcc-ipnet/admin> (jeton `dev`)

Sans CLI Kyverno (`KYVERNO_BIN` absent), le score de résilience devient
heuristique sur le YAML — suffisant pour développer, pas pour noter.

Équivalents : `make run`, ou `docker compose up --build`.

### Utiliser un autre dump

Le dépôt est livré avec le cache d'une capture existante. Pour repartir d'un
autre dump :

```bash
EVIDENCE=./evidence/mon-dump.elf ./tools/gen_vol_cache.sh
python3 tools/hash_flags.py --verify a1-3 "IP:PORT"
python3 tools/hash_flags.py --new-salt
```

`gen_vol_cache.sh` réécrit `content/evidence/vol-cache/` ; `--new-salt`
régénère le sel qui sert à calculer les empreintes de réponses. Le détail de la
fabrication du dump (VM Windows, faux C2, scripts) est dans
`docs/build-the-dump.md`.

---

## Déploiement en production

Guide complet et testé : **`deploy/production.md`**. Résumé :

```bash
# 1. vérifier la cohérence Go (sinon le build échoue)
grep '^go ' go.mod                      # go 1.27.3
grep 'FROM golang' Dockerfile           # golang:1.27-bookworm

# 2. régler les réponses et le sel AVANT le build
python3 tools/hash_flags.py --verify a1-1 "powershell.exe"
python3 tools/hash_flags.py --new-salt

# 3. construire (image finale ~234 Mo)
docker build -t tcc-ipnet:1.0.0 .

# 4. lancer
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

# 5. vérifier
curl -s localhost:8080/tcc-ipnet/api/health
# {"ok":true,"projet":"tcc-ipnet"}
```

### Trois pièges qui coûtent une soirée

1. **Version de Go.** `go.mod` (`1.27.3`) et le `FROM golang:X.Y` du Dockerfile
   doivent être compatibles. Un compilateur plus ancien échoue dès
   `go mod download` : `go.mod requires go >= 1.27.3 (running go 1.22.12)`.
2. **`.dockerignore`.** Sans lui, les 8,1 Go de `evidence/` partent dans le
   contexte de build à chaque fois.
3. **WebSocket derrière le proxy.** Il faut `proxy_http_version 1.1`,
   `Upgrade`, `Connection`, **et** `proxy_read_timeout 3600s` — la valeur par
   défaut (60 s) coupe le terminal. Avec Caddy, utilisez `handle`, pas
   `handle_path` (qui retire le préfixe `/tcc-ipnet` attendu par le serveur).

### Variables d'environnement

| Variable | Défaut | Rôle |
|---|---|---|
| `LISTEN` | `:8080` | adresse d'écoute |
| `BASE_PATH` | `/tcc-ipnet` | préfixe d'URL (doit correspondre au proxy) |
| `DATA_DIR` | `/data` | où écrire `state.json` (volume) |
| `CONTENT_DIR` | `content` | `flags.json`, `steps.json`, preuves |
| `ADMIN_TOKEN` | `changez-moi` | jeton des routes `/api/admin/*` — **à changer** |
| `KYVERNO_BIN` | `kyverno` | CLI Kyverno (dans l'image : `/app/kyverno`) |
| `SESSION_TTL_HOURS` | `12` | durée de session |
| `MAX_TEAMS` | `0` | nombre maximal d'équipes (`0` = illimité) |
| `VOL_REAL` | `0` | `1` = Volatility réel (hors image livrée) |
| `EVIDENCE_FILE` | *(vide)* | chemin passé tel quel à `vol -f`, si `VOL_REAL=1` |
| `VOL_WORKERS` | `1` | concurrence `vol` en mode réel |

`.env` n'est pas lu par le binaire. Docker Compose l'utilise seulement pour
`ADMIN_TOKEN`, `BASE_PATH`, `BIND_ADDR` et `PORT`. Un seul code d'accès est
partagé par toutes les équipes ; le nom d'équipe distingue les sessions.

### API

Routes HTTP, préfixées par `BASE_PATH` :

| Route | Rôle |
|---|---|
| `GET /api/health` | sonde de vie (`{"ok":true}`) |
| `GET /api/config` | config publique : textes, IOC, **empreintes seulement** |
| `POST /api/join` | inscription d'une équipe (`code`, `nom`) |
| `GET /api/team?code=…` | état de l'équipe |
| `POST /api/answer` | soumission d'une réponse (`code`, `etape`, `reponse`) |
| `POST /api/hint` | révéler un indice (`code`, `etape`) |
| `POST /api/contain` | confinement (`action` : `revoke`, `delete-pod`, `netpol`) |
| `POST /api/policy` | évaluer une politique Kyverno (`code`, `yaml`) |
| `GET /api/leaderboard` | classement |
| `WS /api/ws?code=…` | terminal (WebSocket) |
| `/api/admin/*` | `codes` (le code d'accès unique), `reset`, `replay`, `leaderboard` — exigent `X-Admin-Token` |

---

## Sécurité

- **Pas de vrai cluster** : `kubectl` et l'état sont simulés par équipe.
- **Console à liste blanche** : aucune commande système n'est exécutée.
- **Conteneur** : non-root (`65532`), rootfs en lecture seule, `cap_drop ALL`,
  `no-new-privileges`, 1 CPU / 1 Go. Image distroless (pas de shell).
- **Réponses** : `content/flags.json` reste côté serveur ; le client ne reçoit
  que des empreintes SHA-256 via `/api/config`.
- **Dump** : `evidence/memory.elf` n'est ni dans l'image, ni servi par HTTP.
- **Réseau** : publier sur `127.0.0.1` uniquement ; le proxy termine le TLS.

Contrôles rapides :

```bash
curl -s localhost:8080/tcc-ipnet/api/config | grep -c 'compta-backup'      # 0
curl -s -o /dev/null -w '%{http_code}\n' \
  localhost:8080/tcc-ipnet/api/admin/codes                                # 403
```

---

## Crédit

Kit conçu par **[@The-darknova](https://github.com/The-darknova)**.

Les IOC livrés (`11.0.0.231`, `11.0.0.180`, `compta-backup`, …) correspondent au
dump fourni et à l'environnement KVM local ; pour un autre dump, réalignez
`content/flags.json` puis relancez `tools/hash_flags.py`.

---

## Licence

Ce dépôt est publié sous **licence MIT** (voir [`LICENSE`](LICENSE)). Étudiants
et participants peuvent librement l'utiliser, le modifier, l'adapter et le
partager, y compris pour leurs propres scénarios, à condition de conserver la
mention de copyright et le texte de la licence.
