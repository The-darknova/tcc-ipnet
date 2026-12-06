package terminal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/The-darknova/tcc-ipnet/internal/kubectl"
	"github.com/The-darknova/tcc-ipnet/internal/state"
	"github.com/The-darknova/tcc-ipnet/internal/volcache"
)

// Shell est un interpréteur restreint par équipe : pas de vrai shell système.
type Shell struct {
	CodeEquipe     string
	DossierContenu string
	Vol            *volcache.Cache
	Depot          *state.Depot
	repertoire     string            // toujours /evidence
	fichiers       map[string]string // fichiers virtuels créés (netpol.yaml…)
	mu             sync.Mutex
}

func NouveauShell(code, dossierContenu string, vol *volcache.Cache, depot *state.Depot) *Shell {
	return &Shell{
		CodeEquipe: code, DossierContenu: dossierContenu, Vol: vol, Depot: depot,
		repertoire: "/evidence", fichiers: map[string]string{},
	}
}

// Banniere renvoie l'entête affiché à la connexion.
func (s *Shell) Banniere() string {
	return `┌─────────────────────────────────────────────────────────┐
│  tcc-ipnet · terminal d'analyse (commandes restreintes) │
│  Preuves : /evidence   Dump (cache) : v <plugin>        │
│  Aide : help                                            │
└─────────────────────────────────────────────────────────┘
`
}

// Invite renvoie le prompt du terminal.
func (s *Shell) Invite() string { return "analyste@tcc-ipnet:/evidence$ " }

// Executer exécute une ligne de commande et renvoie sa sortie, les actions
// de confinement validées automatiquement, et une éventuelle erreur.
func (s *Shell) Executer(ligne string) (string, []string, error) {
	ligne = strings.TrimSpace(ligne)
	if ligne == "" {
		return "", nil, nil
	}
	// Gestion simple des hérédocs : cat > fichier <<'EOF'
	if strings.HasPrefix(ligne, "cat >") && strings.Contains(ligne, "<<") {
		return "[[HEREDOC]] " + ligne, nil, nil // signal au gestionnaire WebSocket
	}
	parties := decouperCommande(ligne)
	if len(parties) == 0 {
		return "", nil, nil
	}
	commande := parties[0]
	args := parties[1:]
	switch commande {
	case "help", "?":
		return texteAide(), nil, nil
	case "clear":
		return "[[CLEAR]]", nil, nil
	case "pwd":
		return s.repertoire + "\n", nil, nil
	case "ls":
		return s.commandeLS(args)
	case "cat", "less", "more":
		return s.commandeCat(args)
	case "grep":
		return s.commandeGrep(args)
	case "jq":
		return s.commandeJQ(args)
	case "base64":
		return s.commandeBase64(args)
	case "iconv":
		return "iconv : utilisez `base64 -d` puis `iconv -f UTF-16LE -t UTF-8` via le pipe simulé :\n  decodeb64 <fichier-ou->\n", nil, nil
	case "decodeb64":
		return s.commandeDecodeB64(args)
	case "v", "vol":
		out, err := s.Vol.Executer(args)
		return out, nil, err
	case "kubectl":
		return s.commandeKubectl(args)
	case "echo":
		return strings.Join(args, " ") + "\n", nil, nil
	case "sha256sum":
		return "sha256sum : non requis dans cette version (empreinte pré-validée côté flags.json)\n", nil, nil
	default:
		return "", nil, fmt.Errorf("commande non autorisée : %s\nTapez help pour la liste blanche.", commande)
	}
}

// EcrireFichier enregistre un fichier virtuel créé par la ou le stagiaire.
func (s *Shell) EcrireFichier(nom, contenu string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	nom = filepath.Base(nom)
	s.fichiers[nom] = contenu
}

func (s *Shell) commandeKubectl(args []string) (string, []string, error) {
	// Si apply -f fichier, on charge le fichier virtuel dans PolitiqueYaml pour la netpol
	drapeauxAuto := []string{}
	e, err := s.Depot.Obtenir(s.CodeEquipe)
	if err != nil {
		return "", nil, err
	}
	// apply -f netpol.yaml
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-f" && args[i+1] != "-" {
			s.mu.Lock()
			contenu := s.fichiers[filepath.Base(args[i+1])]
			s.mu.Unlock()
			if contenu == "" {
				return "", nil, fmt.Errorf("fichier introuvable : %s (créez-le avec cat > %s <<'EOF')", args[i+1], args[i+1])
			}
			e.PolitiqueYaml = contenu
		}
	}
	var sortie string
	var action string
	_, err = s.Depot.MettreAJour(s.CodeEquipe, func(eq *state.Equipe) error {
		if e.PolitiqueYaml != "" {
			eq.PolitiqueYaml = e.PolitiqueYaml
		}
		var errExec error
		sortie, action, errExec = kubectl.Executer(eq, args)
		return errExec
	})
	if err != nil {
		return "", nil, err
	}
	if action != "" {
		drapeauxAuto = append(drapeauxAuto, action)
	}
	return sortie, drapeauxAuto, nil
}

func (s *Shell) commandeLS(args []string) (string, []string, error) {
	entrees := []string{
		"vol-cache/", "attack-manifests/", "memory-artifacts/",
		"k8s-audit.jsonl", "falco-alerts.json",
	}
	s.mu.Lock()
	for f := range s.fichiers {
		entrees = append(entrees, f)
	}
	s.mu.Unlock()
	return strings.Join(entrees, "  ") + "\n", nil, nil
}

