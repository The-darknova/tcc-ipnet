# Checklist formateur — tcc-ipnet

## La veille

- [ ] Dump construit (`docs/build-the-dump.md`) avec chaîne poste + `05-k8s-artifact.ps1`
- [ ] `tools/gen_vol_cache.sh` exécuté ; sorties relues
- [ ] `content/flags.json` aligné + `python3 tools/hash_flags.py --new-salt`
- [ ] `--verify` sur 2–3 réponses (a1-1, a1-3, a1-4)
- [ ] Image Docker buildée ; `ADMIN_TOKEN` fort (≠ `changez-moi`)
- [ ] Reverse proxy + `BASE_PATH=/tcc-ipnet` + WebSocket testés (`deploy/reverse-proxy.md`)
- [ ] Parcours solo complet (join → actes 1–3 → Kyverno → fin)
- [ ] Code d'accès projeté (admin → Afficher le code)
- [ ] Corrigé `docs/answer-key.md` hors de vue des étudiants
- [ ] Trame de débrief lue (`docs/scenario.md` §6)

## Jour J (−15 min)

- [ ] Conteneur up ; `GET /tcc-ipnet/api/health` → `ok`
- [ ] Administration : réinitialisation si besoin ; `/tcc-ipnet/dashboard` ouvert sur le projecteur (bouton Projeter)
- [ ] Intro 3 min : thème *résilience*, pas de pentest libre ; une instance partagée
- [ ] Donner le code d'accès unique ; chaque équipe choisit son nom

## Pendant le lab

- [ ] Aider sur `decodeb64` / Base64 UTF-16LE sans donner la réponse
- [ ] Rappeler l'ordre IR : pod → jeton → netpol → Kyverno
- [ ] Surveiller le classement admin

## Finale (3 min)

- [ ] Bouton **Rejouer l'attaque** ; commenter les scores de résilience
- [ ] Frise ATT&CK + messages clés
- [ ] Réinitialiser le conteneur pour le groupe suivant si besoin
