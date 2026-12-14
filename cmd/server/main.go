package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/The-darknova/tcc-ipnet/internal/api"
	"github.com/The-darknova/tcc-ipnet/internal/config"
	"github.com/The-darknova/tcc-ipnet/internal/scoring"
	"github.com/The-darknova/tcc-ipnet/internal/state"
	"github.com/The-darknova/tcc-ipnet/internal/volcache"
)

func main() {
	cfg := config.Charger()
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatal(err)
	}
	depot, err := state.Nouveau(filepath.Join(cfg.DataDir, "state.json"))
	if err != nil {
		log.Fatal(err)
	}
	depot.ConfigurerLimites(cfg.MaxTeams, cfg.SessionTTL)
	moteur, err := scoring.Charger(cfg.ContentDir)
	if err != nil {
		log.Fatal(err)
	}
	if cfg.AdminToken == "changez-moi" {
		log.Printf("AVERTISSEMENT : ADMIN_TOKEN utilise la valeur par défaut — définissez un jeton fort avant exposition")
	}
	if strings.HasSuffix(moteur.Bareme.Sel, "CHANGEZ-MOI") {
		log.Printf("AVERTISSEMENT : le sel dans flags.json est une valeur d'exemple — exécutez tools/hash_flags.py --new-salt avant l'événement")
	}
	vol, err := volcache.Nouveau(cfg.ContentDir, cfg.VolReal, cfg.EvidenceFile, cfg.VolWorkers)
	if err != nil {
		log.Fatal(err)
	}
	srv, err := api.Nouveau(cfg, depot, moteur, vol)
	if err != nil {
		log.Fatal(err)
	}
	h := srv.Gestionnaire()
	log.Printf("tcc-ipnet écoute sur %s (BASE_PATH=%q)", cfg.Listen, cfg.BasePath)
	serveur := &http.Server{
		Addr:              cfg.Listen,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	log.Fatal(serveur.ListenAndServe())
}
