# Scénario — Nordik Logistics : de l'attaque à la résilience

> **MasterClass Cybersécurité « De l'attaque à la résilience »**  
> **Organisation :** Tech Campus Clubs (TCC) IPNET · **Date :** samedi 19 décembre 2026  
> **Lieu :** Hôtel Mirambeau, Lomé · **Séquence 2 — Blue Team**
>
> **Public :** mixte, environ 60 personnes (étudiants, professionnels IT, décideurs).  
> **Deux formats de livraison :**
> - **démonstration Blue Team commentée en direct + Q&R** — le formateur déroule les trois actes, sans prérequis technique pour le public ;
> - **lab guidé de 40 minutes** — les équipes suivent le parcours noté décrit ci-dessous.

Lab **tcc-ipnet** pour étudiants débutants en cybersécurité (SOC / DFIR / cloud native).

**Durée cible :** 40 min (fenêtre 30–45) · **Équipes :** jusqu'à 20 · **Instance :** unique partagée  
**Plateforme :** binaire Go `tcc-ipnet` (page web + terminal restreint + console formateur)

> Les valeurs marquées **VALEUR FICTIVE** sont inventées mais cohérentes. Après construction de **votre** dump (`docs/build-the-dump.md`), alignez `content/flags.json` puis lancez `python3 tools/hash_flags.py --new-salt`.

---

## 1. Histoire

**Entreprise :** Nordik Logistics (PME de transport, ~120 salariés)  
**Poste :** `ratz` (`11.0.0.231`) · utilisateur `ratz` (comptabilité)  
**Ticket :** `INC-2026-1042` · priorité P2  
**Thème de la présentation :** *de l'attaque à la résilience*

Le pare-feu NDR a remonté des connexions sortantes inhabituelles depuis le poste de la compta. L'utilisateur dit « avoir juste ouvert une facture ». L'équipe de réponse à incident a isolé le poste et capturé sa **mémoire vive**. Les étudiants, analystes N1, doivent :

1. reconstituer l'attaque sur le poste (Volatility) ;
2. suivre le **pivot cloud** via un jeton Kubernetes trouvé en mémoire ;
3. **contenir** puis **durcir** (NetworkPolicy + Kyverno) pour qu'une attaque rejouée échoue.

### Chaîne d'attaque (fiction complète)

1. E-mail de phishing avec `Facture_Octobre_2026.docm` (macro simulée).
2. Le script déposé ouvre un `cmd.exe` qui lance `powershell.exe` en `-WindowStyle Hidden -EncodedCommand` (Base64 / UTF-16LE).
3. Le script télécharge `updater.exe` depuis `http://11.0.0.180:8080/updater.exe` vers `%APPDATA%\Microsoft\Updater\`, puis l'exécute.
4. `updater.exe` ouvre une connexion TCP vers le C2 `11.0.0.180:8443` (VM `mdfk-zeus`).
5. (Contexte dump) injection bénigne dans `notepad.exe` + persistance `OfficeSyncHelper` (Run) — utiles pour le débrief, non notées dans le parcours 40 min.
6. Un `kubectl.exe` tourne encore : kubeconfig / envars exposent le SA **`compta-backup`** et l'API `https://11.0.0.240:6443`.
7. Avec ce jeton, l'attaquant crée le pod privilégié **`node-exporter-sync`** (image faux miner), monte `hostPath: /`, lit le secret **`nordik-postgres-uri`**.
8. Falco alerte (`Privileged Container Launched`, hostPath, lecture `/host/etc/shadow`).

### IOC du lab (réseau Priv0)

| Élément | Valeur | À remplacer ? |
|---|---|---|
| Poste / IP victime | `ratz` / `11.0.0.231` | Oui — nom d'hôte et DHCP libvirt |
| Utilisateur | `ratz` | Oui — compte Windows de la VM |
| Build Windows | `19045` | Oui — `windows.info` / `NTBuildLab` (non noté) |
| Document | `Facture_Octobre_2026.docm` | Optionnel |
| Parent / suspect | `cmd.exe` → `powershell.exe` (chaîne `explorer.exe` → `cmd.exe` → `powershell.exe`) | Office absent : le shell est lancé depuis une console |
| Charge utile | `updater.exe` | Si vous changez le nom |
| C2 | `11.0.0.180:8443` | Oui — `windows.netscan` (mdfk-zeus) |
| Run | `OfficeSyncHelper` | Si autre nom |
| K8S API | `https://11.0.0.240:6443` | Oui — kubeconfig en mémoire |
| K8S SA | `compta-backup` | Oui |
| Pod / image | `node-exporter-sync` / `registry.nordik.internal/tools/xmrig-lab:3.2` | Alignés sur audit/Falco fournis |
| Secret | `nordik-postgres-uri` | Idem |
| Règle Falco | `Privileged Container Launched` | Idem |

