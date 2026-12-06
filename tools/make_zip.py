#!/usr/bin/env python3
"""Crée une archive propre du dépôt pour le partage.

L'archive contient le code, la documentation, les preuves servies et le cache
Volatility — tout ce qu'il faut pour construire et lancer le lab.

Sont exclus :
  - le dump mémoire (`evidence/*.elf`, `.raw`) : plusieurs Go, et il ne sert
    qu'à générer `content/evidence/vol-cache/` (voir docs/build-the-dump.md) ;
  - les secrets et l'état local (`.env`, `state.json`) ;
  - les artefacts de build et les archives précédentes.

Usage :
  python3 tools/make_zip.py [sortie.zip]
"""
import sys
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
OUT = Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT.parent / "tcc-ipnet.zip"

# Répertoires ignorés où qu'ils soient.
SKIP_DIRS = {"bin", "data", "__pycache__", ".git", "node_modules"}

# Préfixes exclus, relatifs à la racine du dépôt.
# `evidence/` est le dump (plusieurs Go) ; `content/evidence/` est conservé.
SKIP_PREFIX = {"evidence"}

# Fichiers exclus par nom, où qu'ils soient.
SKIP_NAMES = {".env", "state.json", ".DS_Store"}

# Extensions exclues : archives et dumps mémoire.
SKIP_SUFFIX = {".zip", ".elf", ".raw", ".vmem", ".dmp"}


def doit_exclure(rel: Path) -> bool:
    if set(rel.parts) & SKIP_DIRS:
        return True
    if rel.parts and rel.parts[0] in SKIP_PREFIX:
        return True
    if rel.name in SKIP_NAMES:
        return True
    if rel.suffix.lower() in SKIP_SUFFIX:
        return True
    return False


def main() -> int:
    if OUT.exists():
        OUT.unlink()

    inclus, exclus, octets = 0, 0, 0
    with zipfile.ZipFile(OUT, "w", zipfile.ZIP_DEFLATED) as z:
        for p in sorted(ROOT.rglob("*")):
            if p.is_dir():
                continue
            rel = p.relative_to(ROOT)
            if doit_exclure(rel):
                exclus += 1
                continue
            z.write(p, Path("tcc-ipnet") / rel)
            inclus += 1
            octets += p.stat().st_size

    taille = OUT.stat().st_size
    print(f"Archive   : {OUT}")
    print(f"Fichiers  : {inclus} inclus, {exclus} exclus")
    print(f"Taille    : {taille / 1024 / 1024:.1f} Mo "
          f"({octets / 1024 / 1024:.1f} Mo avant compression)")

    # Garde-fou : l'archive ne doit contenir ni dump ni secret.
    with zipfile.ZipFile(OUT) as z:
        noms = z.namelist()
    fuites = [n for n in noms
              if n.endswith((".elf", ".raw", ".vmem", ".dmp"))
              or Path(n).name in SKIP_NAMES
              or (Path(n).parts[1:2] == ("evidence",) and not n.endswith("README.md"))]
    if fuites:
        print("ATTENTION — fichiers à ne pas distribuer :")
        for n in fuites[:10]:
            print("  ", n)
        return 1
    print("Contrôle  : aucun dump ni secret dans l'archive.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
