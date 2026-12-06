# Corrigé formateur — tcc-ipnet

> **Ne pas distribuer aux étudiants.**  
> Valeurs fictives : alignez sur votre dump (`docs/build-the-dump.md`) puis `python3 tools/hash_flags.py --answer-key`.

## Réponses notées

| Étape | Réponse(s) acceptée(s) | Outil | ATT&CK |
|---|---|---|---|
| a1-1 | `powershell.exe` · `powershell` | `v windows.pstree` | T1566.001 · T1059.001 |
| a1-2 | `updater.exe` | `v windows.cmdline` + `decodeb64` | T1027 · T1105 |
| a1-3 | `11.0.0.180:8443` | `v windows.netscan` | T1095 · T1571 |
| a1-4 | `compta-backup` | `v windows.envars` / kubeconfig | T1552 · T1550.001 |
| a2-1 | `node-exporter-sync` | `kubectl get pods` / audit | T1610 |
| a2-2 | `registry.nordik.internal/tools/xmrig-lab:3.2` · `xmrig-lab:3.2` | describe / Falco | T1204.003 |
| a2-3 | `Privileged Container Launched` | `falco-alerts.json` | T1611 |
| a2-4 | `nordik-postgres-uri` | audit / logs pod | T1552.007 |
| a3-1 | auto `TOKEN_REVOKED` | suppression du secret du jeton / bouton | M1026 |
| a3-2 | auto `POD_DELETED` | delete pod / bouton | — |
| a3-3 | auto `NETPOL_APPLIED` | apply NetworkPolicy / bouton | M1037 |
| a3-4 | score Kyverno (modèle ≈ 200) | éditeur + CLI | admission |

## Contexte dump (non noté, utile au débrief)

| Élément | Valeur fictive |
|---|---|
| Build | `19041` (`BuildLabEx`) — `CurrentBuild` vaut 19045 |
| Injection | `notepad.exe` (malfind) |
| Persistance Run | `OfficeSyncHelper` |

## Scoring (rappel)

- 100 pts / étape manuelle (indices 15+25, 2 essais gratuits puis −5, plancher 20)
- Confinement : `pointsContenant` (défaut 50) par action auto
- Résilience Kyverno : jusqu'à 200
- Bonus temps : voir `content/flags.json` → `parametres`

## Admin

- Codes d'équipe, réinitialisation et rejeu : `/tcc-ipnet/admin` (en-tête `X-Admin-Token`)
