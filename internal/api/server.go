package api

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/The-darknova/tcc-ipnet/internal/config"
	"github.com/The-darknova/tcc-ipnet/internal/kyverno"
	"github.com/The-darknova/tcc-ipnet/internal/scoring"
	"github.com/The-darknova/tcc-ipnet/internal/state"
	"github.com/The-darknova/tcc-ipnet/internal/terminal"
	"github.com/The-darknova/tcc-ipnet/internal/volcache"

	"github.com/gorilla/websocket"
)

const (
	maxCorpsJSONBytes  = 256 * 1024
	maxWSMessageBytes  = 64 * 1024
	wsPingPeriodDefaut = 25 * time.Second
	wsPongWaitDefaut   = 70 * time.Second
	wsWriteWaitDefaut  = 10 * time.Second
)

// ContenuSteps reflète la structure complète de content/steps.json côté serveur.
type ContenuSteps struct {
	Ticket        TicketDef  `json:"ticket"`
	Actes         []ActeDef  `json:"actes"`
	ModeleNetpol  string     `json:"modeleNetpol,omitempty"`
	ResumeAttaque [][]string `json:"resumeAttaque,omitempty"`
	AideMemoire   [][]string `json:"aideMemoire,omitempty"`
}

type TicketDef struct {
	ID          string `json:"id"`
	Priorite    string `json:"priorite"`
	Titre       string `json:"titre"`
	Description string `json:"description"`
	Mission     string `json:"mission"`
}

type ActeDef struct {
	ID     int        `json:"id"`
	Titre  string     `json:"titre"`
	Duree  string     `json:"duree"`
	Etapes []EtapeDef `json:"etapes"`
}

type EtapeDef struct {
	ID          string     `json:"id"`
	Titre       string     `json:"titre"`
	Question    string     `json:"question"`
	Format      string     `json:"format"`
	Auto        bool       `json:"auto,omitempty"`
	Placeholder string     `json:"placeholder"`
	Indices     []string   `json:"indices,omitempty"`
	Explication string     `json:"explication,omitempty"`
	Attaque     [][]string `json:"attaque,omitempty"`
}

type contenuPublic struct {
	Ticket      TicketDef    `json:"ticket"`
	Actes       []actePublic `json:"actes"`
	AideMemoire [][]string   `json:"aideMemoire,omitempty"`
}

type actePublic struct {
	ID     int           `json:"id"`
	Titre  string        `json:"titre"`
	Duree  string        `json:"duree"`
	Etapes []etapePublic `json:"etapes"`
}

type etapePublic struct {
	ID          string `json:"id"`
	Titre       string `json:"titre"`
	Question    string `json:"question"`
	Format      string `json:"format"`
	Auto        bool   `json:"auto,omitempty"`
	Placeholder string `json:"placeholder"`
	NbIndices   int    `json:"nbIndices"`
}

type reponseEquipe struct {
	*state.Equipe
	IndicesDevoiles map[string][]string   `json:"indicesDevoiles"`
	Explications    map[string]string     `json:"explications"`
	Attaques        map[string][][]string `json:"attaques,omitempty"`
	ResumeAttaque   [][]string            `json:"resumeAttaque,omitempty"`
}

// Serveur regroupe les dépendances HTTP de l'application.
type Serveur struct {
	Cfg             config.Config
	Depot           *state.Depot
	Moteur          *scoring.Moteur
	Vol             *volcache.Cache
	Etapes          ContenuSteps
	EtapesPublique  contenuPublic
	ModelePolitique string
	assets          *catalogueAssets
	upgrader        websocket.Upgrader

	wsPingPeriod time.Duration
	wsPongWait   time.Duration
	wsWriteWait  time.Duration

	stockagesMu sync.Mutex
	stockages   map[string]*terminal.StockageFichiers
}

