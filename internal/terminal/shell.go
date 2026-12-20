package terminal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/The-darknova/tcc-ipnet/internal/kubectl"
	"github.com/The-darknova/tcc-ipnet/internal/state"
	"github.com/The-darknova/tcc-ipnet/internal/volcache"
)

var reANSI = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

// StockageFichiers conserve les fichiers virtuels d'une équipe (netpol.yaml…)
// entre deux connexions WebSocket afin qu'une reconnexion reste transparente.
type StockageFichiers struct {
	mu       sync.Mutex
	fichiers map[string]string
}

func NouveauStockageFichiers() *StockageFichiers {
	return &StockageFichiers{fichiers: map[string]string{}}
}

func (st *StockageFichiers) Ecrire(nom, contenu string) error {
	if len(contenu) > maxTailleFichier {
		return fmt.Errorf("fichier trop volumineux (max 64 Ko)")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	nom = filepath.Base(nom)
	if nom == "." || nom == ".." || nom == "" {
		return fmt.Errorf("nom de fichier invalide")
	}
	if _, existe := st.fichiers[nom]; !existe && len(st.fichiers) >= maxFichiersVirtuels {
		return fmt.Errorf("nombre maximal de fichiers virtuels atteint (%d)", maxFichiersVirtuels)
	}
	st.fichiers[nom] = contenu
	return nil
}

func (st *StockageFichiers) Lire(nom string) (string, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	c, ok := st.fichiers[filepath.Base(nom)]
	return c, ok
}

func (st *StockageFichiers) Noms() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	noms := make([]string, 0, len(st.fichiers))
	for f := range st.fichiers {
		noms = append(noms, f)
	}
	sort.Strings(noms)
	return noms
}

// Shell est un interpréteur restreint par équipe : pas de vrai shell système.
type Shell struct {
	CodeEquipe     string
	DossierContenu string
	Vol            *volcache.Cache
	Depot          *state.Depot
	repertoire     string // toujours /evidence
	stockage       *StockageFichiers
}

func NouveauShell(code, dossierContenu string, vol *volcache.Cache, depot *state.Depot) *Shell {
	return NouveauShellAvecStockage(code, dossierContenu, vol, depot, nil)
}

func NouveauShellAvecStockage(code, dossierContenu string, vol *volcache.Cache, depot *state.Depot, stockage *StockageFichiers) *Shell {
	if stockage == nil {
		stockage = NouveauStockageFichiers()
	}
	return &Shell{
		CodeEquipe: code, DossierContenu: dossierContenu, Vol: vol, Depot: depot,
		repertoire: "/evidence", stockage: stockage,
	}
}

// Banniere renvoie l'entête affiché à la connexion.
func (s *Shell) Banniere() string {
	return `┌──────────────────────────────────────────────────────────┐
│  tcc-ipnet · terminal d'analyse (commandes restreintes)  │
│  Preuves : /evidence   Dump : v <plugin> [--pid <PID>]   │
│  Tubes : | grep [-i|-n|-v] | head | tail | wc -l | jq    │
│  Aide : help                                             │
└──────────────────────────────────────────────────────────┘
`
}

// Invite renvoie le prompt du terminal.
func (s *Shell) Invite() string { return "analyste@tcc-ipnet:/evidence$ " }

// Executer exécute une ligne de commande (avec prise en charge des tubes |) et
// renvoie sa sortie, les actions de confinement validées et une éventuelle erreur.
func (s *Shell) Executer(ligne string) (string, []string, error) {
	ligne = strings.TrimSpace(ligne)
	if ligne == "" {
		return "", nil, nil
	}
	// Gestion simple des hérédocs : cat > fichier <<'EOF'
	if strings.HasPrefix(ligne, "cat >") && strings.Contains(ligne, "<<") {
		return "[[HEREDOC]] " + ligne, nil, nil // signal au gestionnaire WebSocket
	}
	etapes, err := decouperPipeline(ligne)
	if err != nil {
		return "", nil, err
	}
	if len(etapes) == 0 {
		return "", nil, nil
	}
	parties := decouperCommande(etapes[0])
	if len(parties) == 0 {
		return "", nil, nil
	}
	out, autos, err := s.executerCommande(parties[0], parties[1:])
	if err != nil {
		return "", nil, err
	}
	if len(etapes) == 1 {
		return out, autos, nil
	}
	if out == "[[CLEAR]]" || strings.HasPrefix(out, "[[HEREDOC]]") {
		return "", nil, fmt.Errorf("commande non connectable en tube : %s", parties[0])
	}
	courant := retirerANSI(out)
	for i := 1; i < len(etapes); i++ {
		courant, err = executerFiltre(etapes[i], courant, i == len(etapes)-1)
		if err != nil {
			return "", nil, err
		}
	}
	return courant, autos, nil
}

