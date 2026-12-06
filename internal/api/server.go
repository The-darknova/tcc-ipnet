package api

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/The-darknova/tcc-ipnet/internal/config"
	"github.com/The-darknova/tcc-ipnet/internal/kyverno"
	"github.com/The-darknova/tcc-ipnet/internal/scoring"
	"github.com/The-darknova/tcc-ipnet/internal/state"
	"github.com/The-darknova/tcc-ipnet/internal/terminal"
	"github.com/The-darknova/tcc-ipnet/internal/volcache"

	"github.com/gorilla/websocket"
)

// Serveur regroupe les dépendances HTTP de l'application.
type Serveur struct {
	Cfg             config.Config
	Depot           *state.Depot
	Moteur          *scoring.Moteur
	Vol             *volcache.Cache
	EtapesRaw       json.RawMessage
	ModelePolitique string
	upgrader        websocket.Upgrader
}

func Nouveau(cfg config.Config, depot *state.Depot, moteur *scoring.Moteur, vol *volcache.Cache) (*Serveur, error) {
	etapes, err := os.ReadFile(filepath.Join(cfg.ContentDir, "steps.json"))
	if err != nil {
		return nil, err
	}
	modele, _ := os.ReadFile(filepath.Join(cfg.ContentDir, "policies", "template-kyverno.yaml"))
	return &Serveur{
		Cfg: cfg, Depot: depot, Moteur: moteur, Vol: vol,
		EtapesRaw: etapes, ModelePolitique: string(modele),
		upgrader: websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }},
	}, nil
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

	// fichiers statiques
	racineWeb := "web"
	fs := http.FileServer(http.Dir(racineWeb))
	mux.HandleFunc(base+"/", func(w http.ResponseWriter, r *http.Request) {
		chemin := strings.TrimPrefix(r.URL.Path, base)
		if chemin == "" || chemin == "/" {
			http.ServeFile(w, r, filepath.Join(racineWeb, "index.html"))
			return
		}
		// page d'administration
		if chemin == "/admin" || chemin == "/admin/" {
			http.ServeFile(w, r, filepath.Join(racineWeb, "admin.html"))
			return
		}
		r.URL.Path = chemin
		fs.ServeHTTP(w, r)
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
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Serveur) gererSante(w http.ResponseWriter, r *http.Request) {
	s.json(w, 200, map[string]any{"ok": true, "projet": "tcc-ipnet"})
}

func (s *Serveur) gererConfig(w http.ResponseWriter, r *http.Request) {
	pub := s.Moteur.ConfigPublique()
	pub["basePath"] = s.Cfg.BasePath
	pub["modelePolitique"] = s.ModelePolitique
	var etapes any
	_ = json.Unmarshal(s.EtapesRaw, &etapes)
	pub["contenu"] = etapes
	s.json(w, 200, pub)
}

type requeteInscription struct {
	Code string `json:"code"`
	Nom  string `json:"nom"`
}

func (s *Serveur) gererInscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "méthode POST requise", http.StatusMethodNotAllowed)
		return
	}
	var req requeteInscription
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.json(w, 400, map[string]string{"error": "JSON invalide"})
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
	s.json(w, 200, e)
}

func (s *Serveur) gererEquipe(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	e, err := s.Depot.Obtenir(code)
	if err != nil {
		s.json(w, 404, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, e)
}

type requeteReponse struct {
	Code    string `json:"code"`
	Etape   string `json:"etape"`
	Reponse string `json:"reponse"`
}

func (s *Serveur) gererReponse(w http.ResponseWriter, r *http.Request) {
	var req requeteReponse
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.json(w, 400, map[string]string{"error": "JSON invalide"})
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
	s.json(w, 200, map[string]any{"ok": ok, "equipe": e})
}

type requeteIndice struct {
	Code  string `json:"code"`
	Etape string `json:"etape"`
}

func (s *Serveur) gererIndice(w http.ResponseWriter, r *http.Request) {
	var req requeteIndice
	_ = json.NewDecoder(r.Body).Decode(&req)
	e, err := s.Depot.MettreAJour(req.Code, func(eq *state.Equipe) error {
		st := eq.Etapes[req.Etape]
		st.Indices++
		eq.Etapes[req.Etape] = st
		return nil
	})
	if err != nil {
		s.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, e)
}

type requeteConfinement struct {
	Code   string `json:"code"`
	Action string `json:"action"` // revoke|delete-pod|netpol
	YAML   string `json:"yaml"`
}

func (s *Serveur) gererConfinement(w http.ResponseWriter, r *http.Request) {
	var req requeteConfinement
	_ = json.NewDecoder(r.Body).Decode(&req)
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
			eq.Cluster.PolitiquesReseau = append(eq.Cluster.PolitiquesReseau, map[string]any{
				"name": "deny-exfil-node-exporter", "ns": "finance", "selector": "app=node-exporter-sync",
			})
			eq.Confinement.NetpolAppliquee = true
			auto = "NETPOL_APPLIED"
		default:
			return errInvalide("action inconnue")
		}
		// marque l'étape automatique correspondante
		s.marquerAuto(eq, auto)
		return nil
	})
	if err != nil {
		s.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, map[string]any{"ok": true, "auto": auto, "equipe": e})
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
	if st.Statut == state.StatutResolue {
		return
	}
	pts := s.Moteur.Bareme.Parametres.PointsContenant
	if drapeau == "POLICY_SCORE" {
		pts = eq.Resilience
	}
	st.Statut = state.StatutResolue
	st.Points = pts
	st.ResolueLe = time.Now().UnixMilli()
	eq.Etapes[id] = st
}