func Nouveau(cfg config.Config, depot *state.Depot, moteur *scoring.Moteur, vol *volcache.Cache) (*Serveur, error) {
	etapesRaw, err := os.ReadFile(filepath.Join(cfg.ContentDir, "steps.json"))
	if err != nil {
		return nil, err
	}
	var etapes ContenuSteps
	if err := json.Unmarshal(etapesRaw, &etapes); err != nil {
		return nil, err
	}
	modele, _ := os.ReadFile(filepath.Join(cfg.ContentDir, "policies", "template-kyverno.yaml"))
	racineWeb := resoudreDossierWeb(cfg.WebDir, cfg.ContentDir)
	assets, err := chargerCatalogueAssets(racineWeb, cfg.BasePath)
	if err != nil {
		return nil, err
	}
	return &Serveur{
		Cfg: cfg, Depot: depot, Moteur: moteur, Vol: vol,
		Etapes:          etapes,
		EtapesPublique:  construireContenuPublic(etapes),
		ModelePolitique: string(modele),
		assets:          assets,
		wsPingPeriod:    wsPingPeriodDefaut,
		wsPongWait:      wsPongWaitDefaut,
		wsWriteWait:     wsWriteWaitDefaut,
		stockages:       map[string]*terminal.StockageFichiers{},
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				orig := r.Header.Get("Origin")
				if orig == "" {
					return true
				}
				u, err := url.Parse(orig)
				if err != nil {
					return false
				}
				return strings.EqualFold(u.Host, r.Host)
			},
		},
	}, nil
}

func (s *Serveur) stockageEquipe(code string) *terminal.StockageFichiers {
	s.stockagesMu.Lock()
	defer s.stockagesMu.Unlock()
	if s.stockages == nil {
		s.stockages = map[string]*terminal.StockageFichiers{}
	}
	st, ok := s.stockages[code]
	if !ok {
		st = terminal.NouveauStockageFichiers()
		s.stockages[code] = st
	}
	return st
}

func (s *Serveur) viderStockages() {
	s.stockagesMu.Lock()
	s.stockages = map[string]*terminal.StockageFichiers{}
	s.stockagesMu.Unlock()
}

func construireContenuPublic(src ContenuSteps) contenuPublic {
	actes := make([]actePublic, 0, len(src.Actes))
	for _, a := range src.Actes {
		etapes := make([]etapePublic, 0, len(a.Etapes))
		for _, s := range a.Etapes {
			etapes = append(etapes, etapePublic{
				ID:          s.ID,
				Titre:       s.Titre,
				Question:    s.Question,
				Format:      s.Format,
				Auto:        s.Auto,
				Placeholder: s.Placeholder,
				NbIndices:   len(s.Indices),
			})
		}
		actes = append(actes, actePublic{
			ID:     a.ID,
			Titre:  a.Titre,
			Duree:  a.Duree,
			Etapes: etapes,
		})
	}
	return contenuPublic{
		Ticket:      src.Ticket,
		Actes:       actes,
		AideMemoire: src.AideMemoire,
	}
}

func (s *Serveur) vueEquipe(eq *state.Equipe) *reponseEquipe {
	if eq == nil {
		return nil
	}
	indices := map[string][]string{}
	explications := map[string]string{}
	attaques := map[string][][]string{}
	toutFini := len(s.Etapes.Actes) > 0

	for _, acte := range s.Etapes.Actes {
		for _, etape := range acte.Etapes {
			st := eq.Etapes[etape.ID]
			if st.Indices > 0 && len(etape.Indices) > 0 {
				n := min(st.Indices, len(etape.Indices))
				indices[etape.ID] = etape.Indices[:n]
			}
			if st.Statut == state.StatutResolue {
				if etape.Explication != "" {
					explications[etape.ID] = etape.Explication
				}
				if len(etape.Attaque) > 0 {
					attaques[etape.ID] = etape.Attaque
				}
			}
			if st.Statut != state.StatutResolue && st.Statut != state.StatutPassee {
				toutFini = false
			}
		}
	}

	rep := &reponseEquipe{
		Equipe:          eq,
		IndicesDevoiles: indices,
		Explications:    explications,
		Attaques:        attaques,
	}
	if toutFini {
		rep.ResumeAttaque = s.Etapes.ResumeAttaque
	}
	return rep
}

func (s *Serveur) nbIndicesEtape(id string) int {
	for _, acte := range s.Etapes.Actes {
		for _, etape := range acte.Etapes {
			if etape.ID == id {
				return len(etape.Indices)
			}
		}
	}
	return 0
}

