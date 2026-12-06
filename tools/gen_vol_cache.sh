#!/usr/bin/env bash
# Génère content/evidence/vol-cache/ à partir d'un vrai dump mémoire.
# À lancer sur une machine d'analyse (avec Volatility 3 installé), pas sur le serveur.
# Utilisation : EVIDENCE=./evidence/memory.elf ./tools/gen_vol_cache.sh
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/content/evidence/vol-cache"
EVIDENCE="${EVIDENCE:?définir EVIDENCE=/chemin/vers/dump.elf}"
mkdir -p "$OUT"
plugins=(windows.info windows.pstree windows.cmdline windows.netscan windows.envars)
for p in "${plugins[@]}"; do
  echo "== $p"
  vol -q -f "$EVIDENCE" "$p" > "$OUT/${p}.txt"
done
python3 - <<PY
import json, pathlib
out = pathlib.Path("$OUT")
idx = {p: f"{p}.txt" for p in ["windows.info","windows.pstree","windows.pslist","windows.cmdline","windows.netscan","windows.envars"]}
idx["windows.pslist"] = "windows.pstree.txt"
(out/"index.json").write_text(json.dumps(idx, indent=2))
print("index.json écrit — relisez les sorties et alignez content/flags.json")
PY
