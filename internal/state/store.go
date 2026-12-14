package state

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Statuts d'une étape.
const (
	StatutOuverte = "ouverte"
	StatutResolue = "resolue"
	StatutPassee  = "passee"
)

var (
	ErrEquipeDejaInscrite = errors.New("équipe déjà inscrite")
	ErrEquipeIntrouvable  = errors.New("équipe introuvable")
	ErrCodeInvalide       = errors.New("code d'accès invalide")
	ErrCapaciteAtteinte   = errors.New("nombre maximal d'équipes atteint")
	ErrSessionExpiree     = errors.New("session expirée")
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
	Code             string               `json:"code"` // identifiant de session, distinct du code d'accès partagé
	Nom              string               `json:"nom"`
	ArriveeLe        int64                `json:"arriveeLe"`
	DebutLe          int64                `json:"debutLe"`
	FinLe            int64                `json:"finLe,omitempty"`
	Etapes           map[string]EtatEtape `json:"etapes"`
	Confinement      Confinement          `json:"confinement"`
	Cluster          VueCluster           `json:"cluster"`
	PolitiqueYaml    string               `json:"politiqueYaml"`
	NetpolYaml       string               `json:"netpolYaml,omitempty"`
	Resilience       int                  `json:"resilience"` // 0..200
	DetailResilience map[string]bool      `json:"detailResilience,omitempty"`
}

// Cloner retourne une copie profonde de l'équipe afin d'éviter toute course
// sur les cartes et tranches lors de la sérialisation JSON hors verrou.
func (e *Equipe) Cloner() *Equipe {
	if e == nil {
		return nil
	}
	copie := *e
	copie.Etapes = maps.Clone(e.Etapes)
	copie.DetailResilience = maps.Clone(e.DetailResilience)
	copie.Cluster = VueCluster{
		Pods:             clonerListeMaps(e.Cluster.Pods),
		Secrets:          clonerListeMaps(e.Cluster.Secrets),
		ComptesService:   clonerListeMaps(e.Cluster.ComptesService),
		PolitiquesReseau: clonerListeMaps(e.Cluster.PolitiquesReseau),
		JetonValide:      e.Cluster.JetonValide,
	}
	return &copie
}

func clonerListeMaps(src []map[string]any) []map[string]any {
	if src == nil {
		return nil
	}
	dst := make([]map[string]any, len(src))
	for i, m := range src {
		dst[i] = maps.Clone(m)
	}
	return dst
}

// Depot conserve les équipes et le code d'accès unique, et les persiste sur disque.
type Depot struct {
	mu               sync.Mutex
	chemin           string
	maxEquipes       int
	sessionTTL       time.Duration
	CodeEntree       string             `json:"codeEntree"`                 // un seul code, partagé par toutes les équipes
	CodesInscription []string           `json:"codesInscription,omitempty"` // ancien format, retiré au chargement
	Equipes          map[string]*Equipe `json:"equipes"`                    // clé = identifiant de session
}

// ConfigurerLimites règle le plafond d'équipes et la durée de validité des sessions.
func (d *Depot) ConfigurerLimites(maxEquipes int, ttl time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.maxEquipes = maxEquipes
	d.sessionTTL = ttl
}

func (d *Depot) estExpiree(e *Equipe) bool {
	return d.sessionTTL > 0 && e.DebutLe > 0 && time.Since(time.UnixMilli(e.DebutLe)) > d.sessionTTL
}

func Nouveau(chemin string) (*Depot, error) {
	d := &Depot{chemin: chemin, Equipes: map[string]*Equipe{}}
	_ = os.MkdirAll(filepath.Dir(chemin), 0o755)
	if b, err := os.ReadFile(chemin); err == nil {
		_ = json.Unmarshal(b, d)
		if d.Equipes == nil {
			d.Equipes = map[string]*Equipe{}
		}
	}
	d.assurerCodeEntree()
	return d, nil
}

