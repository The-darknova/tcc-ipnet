package volcache

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	pluginsVolAutorises = map[string]bool{
		"windows.info":              true,
		"windows.pstree":            true,
		"windows.pslist":            true,
		"windows.cmdline":           true,
		"windows.netscan":           true,
		"windows.envars":            true,
		"windows.malfind":           true,
		"windows.registry.printkey": true,
	}
	reChiffres = regexp.MustCompile(`^[0-9]+$`)
)

// Cache associe des commandes Volatility à des sorties pré-enregistrées.
type Cache struct {
	dossier  string
	index    map[string]string
	reel     bool
	dump     string
	ouvriers chan struct{}
	mu       sync.Mutex
}

func Nouveau(dossierContenu string, reel bool, dump string, ouvriers int) (*Cache, error) {
	dossier := filepath.Join(dossierContenu, "evidence", "vol-cache")
	c := &Cache{dossier: dossier, index: map[string]string{}, reel: reel && dump != "", dump: dump}
	if ouvriers < 1 {
		ouvriers = 1
	}
	c.ouvriers = make(chan struct{}, ouvriers)
	cheminIndex := filepath.Join(dossier, "index.json")
	b, err := os.ReadFile(cheminIndex)
	if err != nil {
		return c, nil // cache vide acceptable
	}
	_ = json.Unmarshal(b, &c.index)
	// ignore les clés de commentaire
	for k := range c.index {
		if strings.HasPrefix(k, "_") {
			delete(c.index, k)
		}
	}
	return c, nil
}

func normaliser(args []string) string {
	return strings.Join(args, " ")
}

// Executer renvoie la sortie mise en cache pour une commande Volatility.
func (c *Cache) Executer(args []string) (string, error) {
	pluginArgs, pid, err := analyserArgsVol(args)
	if err != nil {
		return "", err
	}
	cle := normaliser(pluginArgs)
	c.mu.Lock()
	fichier, trouve := c.index[cle]
	if !trouve {
		// essai sans options de PID
		for k, f := range c.index {
			if strings.HasPrefix(cle, k) || k == pluginArgs[0] {
				fichier, trouve = f, true
				break
			}
		}
		// correspondance sur le plugin seul
		if !trouve {
			if f, ok := c.index[pluginArgs[0]]; ok {
				fichier, trouve = f, true
			}
		}
	}
	c.mu.Unlock()
	if trouve {
		b, err := os.ReadFile(filepath.Join(c.dossier, fichier))
		if err != nil {
			return "", err
		}
		sortie := string(b)
		if pid != "" {
			sortie = filtrerParPID(sortie, pid)
		}
		return sortie, nil
	}
	if !c.reel {
		return "", fmt.Errorf("commande non mise en cache : vol %s\nAstuce : v windows.info | windows.pstree | windows.cmdline | windows.netscan | windows.envars", cle)
	}
	realArgs := append([]string{}, pluginArgs...)
	if pid != "" {
		realArgs = append(realArgs, "--pid", pid)
	}
	if err := validerArgsVol(realArgs); err != nil {
		return "", err
	}
	// vol réel, concurrence limitée
	c.ouvriers <- struct{}{}
	defer func() { <-c.ouvriers }()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "vol", append([]string{"-q", "-f", c.dump}, realArgs...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func analyserArgsVol(args []string) (pluginArgs []string, pid string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--full" || a == "--raw":
			continue
		case a == "--pid" || a == "-p":
			if i+1 >= len(args) {
				return nil, "", fmt.Errorf("valeur manquante après %s", a)
			}
			pid = strings.TrimSpace(args[i+1])
			i++
		case strings.HasPrefix(a, "--pid="):
			pid = strings.TrimSpace(strings.TrimPrefix(a, "--pid="))
		default:
			pluginArgs = append(pluginArgs, a)
		}
	}
	if len(pluginArgs) == 0 {
		return nil, "", fmt.Errorf("usage : v <plugin> [--pid <PID>] [--full|--raw]\nAstuce : v windows.info | windows.pstree | windows.cmdline | windows.netscan | windows.envars")
	}
	if pid != "" && !reChiffres.MatchString(pid) {
		return nil, "", fmt.Errorf("PID invalide : %s", pid)
	}
	return pluginArgs, pid, nil
}

func filtrerParPID(contenu, pid string) string {
	lignes := strings.Split(strings.TrimRight(contenu, "\r\n"), "\n")
	headerIdx := -1
	pidCol, ppidCol := -1, -1
	for i, l := range lignes {
		if strings.Contains(l, "\t") {
			headerIdx = i
			cols := strings.Split(l, "\t")
			for c, nom := range cols {
				n := strings.TrimSpace(nom)
				if strings.EqualFold(n, "PID") {
					pidCol = c
				} else if strings.EqualFold(n, "PPID") {
					ppidCol = c
				}
			}
			break
		}
	}
	if headerIdx < 0 {
		return contenu
	}

	var out []string
	dataStart := headerIdx + 1
	for i := 0; i <= headerIdx; i++ {
		out = append(out, lignes[i])
	}
	for dataStart < len(lignes) && strings.TrimSpace(lignes[dataStart]) == "" {
		out = append(out, lignes[dataStart])
		dataStart++
	}

	trouves := 0
	for i := dataStart; i < len(lignes); i++ {
		l := lignes[i]
		if strings.TrimSpace(l) == "" {
			continue
		}
		cols := strings.Split(l, "\t")
		match := false
		if pidCol >= 0 && pidCol < len(cols) {
			v := strings.TrimSpace(strings.TrimLeft(cols[pidCol], "* "))
			if v == pid {
				match = true
			}
		}
		if !match && ppidCol >= 0 && ppidCol < len(cols) {
			if strings.TrimSpace(cols[ppidCol]) == pid {
				match = true
			}
		}
		if !match && pidCol < 0 && ppidCol < 0 && len(cols) > 0 {
			if strings.TrimSpace(strings.TrimLeft(cols[0], "* ")) == pid {
				match = true
			}
		}
		if match {
			out = append(out, l)
			trouves++
		}
	}
	if trouves == 0 {
		out = append(out, fmt.Sprintf("(aucune entrée trouvée pour le PID %s)", pid))
	}
	return strings.Join(out, "\n") + "\n"
}

func validerArgsVol(args []string) error {
	if len(args) == 0 || !pluginsVolAutorises[args[0]] {
		return fmt.Errorf("plugin Volatility non autorisé")
	}
	for i := 1; i < len(args); i += 2 {
		if args[i] != "--pid" || i+1 >= len(args) || !reChiffres.MatchString(args[i+1]) {
			return fmt.Errorf("argument Volatility non autorisé : %s", args[i])
		}
	}
	return nil
}
