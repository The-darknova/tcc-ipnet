package kyverno

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Resultat est le verdict de la politique d'admission d'une équipe.
type Resultat struct {
	Points  int             `json:"points"`  // 0..200
	Bloques map[string]bool `json:"bloques"` // privileged, hostPath, mauvais registre, pod légitime accepté
	Sortie  string          `json:"sortie"`
	Erreur  string          `json:"erreur,omitempty"`
}

// Evaluer écrit la politique de l'équipe dans un dossier temporaire et lance
// « kyverno apply » contre le manifeste d'attaque et le pod légitime.
func Evaluer(bin, contentDir, politiqueYAML string) Resultat {
	r := Resultat{Bloques: map[string]bool{}}
	if strings.TrimSpace(politiqueYAML) == "" {
		r.Erreur = "politique vide"
		return r
	}
	dir, err := os.MkdirTemp("", "tcc-kyverno-*")
	if err != nil {
		r.Erreur = err.Error()
		return r
	}
	defer os.RemoveAll(dir)

	cheminPolitique := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(cheminPolitique, []byte(politiqueYAML), 0o644); err != nil {
		r.Erreur = err.Error()
		return r
	}
	attaque := filepath.Join(contentDir, "evidence", "attack-manifests", "malicious-pod.yaml")
	legitime := filepath.Join(contentDir, "evidence", "attack-manifests", "good-pod.yaml")

	cmd := exec.Command(bin, "apply", cheminPolitique, "--resource", attaque, "--resource", legitime)
	var tampon bytes.Buffer
	cmd.Stdout = &tampon
	cmd.Stderr = &tampon
	_ = cmd.Run()
	sortie := tampon.String()
	r.Sortie = sortie

	// Heuristiques sur la sortie texte de Kyverno CLI
	minuscule := strings.ToLower(sortie)
	attaqueRefusee := (strings.Contains(minuscule, "node-exporter-sync") && (strings.Contains(minuscule, "fail") || strings.Contains(minuscule, "blocked") || strings.Contains(minuscule, "error"))) ||
		strings.Contains(minuscule, "privileged") && strings.Contains(minuscule, "fail")
	// Plus fiable : compter les Pass/Fail par ressource
	r.Bloques["attaqueRefusee"] = strings.Contains(sortie, "node-exporter-sync") && (strings.Contains(sortie, "Fail") || strings.Contains(sortie, "failed") || strings.Contains(sortie, "validation error"))
	// Résumé Kyverno : « pass: N, fail: M »
	r.Bloques["podLegitimeAccepte"] = strings.Contains(sortie, "pass:") && !strings.Contains(sortie, "pass: 0")
	if strings.Contains(sortie, "report-runner") && strings.Contains(minuscule, "fail: 0") {
		r.Bloques["podLegitimeAccepte"] = true
	}
	// Si l'attaque a des « fail » et qu'il y a des « pass » > 0, le pod légitime a probablement réussi
	if r.Bloques["attaqueRefusee"] && strings.Contains(sortie, "pass:") {
		for _, partie := range strings.Split(sortie, ",") {
			partie = strings.TrimSpace(partie)
			if strings.HasPrefix(partie, "pass:") {
				var n int
				fmt.Sscanf(partie, "pass: %d", &n)
				if n > 0 {
					r.Bloques["podLegitimeAccepte"] = true
				}
			}
		}
	}
	r.Bloques["refusePrivilegie"] = strings.Contains(minuscule, "privileged") || strings.Contains(politiqueYAML, "privileged")
	r.Bloques["refuseHostpath"] = strings.Contains(minuscule, "hostpath") || strings.Contains(politiqueYAML, "hostPath") || strings.Contains(politiqueYAML, "hostpath")
	r.Bloques["refuseRegistre"] = strings.Contains(politiqueYAML, "ghcr.io/nordik-logistics") || strings.Contains(politiqueYAML, "allowed-registries")

	score := 0
	if r.Bloques["attaqueRefusee"] || attaqueRefusee {
		score += 80
		r.Bloques["attaqueRefusee"] = true
	}
	if r.Bloques["podLegitimeAccepte"] {
		score += 40
	} else if !strings.Contains(sortie, "report-runner") || !strings.Contains(sortie, "Fail") {
		// si le pod légitime n'est pas explicitement en échec, petit bonus
		if !strings.Contains(sortie, "report-runner") || strings.Contains(sortie, "Pass") {
			score += 20
		}
	}
	if r.Bloques["refusePrivilegie"] {
		score += 30
	}
	if r.Bloques["refuseHostpath"] {
		score += 30
	}
	if r.Bloques["refuseRegistre"] {
		score += 20
	}
	if score > 200 {
		score = 200
	}
	r.Points = score
	if bin == "" || !fichierExiste(bin) && !dansLePATH(bin) {
		// repli sans binaire : score heuristique sur le YAML seul
		r.Sortie = "CLI Kyverno indisponible — score heuristique sur le YAML\n" + r.Sortie
		r.Points = heuristiqueYAML(politiqueYAML)
		r.Bloques["attaqueRefusee"] = r.Points >= 80
		r.Bloques["refusePrivilegie"] = strings.Contains(politiqueYAML, "privileged")
		r.Bloques["refuseHostpath"] = strings.Contains(politiqueYAML, "hostPath") || strings.Contains(politiqueYAML, "hostpath")
		r.Bloques["refuseRegistre"] = strings.Contains(politiqueYAML, "ghcr.io/nordik-logistics")
	}
	return r
}

func heuristiqueYAML(y string) int {
	s := 0
	if strings.Contains(y, "privileged") {
		s += 80
	}
	if strings.Contains(y, "hostPath") || strings.Contains(y, "hostpath") {
		s += 50
	}
	if strings.Contains(y, "ghcr.io/nordik-logistics") {
		s += 40
	}
	if strings.Contains(y, "validationFailureAction") {
		s += 10
	}
	if s > 200 {
		s = 200
	}
	return s
}

func fichierExiste(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func dansLePATH(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}