### Fil conducteur : l'IA en cybersécurité

Le thème transversal de la MasterClass est l'IA. Ce scénario permet de le
toucher du doigt des deux côtés, sans rien ajouter au parcours noté.

**Côté offensif.** Le leurre de phishing (la fausse facture) et la commande
PowerShell en `-EncodedCommand` sont exactement ce qu'un attaquant produit
aujourd'hui en quelques secondes avec une IA générative : un e-mail
convaincant, sans faute, adapté à la cible, et un script obfusqué puis
ré-obfusqué à volonté pour échapper aux signatures.

**Côté défensif (SOC).** Pendant l'investigation, une IA peut assister
l'analyste :

- **trier** les alertes et résumer un ticket ;
- **décoder** et expliquer une charge utile obfusquée ;
- **rédiger** des requêtes `jq` sur le journal d'audit ou les alertes Falco ;
- **corréler** des signaux issus de sources différentes (mémoire, réseau, cluster).

Elle a aussi des limites réelles : **hallucinations** sur les IOC (adresse,
nom de fichier ou technique ATT&CK inventés), **faux positifs**, et
**confidentialité des logs** (ne pas coller des journaux sensibles dans un
service externe). La **vérification par l'analyste humain reste obligatoire** :
tout IOC proposé par une IA se confirme dans les preuves avant d'être retenu.

**Ouverture.** Cette double lecture prépare le **Talk Panel** de la MasterClass :
*« L'IA, arme de l'attaquant ou bouclier du défenseur ? »*

---

## 2. Objectifs pédagogiques

1. Utiliser Volatility 3 (`pstree`, `cmdline`, `netscan`, `envars`) sur un dump Windows.
2. Décoder une commande PowerShell obfuscquée (Base64 / UTF-16LE).
3. Identifier un C2 et un jeton cloud resté en mémoire.
4. Lire des logs d'audit Kubernetes et des alertes Falco au vrai format.
5. Contenir (suppression du pod, révocation du jeton, NetworkPolicy) sur un cluster simulé.
6. Écrire une politique Kyverno et comprendre admission vs détection runtime.
7. Mapper le parcours sur **MITRE ATT&CK** (Enterprise + Containers).

---

## 3. Minutage (40 min)

| Phase | Durée | Contenu |
|---|---|---|
| Intro | 3 min | Ticket, code d'accès, terminal |
| Acte 1 — Attaque | 12 min | 4 questions Volatility (+ jeton k8s) |
| Acte 2 — Pivot cloud | 10 min | Audit + Falco + kubectl simulé |
| Acte 3 — Réponse → résilience | 12 min | Confinement + Kyverno |
| Finale | 3 min | Rejeu formateur + classement |

Variante 30 min : indices 1 pré-révélés sur l'acte 1 ; confinement via les boutons de l'interface uniquement.

---

## 4. Les étapes (parcours noté)

Convention terminal lab :

```text
v <plugin>          → Volatility (sortie en cache, instantanée)
kubectl …           → cluster simulé (état isolé par équipe)
cat / grep / jq     → fichiers sous /evidence
decodeb64           → décode la cmdline PowerShell du lab
```

Les sorties ci-dessous sont **illustratives**. PID / offsets varient selon votre dump ; le cache livré dans `content/evidence/vol-cache/` correspond aux valeurs fictives.

### Acte 1 — L'attaque (mémoire)

#### a1-1 — Processus suspect

- **Question :** Quel enfant suspect `cmd.exe` a-t-il lancé ?  
- **Commande :** `v windows.pstree`  
- **Sortie illustrative :**
  ```text
  *** 2268 4592  cmd.exe
  **** 3576 2268 powershell.exe
  ```
- **Réponse :** `powershell.exe`  
- **Indices :** (1) repérez `cmd.exe` ; (2) un shell qui en lance un autre, masqué = anormal.  
- **Débrief :** T1566.001 / T1059.001 — signature EDR « processus utilisateur → shell ».  
- **ATT&CK :** T1566.001 · T1059.001

#### a1-2 — Charge utile téléchargée

- **Question :** Après décodage de `-EncodedCommand`, quel fichier est téléchargé ?  
- **Commandes :** `v windows.cmdline` puis `decodeb64`  
- **Réponse :** `updater.exe`  
- **Débrief :** Base64 UTF-16LE (T1027) + Ingress Tool Transfer (T1105).  
- **ATT&CK :** T1027 · T1105 · T1059.001

#### a1-3 — Canal C2

- **Question :** Connexion `ESTABLISHED` de la charge utile — format `ip:port` ?  
- **Commande :** `v windows.netscan`  
- **Sortie illustrative :** `11.0.0.231:49712 → 11.0.0.180:8443 ESTABLISHED updater.exe`  
- **Réponse :** `11.0.0.180:8443`  
- **Débrief :** C2 sur le réseau isolé `Priv0` ; bloquer le flux et chasser dans les logs.  
- **ATT&CK :** T1095 · T1571