func (s *Shell) resoudre(chemin string) (string, error) {
	chemin = strings.TrimSpace(chemin)
	if chemin == "" {
		return "", fmt.Errorf("chemin manquant")
	}
	base := filepath.Base(chemin)
	// fichiers virtuels de l'équipe
	s.mu.Lock()
	if c, ok := s.fichiers[base]; ok {
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()
	// preuves réelles
	relatif := strings.TrimPrefix(chemin, "/evidence/")
	relatif = strings.TrimPrefix(relatif, "evidence/")
	complet := filepath.Join(s.DossierContenu, "evidence", relatif)
	// sécurité : le chemin doit rester sous evidence
	absEvidence, _ := filepath.Abs(filepath.Join(s.DossierContenu, "evidence"))
	absFichier, _ := filepath.Abs(complet)
	if !strings.HasPrefix(absFichier, absEvidence) {
		return "", fmt.Errorf("accès refusé")
	}
	b, err := os.ReadFile(complet)
	if err != nil {
		// essai à la racine des preuves
		autre := filepath.Join(s.DossierContenu, "evidence", base)
		b, err = os.ReadFile(autre)
		if err != nil {
			return "", fmt.Errorf("fichier introuvable : %s", chemin)
		}
	}
	return string(b), nil
}

func (s *Shell) commandeCat(args []string) (string, []string, error) {
	if len(args) < 1 {
		return "", nil, fmt.Errorf("usage : cat <fichier>")
	}
	c, err := s.resoudre(args[0])
	return c, nil, err
}

func (s *Shell) commandeGrep(args []string) (string, []string, error) {
	if len(args) < 2 {
		return "", nil, fmt.Errorf("usage : grep <motif> <fichier>")
	}
	motif, fichier := args[0], args[1]
	c, err := s.resoudre(fichier)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	for _, ligne := range strings.Split(c, "\n") {
		if strings.Contains(strings.ToLower(ligne), strings.ToLower(motif)) {
			b.WriteString(ligne + "\n")
		}
	}
	return b.String(), nil, nil
}

func (s *Shell) commandeJQ(args []string) (string, []string, error) {
	// jq simplifié : jq '.[].rule' falco-alerts.json  ou  jq . fichier
	if len(args) < 1 {
		return "", nil, fmt.Errorf("usage : jq <filtre> <fichier>")
	}
	fichier := args[len(args)-1]
	filtre := "."
	if len(args) >= 2 {
		filtre = strings.Join(args[:len(args)-1], " ")
		filtre = strings.Trim(filtre, "'\"")
	}
	c, err := s.resoudre(fichier)
	if err != nil {
		return "", nil, err
	}
	// filtres utiles au lab
	switch {
	case filtre == ".":
		return c, nil, nil
	case strings.Contains(filtre, ".rule") || filtre == ".[].rule":
		var b strings.Builder
		for _, ligne := range strings.Split(c, "\n") {
			if strings.Contains(ligne, "\"rule\"") {
				b.WriteString(ligne + "\n")
			}
		}
		return b.String(), nil, nil
	case strings.Contains(filtre, "rule"):
		var b strings.Builder
		for _, ligne := range strings.Split(c, "\n") {
			if strings.Contains(strings.ToLower(ligne), "rule") {
				b.WriteString(ligne + "\n")
			}
		}
		return b.String(), nil, nil
	default:
		// repli : grep du filtre dans le JSON
		var b strings.Builder
		for _, ligne := range strings.Split(c, "\n") {
			if strings.Contains(ligne, filtre) {
				b.WriteString(ligne + "\n")
			}
		}
		if b.Len() == 0 {
			return c, nil, nil
		}
		return b.String(), nil, nil
	}
}

func (s *Shell) commandeBase64(args []string) (string, []string, error) {
	return "Utilisez : decodeb64 <fichier>   (gère Base64 + UTF-16LE pour -EncodedCommand)\n", nil, nil
}

func (s *Shell) commandeDecodeB64(args []string) (string, []string, error) {
	// Pour le lab : renvoie le fichier pré-décodé
	c, err := s.resoudre("memory-artifacts/encodedcommand-decoded.txt")
	if err != nil {
		return "", nil, err
	}
	return c + "\n", nil, nil
}

func texteAide() string {
	return `Commandes autorisées :
  help                     cette aide
  ls / pwd / cat / grep    navigation dans /evidence
  jq <filtre> <fichier>    sous-ensemble jq (JSON des preuves)
  v <plugin>               Volatility 3 (cache)  ex: v windows.pstree
  decodeb64                décode la ligne de commande PowerShell du lab
  kubectl …                cluster simulé (get/describe/logs/delete/apply)
  cat > netpol.yaml <<'EOF'  créer un fichier pour kubectl apply -f

Preuves utiles :
  k8s-audit.jsonl   falco-alerts.json
  memory-artifacts/kubeconfig-fragment.txt
  attack-manifests/malicious-pod.yaml
`
}

func decouperCommande(ligne string) []string {
	var parties []string
	var courant strings.Builder
	dansGuillemets := false
	guillemet := rune(0)
	for _, r := range ligne {
		switch {
		case dansGuillemets && r == guillemet:
			dansGuillemets = false
		case !dansGuillemets && (r == '"' || r == '\''):
			dansGuillemets, guillemet = true, r
		case !dansGuillemets && r == ' ':
			if courant.Len() > 0 {
				parties = append(parties, courant.String())
				courant.Reset()
			}
		default:
			courant.WriteRune(r)
		}
	}
	if courant.Len() > 0 {
		parties = append(parties, courant.String())
	}
	return parties
}