// assurerCodeEntree garantit un code d'accès qui n'est l'identifiant d'aucune équipe.
func (d *Depot) assurerCodeEntree() {
	_, occupe := d.Equipes[d.CodeEntree]
	if d.CodeEntree != "" && !occupe && len(d.CodesInscription) == 0 {
		return
	}
	if d.CodeEntree == "" || occupe {
		pris := map[string]struct{}{}
		for k := range d.Equipes {
			pris[k] = struct{}{}
		}
		d.CodeEntree = genererCodes(1, pris)[0]
	}
	d.CodesInscription = nil
	_ = d.enregistrerVerrouille()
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

func (d *Depot) Code() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.CodeEntree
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
	if e, existe := d.Equipes[code]; existe && code != d.CodeEntree {
		// identifiant de session : on reprend cette équipe
		if d.estExpiree(e) {
			return nil, ErrSessionExpiree
		}
		return e.Cloner(), nil
	}
	if code != d.CodeEntree {
		return nil, ErrCodeInvalide
	}
	cle := normaliserNom(nom)
	for _, e := range d.Equipes {
		if normaliserNom(e.Nom) == cle {
			if d.estExpiree(e) {
				return nil, ErrSessionExpiree
			}
			return e.Cloner(), nil
		}
	}
	if d.maxEquipes > 0 && len(d.Equipes) >= d.maxEquipes {
		return nil, ErrCapaciteAtteinte
	}
	etapes := map[string]EtatEtape{}
	for _, id := range idsEtapes {
		etapes[id] = EtatEtape{Statut: StatutOuverte}
	}
	maintenant := time.Now().UnixMilli()
	id := genererCodes(1, d.identifiantsPris())[0]
	e := &Equipe{
		Code: id, Nom: nom, ArriveeLe: maintenant, DebutLe: maintenant,
		Etapes: etapes, Cluster: clusterInitial(), Confinement: Confinement{},
		DetailResilience: map[string]bool{},
	}
	d.Equipes[id] = e
	_ = d.enregistrerVerrouille()
	return e.Cloner(), nil
}

func (d *Depot) identifiantsPris() map[string]struct{} {
	pris := map[string]struct{}{d.CodeEntree: {}}
	for k := range d.Equipes {
		pris[k] = struct{}{}
	}
	return pris
}

func normaliserCode(c string) string {
	return minusculesSansEspaces(c)
}

func normaliserNom(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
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
	if d.estExpiree(e) {
		return nil, ErrSessionExpiree
	}
	return e.Cloner(), nil
}

func (d *Depot) MettreAJour(code string, fn func(*Equipe) error) (*Equipe, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.Equipes[normaliserCode(code)]
	if !ok {
		return nil, ErrEquipeIntrouvable
	}
	if d.estExpiree(e) {
		return nil, ErrSessionExpiree
	}
	if err := fn(e); err != nil {
		return nil, err
	}
	_ = d.enregistrerVerrouille()
	return e.Cloner(), nil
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
		// Compatibilité descendante : si un ancien state.json avait resilience hors a3-4.
		if e.Resilience > 0 && e.Etapes["a3-4"].Points == 0 {
			points += e.Resilience
		}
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
	sort.Slice(lignes, func(i, j int) bool {
		pi, pj := lignes[i]["points"].(int), lignes[j]["points"].(int)
		if pi != pj {
			return pi > pj
		}
		di, dj := lignes[i]["dureeMs"].(int64), lignes[j]["dureeMs"].(int64)
		if di != dj {
			return di < dj
		}
		return lignes[i]["nom"].(string) < lignes[j]["nom"].(string)
	})
	return lignes
}

func (d *Depot) ReinitialiserTout() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Equipes = map[string]*Equipe{}
	d.CodesInscription = nil
	d.CodeEntree = genererCodes(1, nil)[0]
	_ = d.enregistrerVerrouille()
}

func (d *Depot) ReinitialiserEquipe(code string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.Equipes, normaliserCode(code))
	return d.enregistrerVerrouille()
}