// Gestionnaire construit le routeur HTTP complet (API, WebSocket, fichiers statiques).
func (s *Serveur) Gestionnaire() http.Handler {
	mux := http.NewServeMux()
	base := s.Cfg.BasePath // "" ou /tcc-ipnet

	api := func(p string) string { return base + p }

	mux.HandleFunc(api("/api/health"), s.gererSante)
	mux.HandleFunc(api("/api/config"), s.gererConfig)
	mux.HandleFunc(api("/api/join"), s.gererInscription)
	mux.HandleFunc(api("/api/team"), s.gererEquipe)
	mux.HandleFunc(api("/api/answer"), s.gererReponse)
	mux.HandleFunc(api("/api/hint"), s.gererIndice)
	mux.HandleFunc(api("/api/contain"), s.gererConfinement)
	mux.HandleFunc(api("/api/policy"), s.gererPolitique)
	mux.HandleFunc(api("/api/leaderboard"), s.gererClassement)
	mux.HandleFunc(api("/api/ws"), s.gererWS)

	mux.HandleFunc(api("/api/admin/codes"), s.administrateur(s.gererAdminCodes))
	mux.HandleFunc(api("/api/admin/reset"), s.administrateur(s.gererAdminReinit))
	mux.HandleFunc(api("/api/admin/replay"), s.administrateur(s.gererAdminRejeu))
	mux.HandleFunc(api("/api/admin/leaderboard"), s.administrateur(s.gererClassement))

	// fichiers statiques (ressources hachées + cache immuable, HTML sans cache CDN)
	mux.HandleFunc(base+"/", func(w http.ResponseWriter, r *http.Request) {
		chemin := strings.TrimPrefix(r.URL.Path, base)
		s.assets.servir(w, r, chemin)
	})
	if base != "" {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, base+"/", http.StatusFound)
		})
	}
	return mux
}

func (s *Serveur) json(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("CDN-Cache-Control", "no-store")
	w.Header().Set("Cloudflare-CDN-Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Serveur) exigerMethode(w http.ResponseWriter, r *http.Request, methodes ...string) bool {
	for _, m := range methodes {
		if r.Method == m {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(methodes, ", "))
	s.json(w, http.StatusMethodNotAllowed, map[string]string{"error": "méthode non autorisée"})
	return false
}

func (s *Serveur) lireJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxCorpsJSONBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		s.json(w, http.StatusBadRequest, map[string]string{"error": "JSON invalide"})
		return false
	}
	return true
}

func (s *Serveur) gererSante(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodGet) {
		return
	}
	s.json(w, 200, map[string]any{"ok": true, "projet": "tcc-ipnet"})
}

func (s *Serveur) gererConfig(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodGet) {
		return
	}
	pub := s.Moteur.ConfigPublique()
	pub["basePath"] = s.Cfg.BasePath
	pub["modelePolitique"] = s.ModelePolitique
	pub["contenu"] = s.EtapesPublique
	s.json(w, 200, pub)
}

type requeteInscription struct {
	Code string `json:"code"`
	Nom  string `json:"nom"`
}

func (s *Serveur) gererInscription(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodPost) {
		return
	}
	var req requeteInscription
	if !s.lireJSON(w, r, &req) {
		return
	}
	req.Nom = strings.TrimSpace(req.Nom)
	if len(req.Nom) < 2 || len(req.Nom) > 30 {
		s.json(w, 400, map[string]string{"error": "nom d'équipe : 2 à 30 caractères"})
		return
	}
	ids := make([]string, 0)
	for id := range s.Moteur.Bareme.Etapes {
		ids = append(ids, id)
	}
	e, err := s.Depot.Inscrire(req.Code, req.Nom, ids)
	if err != nil {
		s.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, s.vueEquipe(e))
}

func (s *Serveur) gererEquipe(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodGet) {
		return
	}
	code := r.URL.Query().Get("code")
	e, err := s.Depot.Obtenir(code)
	if err != nil {
		s.json(w, 404, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, s.vueEquipe(e))
}

type requeteReponse struct {
	Code    string `json:"code"`
	Etape   string `json:"etape"`
	Reponse string `json:"reponse"`
}

