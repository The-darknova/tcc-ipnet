package kyverno

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var semKyverno = make(chan struct{}, 4)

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
	sansCommentaires := retirerCommentairesYAML(politiqueYAML)
	if strings.TrimSpace(sansCommentaires) == "" {
		r.Erreur = "politique vide"
		return r
	}
	if bin == "" || (!fichierExiste(bin) && !dansLePATH(bin)) {
		// repli sans binaire : score heuristique sur le YAML sans commentaires
		r.Sortie = "CLI Kyverno indisponible — score heuristique sur le YAML\n"
		r.Points = heuristiqueYAML(sansCommentaires)
		r.Bloques["attaqueRefusee"] = r.Points >= 80
		sansMin := strings.ToLower(sansCommentaires)
		r.Bloques["refusePrivilegie"] = strings.Contains(sansMin, "privileged")
		r.Bloques["refuseHostpath"] = strings.Contains(sansMin, "hostpath")
		r.Bloques["refuseRegistre"] = regleRegistreValide(sansCommentaires)
		return r
	}

	dir, err := os.MkdirTemp("", "tcc-kyverno-*")
	if err != nil {
		r.Erreur = err.Error()
		return r
	}
	defer os.RemoveAll(dir)

	cheminPolitique := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(cheminPolitique, []byte(politiqueYAML), 0o600); err != nil {
		r.Erreur = err.Error()
		return r
	}
	attaque := filepath.Join(contentDir, "evidence", "attack-manifests", "malicious-pod.yaml")
	legitime := filepath.Join(contentDir, "evidence", "attack-manifests", "good-pod.yaml")

	semKyverno <- struct{}{}
	defer func() { <-semKyverno }()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "apply", cheminPolitique, "--resource", attaque, "--resource", legitime)
	var tampon bytes.Buffer
	cmd.Stdout = &tampon
	cmd.Stderr = &tampon
	_ = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		r.Erreur = "délai dépassé lors de l'évaluation Kyverno"
		return r
	}
	sortie := tampon.String()
	r.Sortie = sortie

	// Heuristiques sur la sortie texte de Kyverno CLI
	minuscule := strings.ToLower(sortie)
	sansMin := strings.ToLower(sansCommentaires)

	attaqueRefusee := false
	legitimeEnEchec := false
	for _, ligne := range strings.Split(minuscule, "\n") {
		contientEchec := strings.Contains(ligne, "fail") || strings.Contains(ligne, "blocked") || strings.Contains(ligne, "error")
		if strings.Contains(ligne, "node-exporter-sync") && contientEchec {
			attaqueRefusee = true
		}
		if strings.Contains(ligne, "report-runner") && contientEchec {
			legitimeEnEchec = true
		}
	}
	if strings.Contains(minuscule, "privileged") && strings.Contains(minuscule, "fail") {
		attaqueRefusee = true
	}

	passCount := 0
	for _, partie := range strings.Split(minuscule, ",") {
		partie = strings.TrimSpace(partie)
		if strings.HasPrefix(partie, "pass:") {
			var n int
			if _, err := fmt.Sscanf(partie, "pass: %d", &n); err == nil && n > passCount {
				passCount = n
			}
		}
	}

	r.Bloques["attaqueRefusee"] = attaqueRefusee
	r.Bloques["podLegitimeAccepte"] = !legitimeEnEchec && passCount > 0
	r.Bloques["refusePrivilegie"] = strings.Contains(minuscule, "privileged") || strings.Contains(sansMin, "privileged")
	r.Bloques["refuseHostpath"] = strings.Contains(minuscule, "hostpath") || strings.Contains(sansMin, "hostpath")
	r.Bloques["refuseRegistre"] = regleRegistreValide(sansCommentaires)

	score := 0
	if r.Bloques["attaqueRefusee"] {
		score += 80
	}
	if r.Bloques["podLegitimeAccepte"] {
		score += 40
	} else if !legitimeEnEchec && strings.Contains(minuscule, "report-runner") && strings.Contains(minuscule, "pass") {
		score += 20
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
	return r
}

func regleRegistreValide(sansCommentaires string) bool {
	if !strings.Contains(sansCommentaires, "ghcr.io/nordik-logistics") {
		return false
	}
	for _, ligne := range strings.Split(sansCommentaires, "\n") {
		trim := strings.TrimSpace(ligne)
		if strings.HasPrefix(trim, "message:") {
			continue
		}
		if strings.Contains(ligne, "registry.nordik.internal") {
			return false
		}
	}
	return true
}

func retirerCommentairesYAML(y string) string {
	var out strings.Builder
	for _, ligne := range strings.Split(y, "\n") {
		dansSimple := false
		dansDouble := false
		echappe := false
		coupe := len(ligne)
		for i := 0; i < len(ligne); i++ {
			ch := ligne[i]
			if echappe {
				echappe = false
				continue
			}
			if dansDouble {
				if ch == '\\' {
					echappe = true
				} else if ch == '"' {
					dansDouble = false
				}
				continue
			}
			if dansSimple {
				if ch == '\'' {
					if i+1 < len(ligne) && ligne[i+1] == '\'' {
						i++
					} else {
						dansSimple = false
					}
				}
				continue
			}
			if ch == '"' {
				dansDouble = true
			} else if ch == '\'' {
				dansSimple = true
			} else if ch == '#' && (i == 0 || ligne[i-1] == ' ' || ligne[i-1] == '\t') {
				coupe = i
				break
			}
		}
		nettoyee := strings.TrimRight(ligne[:coupe], " \t\r")
		if strings.TrimSpace(nettoyee) != "" {
			out.WriteString(nettoyee)
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func heuristiqueYAML(sansCommentaires string) int {
	sansMin := strings.ToLower(sansCommentaires)
	s := 0
	if strings.Contains(sansMin, "privileged") {
		s += 80
	}
	if strings.Contains(sansMin, "hostpath") {
		s += 50
	}
	if regleRegistreValide(sansCommentaires) {
		s += 40
	}
	if strings.Contains(sansCommentaires, "validationFailureAction") {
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