#### a1-4 — Token Kubernetes en mémoire

- **Question :** Nom du compte de service dans le kubeconfig / envars ?  
- **Commandes :** `v windows.envars` · `cat memory-artifacts/kubeconfig-fragment.txt`  
- **Réponse :** `compta-backup`  
- **Débrief :** Credentials cloud sur poste utilisateur (T1552 / T1550.001) — pont vers l'acte 2.  
- **ATT&CK :** T1552 · T1078.004 · T1550.001

---

### Acte 2 — Pivot cloud native

#### a2-1 — Pod malveillant

- **Commande :** `kubectl get pods -n finance` ou `grep create k8s-audit.jsonl`  
- **Réponse :** `node-exporter-sync`  
- **ATT&CK :** T1610 (Deploy Container)

#### a2-2 — Image malveillante

- **Commande :** `kubectl describe pod node-exporter-sync -n finance` / Falco  
- **Réponse :** `registry.nordik.internal/tools/xmrig-lab:3.2` (accepte aussi `xmrig-lab:3.2`)  
- **ATT&CK :** T1204.003

#### a2-3 — Alerte Falco

- **Commande :** `cat falco-alerts.json` ou `jq .[].rule falco-alerts.json`  
- **Réponse :** `Privileged Container Launched`  
- **Débrief :** runtime detection ≠ admission control.  
- **ATT&CK :** T1611 · Privilege Escalation

#### a2-4 — Secret exfiltré

- **Commande :** `grep secrets k8s-audit.jsonl` / `kubectl logs node-exporter-sync`  
- **Réponse :** `nordik-postgres-uri`  
- **ATT&CK :** T1552.007

---

### Acte 3 — Réponse → résilience

Validations **automatiques** (terminal ou boutons UI).

| Étape | Action | Commande / UI | Flag auto |
|---|---|---|---|
| a3-1 | Révoquer le token | `kubectl delete secret compta-backup-token-lab -n finance` ou bouton | `TOKEN_REVOKED` |
| a3-2 | Supprimer le pod | `kubectl delete pod node-exporter-sync -n finance` (conseillé **avant** révocation) ou bouton | `POD_DELETED` |
| a3-3 | NetworkPolicy | `cat > netpol.yaml <<'EOF' …` puis `kubectl apply -f netpol.yaml` ou bouton | `NETPOL_APPLIED` |
| a3-4 | Politique Kyverno | Éditeur web → Valider (CLI Kyverno hors cluster) | score 0–200 |

**Ordre IR conseillé :** suppression du pod → révocation du jeton → NetworkPolicy → Kyverno.

Modèle NetworkPolicy minimal : voir `content/steps.json` → `modeleNetpol`.  
Modèle Kyverno : `content/policies/template-kyverno.yaml` (deny privileged, hostPath, registres `ghcr.io/nordik-logistics/*`).

---

## 5. Mapping ATT&CK (synthèse)

| ID | Technique | Tactique | Dans l'incident |
|---|---|---|---|
| T1566.001 | Spearphishing Attachment | Accès initial | Document macro (simulé) |
| T1059.001 | PowerShell | Exécution | EncodedCommand |
| T1027 | Obfuscated Files | Évasion | Base64 |
| T1105 | Ingress Tool Transfer | C2 | updater.exe |
| T1095 / T1571 | Non-App Layer / Non-Standard Port | C2 | TCP 8443 |
| T1547.001 | Registry Run Keys | Persistance | OfficeSyncHelper *(contexte dump)* |
| T1055 | Process Injection | Évasion | notepad RWX *(contexte dump)* |
| T1552 / T1550.001 | Credentials / Access Token | Credential Access | Token SA en mémoire |
| T1610 | Deploy Container | Exécution (Containers) | Pod privilégié |
| T1611 | Escape to Host | Privilege Escalation | hostPath `/` |
| T1552.007 | Container API | Credential Access | Secret Postgres |

---

## 6. Débrief formateur (~3–5 min)

1. **Frise :** hameçonnage → PowerShell → C2 → jeton k8s → pod → secret.  
2. **Falco vs Kyverno :** détecter après coup vs bloquer à l'admission.  
3. **RBAC** du SA `compta-backup` trop large = racine du pivot.  
4. **Résilience** = empêcher la répétition (politique + registres + least privilege), pas seulement nettoyer.  
5. **Limites mémoire :** dump = photo ; coupler disque + logs.

### Messages clés

- Une capture mémoire garde processus, connexions et secrets que le disque oublie.  
- Un jeton cloud sur un poste utilisateur = pivot immédiat.  
- Admission control + runtime detection sont complémentaires.
