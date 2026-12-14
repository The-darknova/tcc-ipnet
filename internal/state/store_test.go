package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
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

func TestLimitesEtExpiration(t *testing.T) {
	d, err := Nouveau(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	d.ConfigurerLimites(2, time.Hour)
	acces := d.Code()
	e1, err := d.Inscrire(acces, "Une", []string{"a1-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Inscrire(acces, "Deux", []string{"a1-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Inscrire(acces, "Trois", []string{"a1-1"}); err != ErrCapaciteAtteinte {
		t.Fatalf("capacité attendue, obtenu %v", err)
	}
	// La reprise d'une équipe existante reste autorisée au plafond.
	if _, err := d.Inscrire(acces, "une", nil); err != nil {
		t.Fatalf("reprise au plafond refusée : %v", err)
	}

	// Vieillit artificiellement e1 au-delà du TTL.
	_, err = d.MettreAJour(e1.Code, func(eq *Equipe) error {
		eq.DebutLe = time.Now().Add(-2 * time.Hour).UnixMilli()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Obtenir(e1.Code); err != ErrSessionExpiree {
		t.Fatalf("Obtenir session expirée : %v", err)
	}
	if _, err := d.MettreAJour(e1.Code, func(eq *Equipe) error { return nil }); err != ErrSessionExpiree {
		t.Fatalf("MettreAJour session expirée : %v", err)
	}
	if _, err := d.Inscrire(acces, "Une", nil); err != ErrSessionExpiree {
		t.Fatalf("Inscrire session expirée : %v", err)
	}
}

func TestClassementSansDoubleComptage(t *testing.T) {
	d, err := Nouveau(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := d.Inscrire(d.Code(), "Alpha", []string{"a1-1", "a3-4"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.MettreAJour(e.Code, func(eq *Equipe) error {
		eq.Etapes["a1-1"] = EtatEtape{Statut: StatutResolue, Points: 100}
		eq.Etapes["a3-4"] = EtatEtape{Statut: StatutResolue, Points: 200}
		eq.Resilience = 200
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	lb := d.Classement()
	if len(lb) != 1 || lb[0]["points"].(int) != 300 {
		t.Fatalf("double comptage ou score invalide : %+v", lb)
	}
}

func TestCopieProfondeConcurrence(t *testing.T) {
	d, err := Nouveau(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := d.Inscrire(d.Code(), "Race", []string{"a1-1", "a3-4"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				_, _ = d.MettreAJour(e.Code, func(eq *Equipe) error {
					eq.Etapes["a1-1"] = EtatEtape{Statut: StatutResolue, Points: j}
					eq.DetailResilience["attaqueRefusee"] = j%2 == 0
					eq.Cluster.PolitiquesReseau = append(eq.Cluster.PolitiquesReseau[:0], map[string]any{"name": "np", "v": j})
					return nil
				})
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				copie, err := d.Obtenir(e.Code)
				if err == nil {
					_, _ = json.Marshal(copie)
				}
			}
		}()
	}
	wg.Wait()
}