func (s *Serveur) gererReponse(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodPost) {
		return
	}
	var req requeteReponse
	if !s.lireJSON(w, r, &req) {
		return
	}
	if !s.Moteur.EtapeExiste(req.Etape) {
		s.json(w, 400, map[string]string{"error": "étape inconnue"})
		return
	}
	if s.Moteur.Bareme.Etapes[req.Etape].Auto {
		s.json(w, 400, map[string]string{"error": "étape à validation automatique"})
		return
	}
	ok := s.Moteur.Verifier(req.Etape, req.Reponse)
	e, err := s.Depot.MettreAJour(req.Code, func(eq *state.Equipe) error {
		st := eq.Etapes[req.Etape]
		if st.Statut == state.StatutResolue {
			return nil
		}
		if ok {
			st.Points = s.Moteur.PointsEtape(st.Indices, st.Erreurs)
			st.Statut = state.StatutResolue
			st.ResolueLe = time.Now().UnixMilli()
		} else {
			st.Erreurs++
		}
		eq.Etapes[req.Etape] = st
		return nil
	})
	if err != nil {
		s.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, map[string]any{"ok": ok, "equipe": s.vueEquipe(e)})
}

type requeteIndice struct {
	Code  string `json:"code"`
	Etape string `json:"etape"`
}

func (s *Serveur) gererIndice(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodPost) {
		return
	}
	var req requeteIndice
	if !s.lireJSON(w, r, &req) {
		return
	}
	if !s.Moteur.EtapeExiste(req.Etape) {
		s.json(w, 400, map[string]string{"error": "étape inconnue"})
		return
	}
	maxIndices := s.nbIndicesEtape(req.Etape)
	e, err := s.Depot.MettreAJour(req.Code, func(eq *state.Equipe) error {
		st := eq.Etapes[req.Etape]
		if st.Statut == state.StatutResolue || st.Indices >= maxIndices {
			return nil
		}
		st.Indices++
		eq.Etapes[req.Etape] = st
		return nil
	})
	if err != nil {
		s.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, s.vueEquipe(e))
}

type requeteConfinement struct {
	Code   string `json:"code"`
	Action string `json:"action"` // revoke|delete-pod|netpol
	YAML   string `json:"yaml"`
}

func (s *Serveur) gererConfinement(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodPost) {
		return
	}
	var req requeteConfinement
	if !s.lireJSON(w, r, &req) {
		return
	}
	auto := ""
	e, err := s.Depot.MettreAJour(req.Code, func(eq *state.Equipe) error {
		switch req.Action {
		case "revoke":
			eq.Cluster.JetonValide = false
			eq.Confinement.JetonRevoque = true
			// retire le secret du jeton
			conserves := eq.Cluster.Secrets[:0]
			for _, sec := range eq.Cluster.Secrets {
				if sec["name"] == "compta-backup-token-lab" {
					continue
				}
				conserves = append(conserves, sec)
			}
			eq.Cluster.Secrets = conserves
			auto = "TOKEN_REVOKED"
		case "delete-pod":
			conserves := eq.Cluster.Pods[:0]
			for _, p := range eq.Cluster.Pods {
				if p["name"] == "node-exporter-sync" {
					continue
				}
				conserves = append(conserves, p)
			}
			eq.Cluster.Pods = conserves
			eq.Confinement.PodSupprime = true
			auto = "POD_DELETED"
		case "netpol":
			existe := false
			for _, np := range eq.Cluster.PolitiquesReseau {
				if np["name"] == "deny-exfil-node-exporter" && np["ns"] == "finance" {
					existe = true
					break
				}
			}
			if !existe {
				eq.Cluster.PolitiquesReseau = append(eq.Cluster.PolitiquesReseau, map[string]any{
					"name": "deny-exfil-node-exporter", "ns": "finance", "selector": "app=node-exporter-sync",
				})
			}
			eq.Confinement.NetpolAppliquee = true
			auto = "NETPOL_APPLIED"
		default:
			return errInvalide("action inconnue")
		}
		// marque l'étape automatique correspondante et met à jour l'horodatage de fin
		s.marquerAuto(eq, auto)
		s.mettreAJourFin(eq)
		return nil
	})
	if err != nil {
		s.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, map[string]any{"ok": true, "auto": auto, "equipe": s.vueEquipe(e)})
}

type erreurValidation string

func (e erreurValidation) Error() string { return string(e) }
func errInvalide(s string) error         { return erreurValidation(s) }