func (s *Shell) executerCommande(commande string, args []string) (string, []string, error) {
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
		if err != nil {
			return "", nil, err
		}
		return formaterSortieVol(args, out), nil, nil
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

const (
	maxTailleFichier    = 64 * 1024
	maxFichiersVirtuels = 10
)

// EcrireFichier enregistre un fichier virtuel créé par la ou le stagiaire.
func (s *Shell) EcrireFichier(nom, contenu string) error {
	return s.stockage.Ecrire(nom, contenu)
}

func (s *Shell) commandeKubectl(args []string) (string, []string, error) {
	// Si apply -f fichier, on charge le fichier virtuel dans NetpolYaml pour la netpol
	drapeauxAuto := []string{}
	netpolYAML := ""
	// apply -f netpol.yaml
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-f" && args[i+1] != "-" {
			contenu, _ := s.stockage.Lire(args[i+1])
			if contenu == "" {
				return "", nil, fmt.Errorf("fichier introuvable : %s (créez-le avec cat > %s <<'EOF')", args[i+1], args[i+1])
			}
			netpolYAML = contenu
		}
	}
	var sortie string
	var action string
	_, err := s.Depot.MettreAJour(s.CodeEquipe, func(eq *state.Equipe) error {
		if netpolYAML != "" {
			eq.NetpolYaml = netpolYAML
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
	entrees = append(entrees, s.stockage.Noms()...)
	return strings.Join(entrees, "  ") + "\n", nil, nil
}

func (s *Shell) resoudre(chemin string) (string, error) {
	chemin = strings.TrimSpace(chemin)
	if chemin == "" {
		return "", fmt.Errorf("chemin manquant")
	}
	base := filepath.Base(chemin)
	// fichiers virtuels de l'équipe
	if c, ok := s.stockage.Lire(base); ok {
		return c, nil
	}
	// preuves réelles
	relatif := strings.TrimPrefix(chemin, "/evidence/")
	relatif = strings.TrimPrefix(relatif, "evidence/")
	complet := filepath.Join(s.DossierContenu, "evidence", relatif)
	// sécurité : le chemin doit rester sous evidence
	absEvidence, err := filepath.Abs(filepath.Join(s.DossierContenu, "evidence"))
	if err != nil {
		return "", fmt.Errorf("accès refusé")
	}
	absFichier, err := filepath.Abs(complet)
	if err != nil || (absFichier != absEvidence && !strings.HasPrefix(absFichier, absEvidence+string(filepath.Separator))) {
		return "", fmt.Errorf("accès refusé")
	}
	b, err := os.ReadFile(complet)
	if err != nil {
		if base == "." || base == ".." {
			return "", fmt.Errorf("accès refusé")
		}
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
	numLigne, inverser, rest, err := analyserArgsGrep(args)
	if err != nil {
		return "", nil, err
	}
	if len(rest) < 2 {
		return "", nil, fmt.Errorf("usage : grep [-i|-n|-v] <motif> <fichier>")
	}
	motif, fichier := rest[0], rest[1]
	c, err := s.resoudre(fichier)
	if err != nil {
		return "", nil, err
	}
	return appliquerGrep(c, motif, numLigne, inverser, true), nil, nil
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
	return filtrerJQ(filtre, c), nil, nil
}

func filtrerJQ(filtre, c string) string {
	switch {
	case filtre == ".":
		return formaterJSONOuJSONL(c)
	case strings.Contains(filtre, ".rule") || filtre == ".[].rule":
		var b strings.Builder
		for _, ligne := range strings.Split(c, "\n") {
			if strings.Contains(ligne, "\"rule\"") {
				b.WriteString(ligne + "\n")
			}
		}
		return b.String()
	case strings.Contains(filtre, "rule"):
		var b strings.Builder
		for _, ligne := range strings.Split(c, "\n") {
			if strings.Contains(strings.ToLower(ligne), "rule") {
				b.WriteString(ligne + "\n")
			}
		}
		return b.String()
	default:
		// repli : grep du filtre dans le JSON
		var b strings.Builder
		for _, ligne := range strings.Split(c, "\n") {
			if strings.Contains(ligne, filtre) {
				b.WriteString(ligne + "\n")
			}
		}
		if b.Len() == 0 {
			return formaterJSONOuJSONL(c)
		}
		return b.String()
	}
}

func formaterJSONOuJSONL(c string) string {
	trimmed := strings.TrimSpace(c)
	if trimmed == "" {
		return c
	}
	if json.Valid([]byte(trimmed)) {
		var buf bytes.Buffer
		if err := json.Indent(&buf, []byte(trimmed), "", "  "); err == nil {
			return buf.String() + "\n"
		}
	}
	lignes := strings.Split(trimmed, "\n")
	var objets []string
	for _, l := range lignes {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if !json.Valid([]byte(l)) {
			return c
		}
		var buf bytes.Buffer
		if err := json.Indent(&buf, []byte(l), "", "  "); err != nil {
			return c
		}
		objets = append(objets, buf.String())
	}
	if len(objets) > 0 {
		return strings.Join(objets, "\n\n") + "\n"
	}
	return c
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
  help                               cette aide
  ls / pwd / cat / grep [-i|-n|-v]   navigation et recherche dans /evidence
  jq <filtre> <fichier>              sous-ensemble jq (formate JSON et JSONL)
  v <plugin> [--pid N] [--full|--raw] Volatility 3 (cache aligné)
  decodeb64                          décode la ligne de commande PowerShell du lab
  kubectl …                          cluster simulé (get/describe/logs/delete/apply)
  cat > netpol.yaml <<'EOF'          créer un fichier pour kubectl apply -f
  Tubes :                            | grep [-i|-n|-v], | head [-n N], | tail [-n N], | wc [-l], | jq

Preuves utiles :
  k8s-audit.jsonl   falco-alerts.json
  memory-artifacts/kubeconfig-fragment.txt
  attack-manifests/malicious-pod.yaml
`
}

func retirerANSI(s string) string {
	return reANSI.ReplaceAllString(s, "")
}

func decouperPipeline(ligne string) ([]string, error) {
	var etapes []string
	var courant strings.Builder
	dansGuillemets := false
	guillemet := rune(0)
	for _, r := range ligne {
		switch {
		case dansGuillemets && r == guillemet:
			dansGuillemets = false
			courant.WriteRune(r)
		case !dansGuillemets && (r == '"' || r == '\''):
			dansGuillemets, guillemet = true, r
			courant.WriteRune(r)
		case !dansGuillemets && r == '|':
			segment := strings.TrimSpace(courant.String())
			if segment == "" {
				return nil, fmt.Errorf("syntaxe de tube invalide")
			}
			etapes = append(etapes, segment)
			courant.Reset()
		default:
			courant.WriteRune(r)
		}
	}
	dernier := strings.TrimSpace(courant.String())
	if len(etapes) > 0 && dernier == "" {
		return nil, fmt.Errorf("syntaxe de tube invalide")
	}
	if dernier != "" {
		etapes = append(etapes, dernier)
	}
	return etapes, nil
}

func executerFiltre(etape, entree string, dernier bool) (string, error) {
	parties := decouperCommande(etape)
	if len(parties) == 0 {
		return "", fmt.Errorf("commande de tube vide")
	}
	cmd, args := parties[0], parties[1:]
	switch cmd {
	case "grep":
		numLigne, inverser, rest, err := analyserArgsGrep(args)
		if err != nil {
			return "", err
		}
		if len(rest) < 1 {
			return "", fmt.Errorf("usage : | grep [-i|-n|-v] <motif>")
		}
		return appliquerGrep(entree, strings.Join(rest, " "), numLigne, inverser, dernier), nil
	case "head":
		n, err := analyserCompteLignes(args, 20)
		if err != nil {
			return "", err
		}
		return prendreLignes(entree, n, true), nil
	case "tail":
		n, err := analyserCompteLignes(args, 20)
		if err != nil {
			return "", err
		}
		return prendreLignes(entree, n, false), nil
	case "wc":
		return appliquerWC(args, entree), nil
	case "jq":
		filtre := "."
		if len(args) > 0 {
			filtre = strings.Trim(strings.Join(args, " "), "'\"")
		}
		return filtrerJQ(filtre, entree), nil
	default:
		return "", fmt.Errorf("commande non autorisée dans un tube : %s", cmd)
	}
}

func analyserArgsGrep(args []string) (numLigne, inverser bool, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if len(a) > 1 && strings.HasPrefix(a, "-") && a != "--" {
			for _, f := range a[1:] {
				switch f {
				case 'i':
					// insensible à la casse par défaut
				case 'n':
					numLigne = true
				case 'v':
					inverser = true
				default:
					return false, false, nil, fmt.Errorf("option grep non prise en charge : -%c", f)
				}
			}
			continue
		}
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		rest = append(rest, args[i:]...)
		break
	}
	return numLigne, inverser, rest, nil
}

func appliquerGrep(entree, motif string, numLigne, inverser, surligner bool) string {
	if entree == "" {
		return ""
	}
	lignes := strings.Split(strings.TrimSuffix(entree, "\n"), "\n")
	motifMin := strings.ToLower(motif)
	var reMotif *regexp.Regexp
	if surligner && !inverser && motif != "" {
		reMotif, _ = regexp.Compile("(?i)" + regexp.QuoteMeta(motif))
	}
	var b strings.Builder
	for i, l := range lignes {
		contient := strings.Contains(strings.ToLower(l), motifMin)
		if (contient && !inverser) || (!contient && inverser) {
			sortie := l
			if reMotif != nil {
				sortie = reMotif.ReplaceAllStringFunc(sortie, func(m string) string {
					return "\x1b[1;33m" + m + "\x1b[0m"
				})
			}
			if numLigne {
				b.WriteString(fmt.Sprintf("%d:", i+1))
			}
			b.WriteString(sortie)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func analyserCompteLignes(args []string, defaut int) (int, error) {
	if len(args) == 0 {
		return defaut, nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-n" {
			if i+1 >= len(args) {
				return 0, fmt.Errorf("nombre de lignes manquant après -n")
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 {
				return 0, fmt.Errorf("nombre de lignes invalide : %s", args[i+1])
			}
			return n, nil
		}
		if strings.HasPrefix(a, "-n") {
			n, err := strconv.Atoi(a[2:])
			if err != nil || n < 0 {
				return 0, fmt.Errorf("nombre de lignes invalide : %s", a)
			}
			return n, nil
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			n, err := strconv.Atoi(a[1:])
			if err != nil || n < 0 {
				return 0, fmt.Errorf("nombre de lignes invalide : %s", a)
			}
			return n, nil
		}
	}
	return defaut, nil
}

func prendreLignes(entree string, n int, depuisDebut bool) string {
	if entree == "" || n <= 0 {
		return ""
	}
	lignes := strings.Split(strings.TrimSuffix(entree, "\n"), "\n")
	if n >= len(lignes) {
		return strings.Join(lignes, "\n") + "\n"
	}
	if depuisDebut {
		return strings.Join(lignes[:n], "\n") + "\n"
	}
	return strings.Join(lignes[len(lignes)-n:], "\n") + "\n"
}

func appliquerWC(args []string, entree string) string {
	lignes := 0
	if entree != "" {
		lignes = strings.Count(entree, "\n")
		if !strings.HasSuffix(entree, "\n") {
			lignes++
		}
	}
	for _, a := range args {
		if a == "-l" {
			return fmt.Sprintf("%d\n", lignes)
		}
	}
	mots := len(strings.Fields(entree))
	return fmt.Sprintf("%d lignes  %d mots  %d octets\n", lignes, mots, len(entree))
}

func formaterSortieVol(args []string, brut string) string {
	full, raw := false, false
	plugin := ""
	for _, a := range args {
		switch {
		case a == "--raw":
			raw = true
		case a == "--full":
			full = true
		case !strings.HasPrefix(a, "-") && plugin == "":
			plugin = strings.ToLower(a)
		}
	}
	if raw {
		return brut
	}

	lignes := strings.Split(strings.TrimRight(brut, "\r\n"), "\n")
	headerIdx := -1
	for i := 0; i < len(lignes) && i < 6; i++ {
		if strings.Contains(lignes[i], "\t") {
			headerIdx = i
			break
		}
	}
	if headerIdx < 0 {
		return brut
	}

	headerCols := strings.Split(lignes[headerIdx], "\t")
	colIdx := map[string]int{}
	for i, c := range headerCols {
		colIdx[strings.ToLower(strings.TrimSpace(c))] = i
	}

	var banner []string
	for i := 0; i < headerIdx; i++ {
		if strings.TrimSpace(lignes[i]) != "" {
			banner = append(banner, lignes[i])
		}
	}

	var rows [][]string
	var notes []string
	for i := headerIdx + 1; i < len(lignes); i++ {
		l := lignes[i]
		if strings.TrimSpace(l) == "" {
			continue
		}
		if !strings.Contains(l, "\t") {
			notes = append(notes, l)
			continue
		}
		rows = append(rows, strings.Split(l, "\t"))
	}

	var headers []string
	var table [][]string
	var rowColors []string

	if !full {
		switch plugin {
		case "windows.pstree", "windows.pslist":
			headers = []string{"PID", "PPID", "IMAGE", "CREATE TIME", "CMD"}
			iPID, iPPID := colIdx["pid"], colIdx["ppid"]
			iImg, hasImg := colIdx["imagefilename"]
			iTime, hasTime := colIdx["createtime"]
			iCmd, hasCmd := colIdx["cmd"]
			for _, r := range rows {
				pid := cellule(r, iPID)
				ppid := cellule(r, iPPID)
				img := ""
				if hasImg {
					img = cellule(r, iImg)
				}
				ct := ""
				if hasTime {
					ct = raccourcirHorodatage(cellule(r, iTime))
				}
				cmd := ""
				if hasCmd {
					cmd = cellule(r, iCmd)
				}
				table = append(table, []string{pid, ppid, img, ct, cmd})
			}
		case "windows.netscan":
			headers = []string{"PROTO", "LOCAL", "FOREIGN", "STATE", "PID", "OWNER", "CREATED"}
			iProto := colIdx["proto"]
			iLAddr, iLPort := colIdx["localaddr"], colIdx["localport"]
			iFAddr, iFPort := colIdx["foreignaddr"], colIdx["foreignport"]
			iState, iPID := colIdx["state"], colIdx["pid"]
			iOwner, iCreated := colIdx["owner"], colIdx["created"]
			for _, r := range rows {
				st := cellule(r, iState)
				table = append(table, []string{
					cellule(r, iProto),
					joindreHotePort(cellule(r, iLAddr), cellule(r, iLPort)),
					joindreHotePort(cellule(r, iFAddr), cellule(r, iFPort)),
					st,
					cellule(r, iPID),
					cellule(r, iOwner),
					raccourcirHorodatage(cellule(r, iCreated)),
				})
				if strings.EqualFold(st, "ESTABLISHED") {
					rowColors = append(rowColors, "\x1b[1;32m")
				} else {
					rowColors = append(rowColors, "")
				}
			}
		case "windows.cmdline":
			headers = []string{"PID", "PROCESS", "ARGS"}
			iPID, iProc, iArgs := colIdx["pid"], colIdx["process"], colIdx["args"]
			for _, r := range rows {
				table = append(table, []string{cellule(r, iPID), cellule(r, iProc), cellule(r, iArgs)})
			}
		case "windows.envars":
			headers = []string{"PID", "PROCESS", "VARIABLE", "VALUE"}
			iPID, iProc := colIdx["pid"], colIdx["process"]
			iVar, iVal := colIdx["variable"], colIdx["value"]
			for _, r := range rows {
				table = append(table, []string{cellule(r, iPID), cellule(r, iProc), cellule(r, iVar), cellule(r, iVal)})
			}
		case "windows.info":
			headers = []string{"VARIABLE", "VALUE"}
			iVar, iVal := colIdx["variable"], colIdx["value"]
			for _, r := range rows {
				table = append(table, []string{cellule(r, iVar), cellule(r, iVal)})
			}
		}
	}

	if len(headers) == 0 {
		headers = make([]string, len(headerCols))
		for i, c := range headerCols {
			headers[i] = strings.ToUpper(strings.TrimSpace(c))
		}
		table = rows
	}

	// Calcule la largeur de chaque colonne sauf la dernière (jamais tronquée ni complétée).
	largeurs := make([]int, len(headers))
	for i, h := range headers {
		largeurs[i] = len(h)
	}
	for _, r := range table {
		for i := 0; i < len(headers)-1 && i < len(r); i++ {
			if len(r[i]) > largeurs[i] {
				largeurs[i] = len(r[i])
			}
		}
	}

	var b strings.Builder
	for _, bl := range banner {
		b.WriteString("\x1b[2m")
		b.WriteString(bl)
		b.WriteString("\x1b[0m\n")
	}
	hdrLine := alignerLigne(headers, largeurs)
	b.WriteString("\x1b[1;36m")
	b.WriteString(hdrLine)
	b.WriteString("\x1b[0m\n")
	sepLen := min(len(hdrLine), 100)
	b.WriteString("\x1b[2m")
	b.WriteString(strings.Repeat("─", sepLen))
	b.WriteString("\x1b[0m\n")

	for idx, r := range table {
		ligne := alignerLigne(r, largeurs)
		if idx < len(rowColors) && rowColors[idx] != "" {
			b.WriteString(rowColors[idx])
			b.WriteString(ligne)
			b.WriteString("\x1b[0m\n")
		} else {
			b.WriteString(ligne)
			b.WriteByte('\n')
		}
	}
	for _, n := range notes {
		b.WriteString(n)
		b.WriteByte('\n')
	}
	if !full && plugin == "windows.envars" && len(table) > 120 {
		b.WriteString(fmt.Sprintf("\x1b[2mAstuce : %d lignes affichées — filtrez avec `v windows.envars --pid <PID>` ou `v windows.envars | grep <terme>`.\x1b[0m\n", len(table)))
	}
	return b.String()
}

func cellule(r []string, idx int) string {
	if idx < 0 || idx >= len(r) {
		return ""
	}
	return strings.TrimSpace(r[idx])
}

func raccourcirHorodatage(s string) string {
	s = strings.TrimSuffix(s, ".000000 UTC")
	return strings.TrimSuffix(s, " UTC")
}

func joindreHotePort(hote, port string) string {
	if hote == "" {
		return port
	}
	if hote == "*" && (port == "" || port == "0") {
		return "*"
	}
	if port == "" {
		return hote
	}
	if strings.Contains(hote, ":") && !strings.HasPrefix(hote, "[") {
		return "[" + hote + "]:" + port
	}
	return hote + ":" + port
}

func alignerLigne(cols []string, largeurs []int) string {
	var b strings.Builder
	dernier := len(largeurs) - 1
	for i := 0; i < len(largeurs); i++ {
		val := ""
		if i < len(cols) {
			val = cols[i]
		}
		if i == dernier {
			b.WriteString(val)
			break
		}
		b.WriteString(val)
		ecart := largeurs[i] - len(val) + 2
		if ecart < 2 {
			ecart = 2
		}
		b.WriteString(strings.Repeat(" ", ecart))
	}
	return strings.TrimRight(b.String(), " ")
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
