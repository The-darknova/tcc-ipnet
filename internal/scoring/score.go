package scoring

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Bareme reflète content/flags.json : sel, barème, IOC et réponses formateur.
type Bareme struct {
	Sel        string `json:"sel"`
	Parametres struct {
		Titre                   string `json:"titre"`
		Projet                  string `json:"projet"`
		DureeMinutes            int    `json:"dureeMinutes"`
		PointsParEtape          int    `json:"pointsParEtape"`
		CoutsIndices            []int  `json:"coutsIndices"`
		TentativesGratuites     int    `json:"tentativesGratuites"`
		PenaliteMauvaiseReponse int    `json:"penaliteMauvaiseReponse"`
		PointsMinimumParEtape   int    `json:"pointsMinimumParEtape"`
		PointsContenant         int    `json:"pointsContenant"`
		PointsResilienceMax     int    `json:"pointsResilienceMax"`
		BonusTempsMax           int    `json:"bonusTempsMax"`
	} `json:"parametres"`
	IOCs   map[string]string `json:"iocs"`
	Etapes map[string]struct {
		Acte     int      `json:"acte"`
		Reponses []string `json:"reponses"`
		Auto     bool     `json:"auto"`
	} `json:"etapes"`
}

// Moteur valide les réponses et calcule le barème.
type Moteur struct {
	mu         sync.RWMutex
	Bareme     Bareme
	Empreintes map[string][]string // étape -> empreintes acceptées (jamais les réponses)
}

func Charger(contentDir string) (*Moteur, error) {
	b, err := os.ReadFile(filepath.Join(contentDir, "flags.json"))
	if err != nil {
		return nil, err
	}
	var f Bareme
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	// retire les entrées de commentaire
	for k := range f.IOCs {
		if strings.HasPrefix(k, "_") {
			delete(f.IOCs, k)
		}
	}
	m := &Moteur{Bareme: f, Empreintes: map[string][]string{}}
	for id, st := range f.Etapes {
		for _, r := range st.Reponses {
			m.Empreintes[id] = append(m.Empreintes[id], empreinte(f.Sel, id, r))
		}
	}
	return m, nil
}

var reEspaces = regexp.MustCompile(`\s+`)

func Normaliser(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	return reEspaces.ReplaceAllString(s, " ")
}

func empreinte(sel, etape, reponse string) string {
	somme := sha256.Sum256([]byte(sel + "|" + etape + "|" + Normaliser(reponse)))
	return hex.EncodeToString(somme[:])
}

func (m *Moteur) Verifier(etape, reponse string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	h := empreinte(m.Bareme.Sel, etape, reponse)
	for _, x := range m.Empreintes[etape] {
		if x == h {
			return true
		}
	}
	return false
}

func (m *Moteur) PointsEtape(indices, erreurs int) int {
	p := m.Bareme.Parametres
	pts := p.PointsParEtape
	for i := 0; i < indices && i < len(p.CoutsIndices); i++ {
		pts -= p.CoutsIndices[i]
	}
	facturees := erreurs - p.TentativesGratuites
	if facturees > 0 {
		pts -= facturees * p.PenaliteMauvaiseReponse
	}
	if pts < p.PointsMinimumParEtape {
		pts = p.PointsMinimumParEtape
	}
	return pts
}

// EtapeExiste vérifie qu'un identifiant d'étape figure dans le barème.
func (m *Moteur) EtapeExiste(id string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.Bareme.Etapes[id]
	return ok
}

func (m *Moteur) ConfigPublique() map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	// Seuls les IOC non sensibles nécessaires à l'affichage du ticket et de la 1re question.
	iocsPublics := map[string]string{}
	for _, cle := range []string{"ENTREPRISE", "HOTE", "UTILISATEUR", "PARENT"} {
		if v, ok := m.Bareme.IOCs[cle]; ok {
			iocsPublics[cle] = v
		}
	}
	return map[string]any{
		"titre":          m.Bareme.Parametres.Titre,
		"projet":         m.Bareme.Parametres.Projet,
		"dureeMinutes":   m.Bareme.Parametres.DureeMinutes,
		"pointsParEtape": m.Bareme.Parametres.PointsParEtape,
		"coutsIndices":   m.Bareme.Parametres.CoutsIndices,
		"iocs":           iocsPublics,
		"empreintes":     m.Empreintes,
		"etapes": func() map[string]any {
			v := map[string]any{}
			for id, st := range m.Bareme.Etapes {
				v[id] = map[string]any{"acte": st.Acte, "auto": st.Auto}
			}
			return v
		}(),
	}
}
