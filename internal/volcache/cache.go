package volcache

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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
	cle := normaliser(args)
	c.mu.Lock()
	fichier, trouve := c.index[cle]
	if !trouve {
		// essai sans options de PID
		for k, f := range c.index {
			if strings.HasPrefix(cle, k) || k == args[0] {
				fichier, trouve = f, true
				break
			}
		}
		// correspondance sur le plugin seul
		if !trouve && len(args) > 0 {
			if f, ok := c.index[args[0]]; ok {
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
		return string(b), nil
	}
	if !c.reel {
		return "", fmt.Errorf("commande non mise en cache : vol %s\nAstuce : v windows.info | windows.pstree | windows.cmdline | windows.netscan | windows.envars", cle)
	}
	// vol réel, concurrence limitée
	c.ouvriers <- struct{}{}
	defer func() { <-c.ouvriers }()
	cmd := exec.Command("vol", append([]string{"-q", "-f", c.dump}, args...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
