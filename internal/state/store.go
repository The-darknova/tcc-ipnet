package state

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Statuts d'une étape.
const (
	StatutOuverte = "ouverte"
	StatutResolue = "resolue"
	StatutPassee  = "passee"
)

// codesInitiaux est le premier lot remis au formateur quand aucun code n'est
// encore enregistré. Ce n'est pas un plafond : AjouterCodes en émet d'autres,
// et chaque code peut inscrire une équipe.
const codesInitiaux = 20

var (
	ErrEquipeDejaInscrite = errors.New("équipe déjà inscrite")
	ErrEquipeIntrouvable  = errors.New("équipe introuvable")
	ErrCodeInvalide       = errors.New("code d'équipe invalide")
	ErrNombreCodes        = errors.New("nombre de codes : 1 à 500")
)

// EtatEtape décrit l'avancement d'une équipe sur une étape.
type EtatEtape struct {
	Statut    string `json:"statut"`
	Indices   int    `json:"indices"`
	Erreurs   int    `json:"erreurs"`
	Points    int    `json:"points"`
	ResolueLe int64  `json:"resolueLe,omitempty"`
}

// Confinement trace les trois actions de réponse à incident.
type Confinement struct {
	JetonRevoque    bool `json:"jetonRevoque"`
	PodSupprime     bool `json:"podSupprime"`
	NetpolAppliquee bool `json:"netpolAppliquee"`
}

// VueCluster est l'état kubectl simulé, propre à chaque équipe.
type VueCluster struct {
	Pods             []map[string]any `json:"pods"`
	Secrets          []map[string]any `json:"secrets"`
	ComptesService   []map[string]any `json:"comptesService"`
	PolitiquesReseau []map[string]any `json:"politiquesReseau"`
	JetonValide      bool             `json:"jetonValide"`
}

// Equipe est l'état complet d'une équipe pendant la session.
type Equipe struct {
	Code             string               `json:"code"`
	Nom              string               `json:"nom"`
	ArriveeLe        int64                `json:"arriveeLe"`
	DebutLe          int64                `json:"debutLe"`
	FinLe            int64                `json:"finLe,omitempty"`
	Etapes           map[string]EtatEtape `json:"etapes"`
	Confinement      Confinement          `json:"confinement"`
	Cluster          VueCluster           `json:"cluster"`
	PolitiqueYaml    string               `json:"politiqueYaml"`
	Resilience       int                  `json:"resilience"` // 0..200
	DetailResilience map[string]bool      `json:"detailResilience,omitempty"`
}

// Depot conserve les équipes et les codes d'inscription, et les persiste sur disque.
type Depot struct {
	mu               sync.Mutex
	chemin           string
	CodesInscription []string           `json:"codesInscription"` // codes remis par le formateur
	Equipes          map[string]*Equipe `json:"equipes"`          // clé = code
}

func Nouveau(chemin string) (*Depot, error) {
	d := &Depot{chemin: chemin, Equipes: map[string]*Equipe{}, CodesInscription: nil}
	_ = os.MkdirAll(filepath.Dir(chemin), 0o755)
	if b, err := os.ReadFile(chemin); err == nil {
		_ = json.Unmarshal(b, d)
		if d.Equipes == nil {
			d.Equipes = map[string]*Equipe{}
		}
	}
	if len(d.CodesInscription) == 0 {
		d.CodesInscription = genererCodes(codesInitiaux, nil)
		_ = d.enregistrerVerrouille()
	}
	return d, nil
}

func genererCodes(n int, pris map[string]struct{}) []string {
	vu := map[string]struct{}{}
	for c := range pris {
		vu[c] = struct{}{}
	}
	codes := make([]string, 0, n)
	for len(codes) < n {
		var b [3]byte
		_, _ = rand.Read(b[:])
		c := hex.EncodeToString(b[:]) // 6 caractères hexadécimaux
		if _, ok := vu[c]; ok {
			continue
		}
		vu[c] = struct{}{}
		codes = append(codes, c)
	}
	return codes
}

func (d *Depot) enregistrerVerrouille() error {
	tmp := d.chemin + ".tmp"
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, d.chemin)
}

func (d *Depot) Codes() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string{}, d.CodesInscription...)
}

