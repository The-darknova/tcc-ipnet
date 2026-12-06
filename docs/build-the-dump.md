# Construire le dump mémoire (formateur) — tcc-ipnet

Guide **complet** pour fabriquer votre dump Windows contenant les IOC du lab *Nordik Logistics : de l'attaque à la résilience* (poste + artefacts Kubernetes en mémoire).

> **Règle d'or :** aucun malware réel. Les scripts de `simulation/` sont bénins (stub, connexion TCP vers un serveur d'écoute local, injection non exécutée, kubeconfig factice). Travaillez sur un réseau **isolé**.

---

## 1. Architecture recommandée

```text
┌──────────────────────────┐     réseau isolé    ┌──────────────────────────┐
│  VM « victime »          │◄───────────────────►│  VM « C2 »               │
│  Windows 10 22H2         │   11.0.0.0/24       │  Debian 13 (trixie)      │
│  ratz · 11.0.0.231       │   (Priv0/libvirt)   │  mdfk-zeus · 11.0.0.180  │
│  · PowerShell + .NET     │                     │  · c2-listener.py        │
│  · kubectl.exe           │                     │  · sert updater.exe      │
│  · scripts simulation/   │                     │  · écoute TCP 8443       │
└──────────────────────────┘                     └──────────────────────────┘
         │
         │ memory.raw (dump KVM ou WinPmem)
         ▼
┌──────────────────────────┐
│  Machine formateur       │
│  evidence/memory.raw     │
│  tools/gen_vol_cache.sh  │
│  content/flags.json      │
│  docker build tcc-ipnet  │
└──────────────────────────┘
```

### Réseau

- Utilisez un réseau **host-only / isolé** : VirtualBox « host-only », VMware « vmnet host-only », ou un réseau libvirt **sans `<forward>`**.
- Sur l'installation KVM locale, ce réseau s'appelle **`Priv0`** (`virbr2`, `11.0.0.1/24`, DHCP `11.0.0.128-254`). Il n'a **aucune** règle de NAT : pas d'accès Internet depuis les invités.
- Adresses du lab :
  - Victime : **`11.0.0.231`** (VM `ratz`)
  - C2 : **`11.0.0.180`** (VM `mdfk-zeus`) ← doit correspondre à `content/flags.json` et `simulation/ioc.json`
  - API Kubernetes (fictive) : `11.0.0.240:6443`
- **Pas de NAT vers Internet** pendant la simulation (téléchargez WinPmem et `kubectl.exe` *avant*).
- Prenez un snapshot « propre » avant de commencer (voir § 2.4).

### VM victime

- Windows 10 64-bit, **2–4 Go RAM** suffisent (un dump plus petit = cache plus léger). Sur l'installation locale, `ratz` a 8 Go : prévoyez ~8 Go de disque pour le dump.
- Compte local **`ratz`**. Sur la VM locale, ce compte **n'a pas de mot de passe** : activez-en un avant d'ouvrir quoi que ce soit au réseau.
- **Microsoft Office n'est pas installé** sur la VM locale. La chaîne observée est **`explorer.exe` → `cmd.exe` → `powershell.exe`** : `content/flags.json` porte donc `PARENT = cmd.exe` (l'enfant noté est `powershell.exe`). Si vous installez Word et lancez la macro depuis Word, repassez `PARENT` à `winword.exe` et relancez `tools/hash_flags.py`.
- Désactivez Windows Defender *temporairement* seulement si vos stubs sont mis en quarantaine ; réactivez après la capture.
- Outils requis : PowerShell 5.1, .NET Framework 4.x (`csc.exe`), WinPmem **ou** l'accès hyperviseur, `kubectl.exe` (binaire officiel inoffensif).

---

## 2. Avec QEMU/KVM (installation locale)

Cette section décrit l'environnement réel : deux invités libvirt sur `Priv0`.

### 2.1 État des invités

| Invité | Rôle | OS | IP | Accès |
|---|---|---|---|---|
| `ratz` | victime | Windows 10 22H2 | `11.0.0.231` | console SPICE (`127.0.0.1:5901`) |
| `mdfk-zeus` | C2 | Debian 13 trixie | `11.0.0.180` | SSH `debian` |

Vérifications préalables :

```bash
virsh -c qemu:///system list --all
virsh -c qemu:///system net-dhcp-leases Priv0   # confirme 11.0.0.231 et 11.0.0.180
ip neigh show dev virbr2                         # les deux MAC doivent être REACHABLE
```

