package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config regroupe la configuration lue dans les variables d'environnement.
type Config struct {
	Listen       string
	BasePath     string // ex. /tcc-ipnet  (sans slash final, "" = racine)
	DataDir      string
	ContentDir   string
	WebDir       string
	AdminToken   string
	KyvernoBin   string
	SessionTTL   time.Duration
	MaxTeams     int
	VolReal      bool // si true + dump présent : autorise vol réel (concurrence limitée)
	EvidenceFile string
	VolWorkers   int
}

func Charger() Config {
	return Config{
		Listen:       variable("LISTEN", ":8080"),
		BasePath:     strings.TrimRight(variable("BASE_PATH", "/tcc-ipnet"), "/"),
		DataDir:      variable("DATA_DIR", "/data"),
		ContentDir:   variable("CONTENT_DIR", "content"),
		WebDir:       variable("WEB_DIR", "web"),
		AdminToken:   variable("ADMIN_TOKEN", "changez-moi"),
		KyvernoBin:   variable("KYVERNO_BIN", "kyverno"),
		SessionTTL:   time.Duration(variableEntiere("SESSION_TTL_HOURS", 12)) * time.Hour,
		MaxTeams:     variableEntiere("MAX_TEAMS", 0),
		VolReal:      variable("VOL_REAL", "0") == "1",
		EvidenceFile: variable("EVIDENCE_FILE", ""),
		VolWorkers:   variableEntiere("VOL_WORKERS", 1),
	}
}

func variable(cle, defaut string) string {
	if v := os.Getenv(cle); v != "" {
		return v
	}
	return defaut
}

func variableEntiere(cle string, defaut int) int {
	if v := os.Getenv(cle); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return defaut
}