// AjouterCodes émet n codes inédits et les ajoute au lot, sans plafond total.
func (d *Depot) AjouterCodes(n int) ([]string, error) {
	if n < 1 || n > 500 {
		return nil, ErrNombreCodes
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	pris := make(map[string]struct{}, len(d.CodesInscription))
	for _, c := range d.CodesInscription {
		pris[c] = struct{}{}
	}
	nouveaux := genererCodes(n, pris)
	d.CodesInscription = append(d.CodesInscription, nouveaux...)
	if err := d.enregistrerVerrouille(); err != nil {
		return nil, err
	}
	return nouveaux, nil
}

func clusterInitial() VueCluster {
	return VueCluster{
		JetonValide: true,
		Pods: []map[string]any{
			{"name": "report-runner", "ns": "finance", "status": "Running", "image": "ghcr.io/nordik-logistics/report-runner:1.4.2", "privileged": false, "sa": "report-runner"},
			{"name": "node-exporter-sync", "ns": "finance", "status": "Running", "image": "registry.nordik.internal/tools/xmrig-lab:3.2", "privileged": true, "sa": "compta-backup", "hostPath": "/"},
		},
		Secrets: []map[string]any{
			{"name": "nordik-postgres-uri", "ns": "finance", "type": "Opaque"},
			{"name": "compta-backup-token-lab", "ns": "finance", "type": "kubernetes.io/service-account-token"},
		},
		ComptesService: []map[string]any{
			{"name": "compta-backup", "ns": "finance"},
			{"name": "report-runner", "ns": "finance"},
		},
		PolitiquesReseau: []map[string]any{},
	}
}

func (d *Depot) Inscrire(code, nom string, idsEtapes []string) (*Equipe, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	code = normaliserCode(code)
	valide := false
	for _, c := range d.CodesInscription {
		if c == code {
			valide = true
			break
		}
	}
	if !valide {
		return nil, ErrCodeInvalide
	}
	if e, existe := d.Equipes[code]; existe {
		// même code : on reprend la session existante
		return e, nil
	}
	etapes := map[string]EtatEtape{}
	for _, id := range idsEtapes {
		etapes[id] = EtatEtape{Statut: StatutOuverte}
	}
	maintenant := time.Now().UnixMilli()
	e := &Equipe{
		Code: code, Nom: nom, ArriveeLe: maintenant, DebutLe: maintenant,
		Etapes: etapes, Cluster: clusterInitial(), Confinement: Confinement{},
		DetailResilience: map[string]bool{},
	}
	d.Equipes[code] = e
	_ = d.enregistrerVerrouille()
	return e, nil
}

func normaliserCode(c string) string {
	return minusculesSansEspaces(c)
}

func minusculesSansEspaces(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == ' ' || ch == '\t' {
			continue
		}
		if ch >= 'A' && ch <= 'Z' {
			ch += 32
		}
		b = append(b, ch)
	}
	return string(b)
}

func (d *Depot) Obtenir(code string) (*Equipe, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.Equipes[normaliserCode(code)]
	if !ok {
		return nil, ErrEquipeIntrouvable
	}
	copie := *e
	return &copie, nil
}

func (d *Depot) MettreAJour(code string, fn func(*Equipe) error) (*Equipe, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.Equipes[normaliserCode(code)]
	if !ok {
		return nil, ErrEquipeIntrouvable
	}
	if err := fn(e); err != nil {
		return nil, err
	}
	_ = d.enregistrerVerrouille()
	copie := *e
	return &copie, nil
}

func (d *Depot) Classement() []map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	lignes := make([]map[string]any, 0, len(d.Equipes))
	for _, e := range d.Equipes {
		points := 0
		resolues := 0
		for _, st := range e.Etapes {
			points += st.Points
			if st.Statut == StatutResolue {
				resolues++
			}
		}
		points += e.Resilience
		duree := time.Now().UnixMilli() - e.DebutLe
		if e.FinLe > 0 {
			duree = e.FinLe - e.DebutLe
		}
		lignes = append(lignes, map[string]any{
			"code": e.Code, "nom": e.Nom, "points": points, "resolues": resolues,
			"resilience": e.Resilience, "dureeMs": duree, "termine": e.FinLe > 0,
			"confinement": e.Confinement,
		})
	}
	// tri simple : points décroissants
	for i := 0; i < len(lignes); i++ {
		for j := i + 1; j < len(lignes); j++ {
			if lignes[j]["points"].(int) > lignes[i]["points"].(int) {
				lignes[i], lignes[j] = lignes[j], lignes[i]
			}
		}
	}
	return lignes
}

func (d *Depot) ReinitialiserTout() {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := len(d.CodesInscription)
	if n == 0 {
		n = codesInitiaux
	}
	d.Equipes = map[string]*Equipe{}
	d.CodesInscription = genererCodes(n, nil)
	_ = d.enregistrerVerrouille()
}

func (d *Depot) ReinitialiserEquipe(code string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.Equipes, normaliserCode(code))
	return d.enregistrerVerrouille()
}