### 2.2 Points de blocage connus sur cette installation

1. **Pare-feu de Windows.** `ratz` ne répond ni au ping ni au TCP entrant : c'est le pare-feu Defender par défaut, pas une panne. Pour autoriser le POSTE C2 → victime et un accès d'administration, ouvrez les flux nécessaires dans une invite **administrateur** de la victime :

   ```powershell
   New-NetFirewallRule -DisplayName "LAB C2 8443" -Direction Inbound -Protocol TCP -LocalPort 8443 -Action Allow
   New-NetFirewallRule -DisplayName "LAB staging 8080" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow
   ```

   (Le flux utile va de la victime **vers** le C2 ; ces règles ne servent que si vous voulez joindre la victime depuis le C2.)

2. **UFW sur `mdfk-zeus`.** L'hôte C2 n'autorise que `22`, `13389` et `8080`. Le port C2 **`8443` est filtré** : `c2-listener.py` écoute mais rien ne passe. Ouvrez-le une fois :

   ```bash
   sudo ufw allow 8443/tcp comment 'lab tcc-ipnet C2'
   ```

   Variante sans toucher à UFW : lancez le listener sur `8080` (`--c2-port 8080`) et laissez `8443` au TCP brut.

3. **Comptes Docker.** Sur `mdfk-zeus`, `debian` n'est pas dans le groupe `docker` : préfixez par `sudo -n docker ...` (ou `sudo -n docker compose ...`).

4. **`mdfk-zeus` n'est pas une machine jetable.** Elle héberge une pile de trading MT5 (services `mt5-node@`, `xrdp`, `zeus-web`, conteneur TimescaleDB). Le lab n'ajoute qu'un processus Python d'écoute (bénin), mais préférez une VM Debian dédiée si vous voulez zéro risque.

### 2.3 Démarrer le faux C2

Sur `mdfk-zeus` (en tant que `debian`), depuis un clone du dépôt :

```bash
sudo ufw allow 8443/tcp comment 'lab tcc-ipnet C2'     # une seule fois
cd ~/tcc-ipnet
python3 simulation/c2-listener.py --bind 0.0.0.0 --c2-port 8443 --http-port 8080 \
  --payload ~/updater.exe
```

Vérification depuis l'**hôte** :

```bash
timeout 2 bash -c 'exec 3<>/dev/tcp/11.0.0.180/8443' && echo "8443 joignable"
timeout 2 bash -c 'exec 3<>/dev/tcp/11.0.0.180/8080' && echo "8080 joignable"
```

Les deux doivent répondre. Si `8443` échoue alors que `8080` fonctionne, c'est UFW (point 2.2.2).

### 2.4 Snapshot « propre » de la victime

`ratz` n'a **aucun snapshot** aujourd'hui. Créez-en un avant toute manipulation :

```bash
virsh -c qemu:///system snapshot-create-as ratz \
  --name lab-propre --description "Windows 10 vierge, avant simulation" --atomic
virsh -c qemu:///system snapshot-list ratz
```

Pour revenir en arrière après une session :

```bash
virsh -c qemu:///system snapshot-revert ratz --snapshotname lab-propre
```

Sur `mdfk-zeus`, des snapshots existent déjà (`base-os`, `clean-phase1`, `clean-phase2`) : ne les utilisez pas pour le lab, ils correspondent à l'état de la pile MT5.

### 2.5 Exécuter la simulation dans la victime

La VM n'expose ni SSH, ni WinRM, ni RDP : travaillez dans la **console SPICE** (`virt-viewer --connect qemu:///system ratz`, ou `remote-viewer spice://127.0.0.1:5901`).

Pour automatiser la frappe, `simulation/pilote-console.py` pilote la console par
`virsh send-key` :

```bash
python3 simulation/pilote-console.py --reveiller          # obligatoire d'abord
python3 simulation/pilote-console.py --shot /tmp/vm.png   # contrôle visuel
python3 simulation/pilote-console.py --cmd "hostname"     # tape puis Entrée
```

> L'écran de veille de l'invité bloque `send-key` sans erreur : commencez
> toujours par `--reveiller`. De même, une fenêtre au premier plan (Notepad,
> boîte « Enregistrer sous ») avale la frappe — vérifiez la capture avant de
> conclure à une panne. Tapez des commandes **courtes** : déposez un script en
> HTTP depuis l'hôte et lancez-le d'une seule ligne.

