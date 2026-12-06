#!/usr/bin/env python3
"""Écouteur TCP factice (C2 de lab) + mini serveur HTTP pour servir la fausse charge utile.

Utilisation (sur la machine « C2 », idéalement une 2ᵉ VM ou l'hôte) :
  python3 c2-listener.py --bind 0.0.0.0 --c2-port 8443 --http-port 8080 --payload /chemin/updater.exe

Le script :
  - sert un fichier binaire anodin sur HTTP (GET /updater.exe) pour l'étape de téléchargement ;
  - accepte une connexion TCP sur le port C2 et garde la session ouverte (pour netscan ESTABLISHED).

Aucune commande reçue n'est exécutée. Ctrl+C pour arrêter.
"""
from __future__ import annotations

import argparse
import socket
import socketserver
import threading
import time
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


def serve_http(bind: str, port: int, payload: Path) -> ThreadingHTTPServer:
    data = payload.read_bytes()

    class Handler(SimpleHTTPRequestHandler):
        def do_GET(self):  # noqa: N802
            if self.path.rstrip("/").endswith(payload.name) or self.path in ("/", f"/{payload.name}"):
                self.send_response(200)
                self.send_header("Content-Type", "application/octet-stream")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)
            else:
                self.send_error(404, "Introuvable (lab)")

        def log_message(self, fmt, *args):  # noqa: A003
            print(f"[http] {self.address_string()} - {fmt % args}")

    httpd = ThreadingHTTPServer((bind, port), Handler)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    print(f"[http] écoute sur http://{bind}:{port}/{payload.name}")
    return httpd


def serve_c2(bind: str, port: int) -> None:
    sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    sock.bind((bind, port))
    sock.listen(5)
    print(f"[c2]  écoute sur tcp://{bind}:{port} (connexions gardées ouvertes)")
    while True:
        client, addr = sock.accept()
        print(f"[c2]  connexion de {addr[0]}:{addr[1]}")
        threading.Thread(target=_hold, args=(client, addr), daemon=True).start()


def _hold(client: socket.socket, addr) -> None:
    try:
        client.sendall(b"LAB-C2-OK-TCC\n")
        while True:
            data = client.recv(4096)
            if not data:
                break
            # On ignore volontairement le contenu (pas d'exécution).
            print(f"[c2]  {addr[0]} a envoyé {len(data)} octet(s) (ignoré)")
            time.sleep(0.1)
    except OSError:
        pass
    finally:
        client.close()
        print(f"[c2]  déconnexion de {addr[0]}:{addr[1]}")


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--bind", default="0.0.0.0")
    ap.add_argument("--c2-port", type=int, default=8443)
    ap.add_argument("--http-port", type=int, default=8080)
    ap.add_argument("--payload", type=Path, default=Path("updater.exe"),
                    help="Fichier binaire anodin à servir (ex. une copie de nc.exe, ou un stub généré)")
    ap.add_argument("--no-http", action="store_true", help="N'écoute que le port C2 (payload déjà sur la victime)")
    args = ap.parse_args()

    if not args.no_http:
        if not args.payload.exists():
            # Stub PE32 minimal (MZ + padding) : suffisant pour un dumpfiles + sha256sum de lab.
            stub = b"MZ" + b"\x00" * 510 + b"LAB-PAYLOAD:TCC-IPNET\n"
            args.payload.write_bytes(stub)
            print(f"[http] stub généré : {args.payload.resolve()} ({len(stub)} octets)")
        serve_http(args.bind, args.http_port, args.payload)

    try:
        serve_c2(args.bind, args.c2_port)
    except KeyboardInterrupt:
        print("\nArrêt.")


if __name__ == "__main__":
    main()
