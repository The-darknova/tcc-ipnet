package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnSeulCodePlusieursEquipes(t *testing.T) {
	d, err := Nouveau(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	acces := d.Code()
	if len(acces) != 6 {
		t.Fatalf("code d'accès %q", acces)
	}
	alpha, err := d.Inscrire(acces, "Alpha", []string{"a1-1"})
	if err != nil {
		t.Fatal(err)
	}
	bravo, err := d.Inscrire(acces, "Bravo", []string{"a1-1"})
	if err != nil {
		t.Fatal(err)
	}
	if alpha.Code == bravo.Code || alpha.Code == acces || bravo.Code == acces {
		t.Fatalf("sessions non distinctes : %s %s accès %s", alpha.Code, bravo.Code, acces)
	}
	reprise, err := d.Inscrire(acces, " alpha ", []string{"a1-1"})
	if err != nil || reprise.Code != alpha.Code {
		t.Fatalf("reprise par nom : %+v %v", reprise, err)
	}
	parSession, err := d.Inscrire(alpha.Code, "autre", nil)
	if err != nil || parSession.Nom != "Alpha" {
		t.Fatalf("reprise par session : %+v %v", parSession, err)
	}
	if _, err := d.Inscrire("zzzzzz", "Gamma", nil); err != ErrCodeInvalide {
		t.Fatalf("code inconnu : %v", err)
	}

	d.ReinitialiserTout()
	if d.Code() == "" || d.Code() == acces {
		t.Fatalf("reset n'a pas renouvelé le code (%q)", d.Code())
	}
	if _, err := d.Obtenir(alpha.Code); err != ErrEquipeIntrouvable {
		t.Fatal("les équipes doivent être effacées")
	}
}

func TestMigrationAnciensCodes(t *testing.T) {
	dir := t.TempDir()
	chemin := filepath.Join(dir, "state.json")
	contenu := []byte(`{"codesInscription":["aaaaaa","bbbbbb"],"equipes":{"aaaaaa":{"code":"aaaaaa","nom":"Ancienne","etapes":{}}}}`)
	if err := os.WriteFile(chemin, contenu, 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := Nouveau(chemin)
	if err != nil {
		t.Fatal(err)
	}
	if d.Code() == "" || d.Code() == "aaaaaa" {
		t.Fatalf("code d'accès %q", d.Code())
	}
	if len(d.CodesInscription) != 0 {
		t.Fatal("l'ancien lot doit être retiré")
	}
	if _, err := d.Obtenir("aaaaaa"); err != nil {
		t.Fatal(err)
	}
	reprise, err := d.Inscrire(d.Code(), "Ancienne", nil)
	if err != nil || reprise.Code != "aaaaaa" {
		t.Fatalf("reprise par nom : %+v %v", reprise, err)
	}
}