Copiez le dossier `simulation/` dans la VM (partage de dossier SPICE, ou
`curl` depuis l'hôte sur `Priv0`), puis, **en tant que `ratz`, sans élévation** :

```powershell
cd simulation

# A. Décor : dossier, stub, clé Run (11.0.0.180:8443), faux document
.\01-stage.ps1
# → notez le HASH8 affiché (utile au débrief)

# B. Injection bénigne dans notepad (région RWX — contexte du dump)
.\03-inject.ps1

# C. Chaîne explorer → cmd → PowerShell EncodedCommand → updater → C2
.\02-run-chain.ps1

# D. Artefact Kubernetes (kubeconfig 11.0.0.240 + processus kubectl)
.\05-k8s-artifact.ps1
```

Les valeurs par défaut des scripts correspondent déjà à `Priv0` : `-C2Ip 11.0.0.180`, `-C2Port 8443`, `-HttpPort 8080`, `-ParentExe explorer.exe`. En pratique, `powershell.exe` est lancé depuis une console : son parent est `cmd.exe`. Pour forcer un parent Word (si Office est installé) :

```powershell
.\02-run-chain.ps1 -ParentExe WINWORD.EXE
# puis content/flags.json → iocs.PARENT = "winword.exe"
```

### 2.6 Checklist avant capture

| Contrôle | Attendu |
|---|---|
| Parent | `cmd.exe` (chaîne `explorer.exe` → `cmd.exe` → `powershell.exe`) ; `WINWORD.EXE` si Office installé |
| PowerShell enfant | `powershell.exe` (filiation via `parent-spawn` si possible) |
| Charge utile | `updater.exe` + `ESTABLISHED` vers `11.0.0.180:8443` |
| Notepad injecté | Ouvert |
| Clé Run | `OfficeSyncHelper` |
| kubectl | Processus vivant + `C:\Users\ratz\.kube\config` présent |

Contrôle rapide depuis la victime :

```powershell
Test-NetConnection 11.0.0.180 -Port 8443
Get-Process powershell,updater,kubectl,notepad -ErrorAction SilentlyContinue |
  Select-Object Id,ProcessName,StartTime
```

### 2.7 Capturer la mémoire

**Option A — dump libvirt (recommandé sur KVM).** À lancer depuis l'**hôte** ; la VM reste en marche.

```bash
cd /home/danny/allprojects/tcc-ipnet
out="evidence/ratz-$(date +%Y%m%d).elf"
virsh -c qemu:///system dump ratz "$out" --memory-only --format elf
sudo chown "$USER": "$out"      # libvirt crée le fichier en root:root 0600
ls -lh "$out"
```

Comportements vérifiés sur cette installation :

- `--format raw` est **refusé** ; les formats acceptés sont `elf`, `kdump-zlib`, `kdump-lzo`, `kdump-snappy`, `win-dmp`. Utilisez `elf`.
- La taille du dump suit la RAM de l'invité : ~**8,6 Go** pour 8 Go de RAM. Vérifiez l'espace libre (`df -h .`) avant.
- **Ne pré-créez pas le fichier.** Si la destination existe déjà (même vide, via `mktemp`), libvirt échoue avec `Permission denied` parce qu'il bascule sur l'utilisateur `qemu` avant d'ouvrir le chemin. Laissez libvirt créer le fichier, puis reprenez-en la propriété avec `chown` : c'est ce qui rend le dump lisible par `vol`.
- Sans le `chown`, le fichier reste `root:root` en `0600` et l'analyse exige `sudo`.

**Option B — WinPmem dans la victime.** Voir § 3.4.

### 2.8 Générer le cache Volatility

Sur l'hôte :

```bash
EVIDENCE=./evidence/ratz-$(date +%Y%m%d).elf ./tools/gen_vol_cache.sh
```

Volatility 3 n'est pas installé sur cette machine ; installez-le avant (`pipx install volatility3` ou `pip install volatility3` dans un venv). Le script appelle `vol -q -f <dump> <plugin>` pour `windows.info|pstree|cmdline|netscan|envars`.

Puis alignez `content/flags.json` avec ce que le dump montre réellement :

```bash
python3 tools/hash_flags.py --verify a1-3 "11.0.0.180:8443"
python3 tools/hash_flags.py --verify a1-1 "powershell.exe"
python3 tools/hash_flags.py --new-salt
python3 tools/hash_flags.py --answer-key
```

> **Attention :** si vous régénérez le cache depuis un vrai dump, remplacez les preuves fabriquées. Elles sont livrées cohérentes entre elles (`ratz`, `11.0.0.231`, C2 `11.0.0.180:8443`, image `registry.nordik.internal/...`) mais restent illustratives.

---

## 3. Méthode générique (hors KVM)

### 3.1 Préparer les binaires bénins (victime)

PowerShell **utilisateur** (pas administrateur), dans `simulation/` :

```powershell
$dir = Join-Path $env:APPDATA "Microsoft\Updater"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$csc = "$env:SystemRoot\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
& $csc /nologo /out:"$dir\updater.exe" payload-stub.cs
& $csc /nologo /out:parent-spawn.exe parent-spawn.cs
```

Vérifiez : `updater.exe` présent ; `parent-spawn.exe` présent.

### 3.2 Démarrer le faux C2

```bash
# Sur la machine C2 (11.0.0.180) :
python3 simulation/c2-listener.py --bind 0.0.0.0 --c2-port 8443 --http-port 8080
```

Test depuis la victime : `Test-NetConnection 11.0.0.180 -Port 8443` et `http://11.0.0.180:8080/updater.exe`.

### 3.3 Enchaînement sur la victime

Identique à § 2.5 (les scripts portent les bonnes valeurs par défaut).

### 3.4 Capture mémoire

**Option A — WinPmem (recommandé hors KVM)**

1. Téléchargez [WinPmem](https://github.com/Velocidex/WinPmem/releases) (`winpmem_mini_x64.exe`).
2. PowerShell **Administrateur** :

```powershell
.\04-capture.ps1 -WinpmemPath .\winpmem_mini_x64.exe -OutFile $env:USERPROFILE\Desktop\memory.raw
```

3. Copiez `memory.raw` vers `evidence/memory.raw` sur la machine formateur.

**Option B — Snapshot d'hyperviseur**

- **VMware :** suspendre → récupérer le `.vmem` → copier comme `evidence/memory.raw` (Volatility 3 l'accepte souvent tel quel).
- **VirtualBox :** `VBoxManage debugvm "NomVM" dumpvmcore --filename memory.elf` — validez avec `vol -f … windows.info`.
- **KVM :** voir § 2.7.

---

## 4. Vérifier les réponses

Checklist manuelle (ou via un `vol` local) :

```bash
vol -f evidence/memory.elf windows.info          # NTBuildLab
vol -f evidence/memory.elf windows.pstree        # explorer → powershell
vol -f evidence/memory.elf windows.cmdline       # EncodedCommand / updater
vol -f evidence/memory.elf windows.netscan       # 11.0.0.180:8443 ESTABLISHED
vol -f evidence/memory.elf windows.envars        # KUBECONFIG / 11.0.0.240
# + fichiers memory-artifacts régénérés depuis le dump
```

Puis :

```bash
python3 tools/hash_flags.py --new-salt
python3 tools/hash_flags.py --verify a1-3 "11.0.0.180:8443"
python3 tools/hash_flags.py --answer-key
```

Le serveur Go charge `content/flags.json` au démarrage (empreintes calculées à la volée). Les étudiants ne voient que des empreintes via `/api/config`.

`VOL_REAL=1` sur le conteneur reste optionnel et limité (`VOL_WORKERS=1`) : en production pédagogique, préférez le **cache**.

---

## 5. Sécurité & éthique

- Réseau isolé (`Priv0` n'a ni NAT ni <forward>) ; stubs jamais exécutés comme shellcode (`03-inject.ps1` n'appelle pas `CreateRemoteThread`).
- Le compte `ratz` n'a pas de mot de passe sur la VM locale : ne l'exposez pas au-delà de `Priv0`.
- Ne versionnez pas `evidence/*.elf` ni `evidence/memory.raw` (le `.gitignore` les exclut déjà).
- Ne distribuez pas `content/flags.json` hors canal formateur (le client ne reçoit que des empreintes).
- Rappelez : techniques = détection / défense.

---

## 6. Plan B — dumps publics

Si vous ne pouvez pas construire de dump à temps :

- [MemLabs](https://github.com/stuxnet999/MemLabs) pour l'acte 1 — **réécrivez** questions et `content/flags.json` en conséquence.
- Gardez l'évidence cloud fournie (`k8s-audit.jsonl`, `falco-alerts.json`, manifestes) pour les actes 2–3.
- Vérifiez chaque plugin Volatility 3 (certains comptes rendus visent Volatility 2).
