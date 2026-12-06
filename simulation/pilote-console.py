#!/usr/bin/env python3
"""Pilote la console d'une VM libvirt via `virsh send-key` et `virsh screenshot`.

Sert à préparer la VM victime du lab tcc-ipnet quand elle n'expose ni SSH,
ni WinRM, ni RDP (c'est le cas de `ratz`). Chaque caractère est envoyé par
`send-key` ; les captures servent de contrôle visuel.

Limites connues, à garder en tête :
  - si l'écran de l'invité est en veille, `send-key` n'a aucun effet :
    envoyer `KEY_LEFTCTRL KEY_LEFTALT KEY_DELETE` pour le réveiller ;
  - une fenêtre au premier plan (Notepad, boîte « Enregistrer sous ») avale
    la frappe : vérifier la capture avant de conclure à une panne ;
  - la frappe est lente (~12 ms/caractère) : préférer un script déposé par
    HTTP et une seule commande courte, plutôt qu'une longue ligne tapée.

Utilisation :
  python3 simulation/pilote-console.py --cmd "hostname"
  python3 simulation/pilote-console.py --shot /tmp/vm.png
  python3 simulation/pilote-console.py "texte à taper"

Options :
  --dom <nom>   domaine libvirt (défaut : ratz, ou $LAB_DOM)
  --uri <uri>   URI libvirt (défaut : qemu:///system, ou $LAB_URI)
"""
import os
import subprocess
import sys
import time

DOM = os.environ.get("LAB_DOM", "ratz")
URI = os.environ.get("LAB_URI", "qemu:///system")

# send-key utilise les noms KEY_<nom> de QEMU ; table pour l'ASCII courant.
SIMPLE = {c: f"KEY_{c.upper()}" for c in "abcdefghijklmnopqrstuvwxyz0123456789"}
SIMPLE.update({
    " ": "KEY_SPACE", ".": "KEY_DOT", ",": "KEY_COMMA", "/": "KEY_SLASH",
    "-": "KEY_MINUS", "=": "KEY_EQUAL", ";": "KEY_SEMICOLON",
    "'": "KEY_APOSTROPHE", "[": "KEY_LEFTBRACE", "]": "KEY_RIGHTBRACE",
    "\\": "KEY_BACKSLASH", "`": "KEY_GRAVE", "~": "KEY_GRAVE",
})
SHIFT = {
    ":": "KEY_SEMICOLON", "_": "KEY_MINUS", "!": "KEY_1", "@": "KEY_2",
    "#": "KEY_3", "$": "KEY_4", "%": "KEY_5", "^": "KEY_6", "&": "KEY_7",
    "*": "KEY_8", "(": "KEY_9", ")": "KEY_0", "+": "KEY_EQUAL",
    '"': "KEY_APOSTROPHE", "<": "KEY_COMMA", ">": "KEY_DOT",
    "?": "KEY_SLASH", "|": "KEY_BACKSLASH", "{": "KEY_LEFTBRACE",
    "}": "KEY_RIGHTBRACE",
}


def virsh(*args, timeout=30):
    return subprocess.run(["virsh", "-c", URI, *args],
                          capture_output=True, text=True, timeout=timeout)


def keys(*noms, pause=0.012):
    virsh("send-key", DOM, *noms)
    time.sleep(pause)


def type_text(texte, pause=0.012):
    """Tape une chaîne caractère par caractère."""
    for ch in texte:
        if ch.isupper() and ch.lower() in SIMPLE:
            keys("KEY_LEFTSHIFT", SIMPLE[ch.lower()], pause=pause)
        elif ch in SIMPLE:
            keys(SIMPLE[ch], pause=pause)
        elif ch in SHIFT:
            keys("KEY_LEFTSHIFT", SHIFT[ch], pause=pause)
        else:
            raise ValueError(f"caractère non géré par le mappage : {ch!r}")


def press(*noms, pause=0.4):
    keys(*noms, pause=pause)


def run(cmd, attente=1.5):
    """Tape une commande puis Entrée, et attend `attente` secondes."""
    type_text(cmd)
    time.sleep(0.15)
    press("KEY_ENTER", pause=attente)


def reveiller():
    """Réveille l'affichage de l'invité (l'écran de veille bloque send-key)."""
    press("KEY_LEFTCTRL", "KEY_LEFTALT", "KEY_DELETE", pause=1.5)


def screenshot(chemin):
    r = virsh("screenshot", DOM, chemin)
    return r.returncode == 0 and "saved" in (r.stdout + r.stderr).lower()


def _main(argv):
    global DOM, URI
    args = list(argv)
    for i, a in enumerate(args):
        if a == "--dom" and i + 1 < len(args):
            DOM = args[i + 1]
            del args[i:i + 2]
            break
    for i, a in enumerate(args):
        if a == "--uri" and i + 1 < len(args):
            URI = args[i + 1]
            del args[i:i + 2]
            break

    if not args:
        print(__doc__.strip())
        return 1
    if args[0] == "--cmd":
        run(" ".join(args[1:]))
    elif args[0] == "--shot":
        print("ok" if screenshot(args[1]) else "échec")
    elif args[0] == "--reveiller":
        reveiller()
        print("réveil envoyé")
    else:
        type_text(" ".join(args))
    return 0


if __name__ == "__main__":
    sys.exit(_main(sys.argv[1:]))