func (s *Serveur) marquerAuto(eq *state.Equipe, drapeau string) {
	correspondance := map[string]string{
		"TOKEN_REVOKED": "a3-1", "POD_DELETED": "a3-2", "NETPOL_APPLIED": "a3-3", "POLICY_SCORE": "a3-4",
	}
	id := correspondance[drapeau]
	if id == "" {
		return
	}
	st := eq.Etapes[id]
	if drapeau == "POLICY_SCORE" {
		if eq.Resilience <= 0 {
			st.Points = 0
			eq.Etapes[id] = st
			return
		}
		st.Statut = state.StatutResolue
		st.Points = eq.Resilience
		if st.ResolueLe == 0 {
			st.ResolueLe = time.Now().UnixMilli()
		}
		eq.Etapes[id] = st
		return
	}
	if st.Statut == state.StatutResolue {
		return
	}
	st.Statut = state.StatutResolue
	st.Points = s.Moteur.Bareme.Parametres.PointsContenant
	st.ResolueLe = time.Now().UnixMilli()
	eq.Etapes[id] = st
}

func (s *Serveur) mettreAJourFin(eq *state.Equipe) {
	if eq.FinLe == 0 && eq.Confinement.JetonRevoque && eq.Confinement.PodSupprime && eq.Confinement.NetpolAppliquee && eq.Resilience > 0 {
		eq.FinLe = time.Now().UnixMilli()
	}
}

type requetePolitique struct {
	Code string `json:"code"`
	YAML string `json:"yaml"`
}

func (s *Serveur) gererPolitique(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodPost) {
		return
	}
	var req requetePolitique
	if !s.lireJSON(w, r, &req) {
		return
	}
	if _, err := s.Depot.Obtenir(req.Code); err != nil {
		s.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	res := kyverno.Evaluer(s.Cfg.KyvernoBin, s.Cfg.ContentDir, req.YAML)
	e, err := s.Depot.MettreAJour(req.Code, func(eq *state.Equipe) error {
		eq.PolitiqueYaml = req.YAML
		eq.Resilience = res.Points
		eq.DetailResilience = res.Bloques
		s.marquerAuto(eq, "POLICY_SCORE")
		s.mettreAJourFin(eq)
		return nil
	})
	if err != nil {
		s.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, map[string]any{"resultat": res, "equipe": s.vueEquipe(e)})
}

func (s *Serveur) gererClassement(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodGet) {
		return
	}
	s.json(w, 200, s.Depot.Classement())
}

func (s *Serveur) administrateur(suivant http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		jeton := r.Header.Get("X-Admin-Token")
		if s.Cfg.AdminToken == "" || subtle.ConstantTimeCompare([]byte(jeton), []byte(s.Cfg.AdminToken)) != 1 {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "interdit", http.StatusForbidden)
			return
		}
		suivant(w, r)
	}
}

func (s *Serveur) gererAdminCodes(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodGet, http.MethodPost) {
		return
	}
	s.json(w, 200, map[string]any{"code": s.Depot.Code()})
}

func (s *Serveur) gererAdminReinit(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodPost) {
		return
	}
	s.Depot.ReinitialiserTout()
	s.viderStockages()
	s.json(w, 200, map[string]any{"ok": true, "code": s.Depot.Code()})
}

func (s *Serveur) gererAdminRejeu(w http.ResponseWriter, r *http.Request) {
	if !s.exigerMethode(w, r, http.MethodPost) {
		return
	}
	// Rejeu : pour chaque équipe, évalue sa politique contre le manifeste d'attaque
	tableau := []map[string]any{}
	for _, ligne := range s.Depot.Classement() {
		code := ligne["code"].(string)
		e, err := s.Depot.Obtenir(code)
		if err != nil {
			continue
		}
		res := kyverno.Evaluer(s.Cfg.KyvernoBin, s.Cfg.ContentDir, e.PolitiqueYaml)
		tableau = append(tableau, map[string]any{
			"nom": e.Nom, "code": code, "resilience": res.Points, "bloques": res.Bloques,
			"confinement": e.Confinement, "points": ligne["points"],
		})
	}
	s.json(w, 200, map[string]any{"rejeu": tableau, "attaque": "malicious-pod.yaml"})
}

