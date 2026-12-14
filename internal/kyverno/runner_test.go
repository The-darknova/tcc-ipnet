package kyverno

import (
	"os"
	"path/filepath"
	"testing"
)

func trouverRacine(t *testing.T) string {
	t.Helper()
	wd, _ := os.Getwd()
	candidats := []string{wd, filepath.Join(wd, "../.."), filepath.Join(wd, "..")}
	for _, c := range candidats {
		if _, err := os.Stat(filepath.Join(c, "content", "flags.json")); err == nil {
			abs, _ := filepath.Abs(c)
			return abs
		}
	}
	t.Fatal("content/ introuvable depuis", wd)
	return ""
}

func trouverKyverno(t *testing.T) string {
	t.Helper()
	if b := os.Getenv("KYVERNO_BIN"); b != "" {
		return b
	}
	racine := trouverRacine(t)
	for _, c := range []string{filepath.Join(racine, "bin/kyverno"), "bin/kyverno"} {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	t.Skip("CLI Kyverno absente")
	return ""
}

func TestEvaluerAvecCLI(t *testing.T) {
	bin := trouverKyverno(t)
	racine := trouverRacine(t)
	contenu := filepath.Join(racine, "content")
	bonnePolitique, err := os.ReadFile(filepath.Join(contenu, "policies", "template-kyverno.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	res := Evaluer(bin, contenu, string(bonnePolitique))
	t.Logf("modèle : points=%d bloques=%v", res.Points, res.Bloques)
	if res.Points < 100 {
		t.Fatalf("score attendu correct pour la politique modèle, obtenu %d\n%s", res.Points, res.Sortie)
	}
	faible, _ := os.ReadFile(filepath.Join(contenu, "policies", "weak-policy.yaml"))
	res2 := Evaluer(bin, contenu, string(faible))
	t.Logf("politique faible : points=%d", res2.Points)
	if res2.Points >= res.Points {
		t.Fatalf("la politique faible doit obtenir moins : faible=%d modèle=%d", res2.Points, res.Points)
	}
}

func TestHeuristiqueEtCommentaires(t *testing.T) {
	racine := trouverRacine(t)
	contenu := filepath.Join(racine, "content")

	// Commentaires seuls : aucun point
	spoof := "# privileged hostPath ghcr.io/nordik-logistics validationFailureAction\n"
	resSpoof := Evaluer("/chemin/inexistant/kyverno", contenu, spoof)
	if resSpoof.Points != 0 {
		t.Fatalf("les commentaires ne doivent rapporter aucun point, obtenu %d", resSpoof.Points)
	}

	// Modèle officiel : 180 points en mode heuristique
	modele, err := os.ReadFile(filepath.Join(contenu, "policies", "template-kyverno.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	resModele := Evaluer("/chemin/inexistant/kyverno", contenu, string(modele))
	if resModele.Points != 180 || !resModele.Bloques["refuseRegistre"] {
		t.Fatalf("score heuristique attendu 180 avec refuseRegistre=true, obtenu %d (%+v)", resModele.Points, resModele.Bloques)
	}

	// Autoriser le registre malveillant ne doit pas accorder refuseRegistre
	avecMalveillant := string(modele) + "\n              image: \"ghcr.io/nordik-logistics/* | registry.nordik.internal/*\"\n"
	resMal := Evaluer("/chemin/inexistant/kyverno", contenu, avecMalveillant)
	if resMal.Bloques["refuseRegistre"] || resMal.Points >= resModele.Points {
		t.Fatalf("le registre malveillant ne doit pas être accepté : %+v", resMal)
	}
}
