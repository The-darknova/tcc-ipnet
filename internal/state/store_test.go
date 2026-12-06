package state

import (
	"path/filepath"
	"testing"
)

func TestInscriptionSansPlafond(t *testing.T) {
	d, err := Nouveau(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Codes()) != codesInitiaux {
		t.Fatalf("codes initiaux = %d", len(d.Codes()))
	}
	ajoutes, err := d.AjouterCodes(5)
	if err != nil {
		t.Fatal(err)
	}
	if len(ajoutes) != 5 || len(d.Codes()) != codesInitiaux+5 {
		t.Fatalf("après ajout : %d nouveaux, %d au total", len(ajoutes), len(d.Codes()))
	}
	for i, code := range d.Codes() {
		if _, err := d.Inscrire(code, "Équipe", []string{"a1-1"}); err != nil {
			t.Fatalf("inscription %d (%s) : %v", i, code, err)
		}
	}
	if _, err := d.Inscrire("pas-un-code", "Équipe", nil); err != ErrCodeInvalide {
		t.Fatalf("code inconnu : %v", err)
	}
	if _, err := d.AjouterCodes(0); err != ErrNombreCodes {
		t.Fatalf("n=0 : %v", err)
	}
	if _, err := d.AjouterCodes(501); err != ErrNombreCodes {
		t.Fatalf("n=501 : %v", err)
	}

	avant := len(d.Codes())
	codeEquipe := d.Codes()[0]
	d.ReinitialiserTout()
	if len(d.Codes()) != avant {
		t.Fatalf("reset : %d codes, attendu %d", len(d.Codes()), avant)
	}
	if _, err := d.Obtenir(codeEquipe); err != ErrEquipeIntrouvable {
		t.Fatal("les équipes doivent être effacées")
	}
}