func (s *Serveur) gererWS(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	eq, err := s.Depot.Obtenir(code)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "équipe inconnue", 404)
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	pingPeriod := s.wsPingPeriod
	if pingPeriod <= 0 {
		pingPeriod = wsPingPeriodDefaut
	}
	pongWait := s.wsPongWait
	if pongWait <= 0 {
		pongWait = wsPongWaitDefaut
	}
	writeWait := s.wsWriteWait
	if writeWait <= 0 {
		writeWait = wsWriteWaitDefaut
	}

	conn.SetReadLimit(maxWSMessageBytes)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	var writeMu sync.Mutex
	ecrire := func(msgType int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
		return conn.WriteMessage(msgType, data)
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(pingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := ecrire(websocket.PingMessage, nil); err != nil {
					_ = conn.Close()
					return
				}
			case <-done:
				return
			}
		}
	}()

	sh := terminal.NouveauShellAvecStockage(eq.Code, s.Cfg.ContentDir, s.Vol, s.Depot, s.stockageEquipe(eq.Code))
	accueil := sh.Banniere() + sh.Invite()
	if r.URL.Query().Get("reconnect") == "1" {
		accueil = sh.Invite()
	}
	if err := ecrire(websocket.TextMessage, []byte(accueil)); err != nil {
		return
	}

	heredoc := false
	var heredocName, heredocBuf string

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(pongWait))
		if string(msg) == "[[PING]]" {
			if _, err := s.Depot.Obtenir(eq.Code); err != nil {
				return
			}
			if err := ecrire(websocket.TextMessage, []byte("[[PONG]]")); err != nil {
				return
			}
			continue
		}
		ligne := strings.TrimRight(string(msg), "\r\n")
		if heredoc {
			if ligne == "EOF" {
				heredoc = false
				errWrite := sh.EcrireFichier(heredocName, heredocBuf)
				heredocBuf = ""
				if errWrite != nil {
					if err := ecrire(websocket.TextMessage, []byte(errWrite.Error()+"\n"+sh.Invite())); err != nil {
						return
					}
					continue
				}
				if err := ecrire(websocket.TextMessage, []byte("fichier écrit : "+heredocName+"\n"+sh.Invite())); err != nil {
					return
				}
				continue
			}
			if len(heredocBuf)+len(ligne)+1 > maxWSMessageBytes {
				heredoc = false
				heredocBuf = ""
				if err := ecrire(websocket.TextMessage, []byte("fichier trop volumineux (max 64 Ko)\n"+sh.Invite())); err != nil {
					return
				}
				continue
			}
			heredocBuf += ligne + "\n"
			continue
		}
		out, autos, err := sh.Executer(ligne)
		if out == "[[CLEAR]]" {
			if err := ecrire(websocket.TextMessage, []byte("[[CLEAR]]")); err != nil {
				return
			}
			if err := ecrire(websocket.TextMessage, []byte(sh.Invite())); err != nil {
				return
			}
			continue
		}
		if strings.HasPrefix(out, "[[HEREDOC]]") {
			// analyse de « cat > fichier << »
			reste := strings.TrimPrefix(out, "[[HEREDOC]] ")
			heredocName = "netpol.yaml"
			if i := strings.Index(reste, ">"); i >= 0 {
				partie := strings.TrimSpace(reste[i+1:])
				if j := strings.Index(partie, "<<"); j >= 0 {
					partie = strings.TrimSpace(partie[:j])
				}
				if champs := strings.Fields(partie); len(champs) > 0 {
					heredocName = filepath.Base(champs[0])
				}
			}
			heredoc, heredocBuf = true, ""
			if err := ecrire(websocket.TextMessage, []byte("… collez le YAML puis une ligne EOF\n")); err != nil {
				return
			}
			continue
		}
		if err != nil {
			if err := ecrire(websocket.TextMessage, []byte(err.Error()+"\n"+sh.Invite())); err != nil {
				return
			}
			continue
		}
		if len(autos) > 0 {
			_, _ = s.Depot.MettreAJour(eq.Code, func(eq *state.Equipe) error {
				for _, a := range autos {
					s.marquerAuto(eq, a)
				}
				s.mettreAJourFin(eq)
				return nil
			})
			out += "\n✔ action IR validée : " + strings.Join(autos, ", ") + "\n"
		}
		if err := ecrire(websocket.TextMessage, []byte(out+sh.Invite())); err != nil {
			return
		}
	}
}
