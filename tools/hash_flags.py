#!/usr/bin/env python3
"""Regenerate and check the answer hashes in content/flags.json.

The Go server loads this file at startup and computes every hash on the fly, so
changing the salt only requires a restart (or an image rebuild in production,
since content/ is baked into the image).

Usage:
  python3 tools/hash_flags.py --verify a1-1 "powershell.exe"
  python3 tools/hash_flags.py --new-salt
  python3 tools/hash_flags.py --answer-key
"""
import argparse, hashlib, json, re, secrets, sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
FLAGS = ROOT / "content" / "flags.json"


def normalize(s): return re.sub(r"\s+", " ", s.strip().lower())


def digest(salt, step, answer):
    return hashlib.sha256(f"{salt}|{step}|{normalize(answer)}".encode()).hexdigest()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--verify", nargs=2, metavar=("STEP", "ANSWER"),
                    help="check that ANSWER is accepted for STEP")
    ap.add_argument("--new-salt", action="store_true",
                    help="generate a fresh salt and write it to flags.json")
    ap.add_argument("--answer-key", action="store_true",
                    help="print a Markdown table of the accepted answers")
    args = ap.parse_args()

    data = json.loads(FLAGS.read_text(encoding="utf-8"))

    if args.new_salt:
        data["sel"] = secrets.token_hex(12)
        FLAGS.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n",
                         encoding="utf-8")
        print("New salt written — restart the server.")

    if args.verify:
        step, answer = args.verify
        ok = digest(data["sel"], step, answer) in {
            digest(data["sel"], step, r) for r in data["etapes"][step]["reponses"]
        }
        print("VALID" if ok else "INVALID")
        sys.exit(0 if ok else 1)

    if args.answer_key:
        print("| Step | Accepted answers |\n|---|---|")
        for k, v in sorted(data["etapes"].items()):
            print(f"| {k} | " + " ; ".join(f"`{r}`" for r in v["reponses"]) + " |")
        return

    print(f"OK flags.json ({len(data['etapes'])} steps). "
          "The Go server loads this file at startup.")
    if str(data["sel"]).endswith("CHANGEZ-MOI"):
        print("WARNING: placeholder salt — run --new-salt before the event.")


if __name__ == "__main__":
    main()