type requetePolitique struct {
	Code string `json:"code"`
	YAML string `json:"yaml"`
}

func (s *Serveur) gererPolitique(w http.ResponseWriter, r *http.Request) {
	var req requetePolitique
	_ = json.NewDecoder(r.Body).Decode(&req)
	res := kyverno.Evaluer(s.Cfg.KyvernoBin, s.Cfg.ContentDir, req.YAML)
	e, err := s.Depot.MettreAJour(req.Code, func(eq *state.Equipe) error {
		eq.PolitiqueYaml = req.YAML
		eq.Resilience = res.Points
		eq.DetailResilience = res.Bloques
		s.marquerAuto(eq, "POLICY_SCORE")
		// fin dès que le confinement est complet et la politique en place
		if eq.Confinement.JetonRevoque && eq.Confinement.PodSupprime && eq.Confinement.NetpolAppliquee && eq.Resilience > 0 {
			eq.FinLe = time.Now().UnixMilli()
		}
		return nil
	})
	if err != nil {
		s.json(w, 400, map[string]string{"error": err.Error()})
		return
	}
	s.json(w, 200, map[string]any{"resultat": res, "equipe": e})
}

func (s *Serveur) gererClassement(w http.ResponseWriter, r *http.Request) {
	s.json(w, 200, s.Depot.Classement())
}

func (s *Serveur) administrateur(suivant http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		jeton := r.Header.Get("X-Admin-Token")
		if jeton == "" {
			jeton = r.URL.Query().Get("token")
		}
		if jeton != s.Cfg.AdminToken {
			http.Error(w, "interdit", http.StatusForbidden)
			return
		}
		suivant(w, r)
	}
}

func (s *Serveur) gererAdminCodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "méthode non autorisée", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodPost && r.Body != nil {
		var req struct {
			N int `json:"n"`
		}
		err := json.NewDecoder(r.Body).Decode(&req)
		if err != nil && err != io.EOF {
			s.json(w, 400, map[string]string{"error": "JSON invalide"})
			return
		}
		if req.N != 0 {
			ajoutes, err := s.Depot.AjouterCodes(req.N)
			if err != nil {
				s.json(w, 400, map[string]string{"error": err.Error()})
				return
			}
			s.json(w, 200, map[string]any{"ajoutes": ajoutes, "codes": s.Depot.Codes()})
			return
		}
	}
	s.json(w, 200, map[string]any{"codes": s.Depot.Codes()})
}

func (s *Serveur) gererAdminReinit(w http.ResponseWriter, r *http.Request) {
	s.Depot.ReinitialiserTout()
	s.json(w, 200, map[string]any{"ok": true, "codes": s.Depot.Codes()})
}

func (s *Serveur) gererAdminRejeu(w http.ResponseWriter, r *http.Request) {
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
	if _, err := s.Depot.Obtenir(code); err != nil {
		http.Error(w, "équipe inconnue", 404)
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	sh := terminal.NouveauShell(code, s.Cfg.ContentDir, s.Vol, s.Depot)
	_ = conn.WriteMessage(websocket.TextMessage, []byte(sh.Banniere()+sh.Invite()))

	heredoc := false
	var heredocName, heredocBuf string

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		ligne := strings.TrimRight(string(msg), "\r\n")
		if heredoc {
			if ligne == "EOF" {
				sh.EcrireFichier(heredocName, heredocBuf)
				heredoc = false
				_ = conn.WriteMessage(websocket.TextMessage, []byte("fichier écrit : "+heredocName+"\n"+sh.Invite()))
				continue
			}
			heredocBuf += ligne + "\n"
			continue
		}
		out, autos, err := sh.Executer(ligne)
		if out == "[[CLEAR]]" {
			_ = conn.WriteMessage(websocket.TextMessage, []byte("[[CLEAR]]"))
			_ = conn.WriteMessage(websocket.TextMessage, []byte(sh.Invite()))
			continue
		}
		if strings.HasPrefix(out, "[[HEREDOC]]") {
			// analyse de « cat > fichier << »
			reste := strings.TrimPrefix(out, "[[HEREDOC]] ")
			heredocName = "netpol.yaml"
			if i := strings.Index(reste, ">"); i >= 0 {
				partie := strings.TrimSpace(reste[i+1:])
				partie = strings.Fields(partie)[0]
				heredocName = filepath.Base(partie)
			}
			heredoc, heredocBuf = true, ""
			_ = conn.WriteMessage(websocket.TextMessage, []byte("… collez le YAML puis une ligne EOF\n"))
			continue
		}
		if err != nil {
			_ = conn.WriteMessage(websocket.TextMessage, []byte(err.Error()+"\n"+sh.Invite()))
			continue
		}
		if len(autos) > 0 {
			_, _ = s.Depot.MettreAJour(code, func(eq *state.Equipe) error {
				for _, a := range autos {
					s.marquerAuto(eq, a)
				}
				return nil
			})
			out += "\n✔ action IR validée : " + strings.Join(autos, ", ") + "\n"
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte(out+sh.Invite()))
	}
}

// garde-fou contre un import inutilisé
var _ = io.Discard
