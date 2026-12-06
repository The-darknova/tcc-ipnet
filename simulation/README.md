# simulation/

Scripts **bénins** pour fabriquer le dump mémoire du lab **tcc-ipnet**
(*Nordik Logistics : de l'attaque à la résilience*).

| Fichier | Rôle |
|---|---|
| `ioc.json` | Valeurs à synchroniser avec `content/flags.json` |
| `c2-listener.py` | Faux serveur C2 (HTTP + TCP) — exige un `--payload` valide |
| `payload-stub.cs` | Charge utile TCP bénigne (devient `updater.exe`) |
| `parent-spawn.cs` | Lance un enfant en forçant le PID parent |
| `kubectl-stub.cs` | Faux `kubectl.exe`, reste vivant pour le dump |
| `01-stage.ps1` | AppData + charge utile + clé Run + document leurre |
| `02-run-chain.ps1` | PowerShell `EncodedCommand` → updater → C2 |
| `03-inject.ps1` | Injection bénigne (NOP + bannière) dans notepad |
| `04-capture.ps1` | Capture WinPmem (administrateur) |
| `05-k8s-artifact.ps1` | kubeconfig factice + processus kubectl |
| `pilote-console.py` | Pilote la console libvirt (send-key + screenshot) |

**Ordre :** `c2-listener.py` → compilez les stubs → `01` → `03` → `02` → `05` → `04`.

## Points à connaître avant de lancer

- `c2-listener.py` **doit** recevoir `--payload /chemin/updater.exe`. Sans ce
  fichier il fabrique un faux `MZ` de 534 octets qui n'est pas un PE valide :
  Windows affiche alors « Application 16 bits non prise en charge » et cette
  boîte modale bloque toute la frappe.
- Compilez `payload-stub.cs` **après** avoir tué un ancien `updater.exe`
  (`taskkill /f /im updater.exe`), sinon `csc.exe` échoue en **CS0016**.
- Un enfant lancé via `parent-spawn.exe` meurt dès que l'appel rend la main.
  Pour qu'un processus soit présent au moment du dump, utilisez
  `start "" /b powershell …`.
- Sur une VM sans SSH/RDP (c'est le cas de `ratz`), passez par
  `pilote-console.py` : l'écran de veille bloque `send-key`, donc
  commencez par `--reveiller`.

Guide détaillé (réseau, KVM, capture, cache) : `docs/build-the-dump.md`.
