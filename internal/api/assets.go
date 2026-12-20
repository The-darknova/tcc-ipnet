package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var reAttrAsset = regexp.MustCompile(`(href|src)=("([^"]+)"|'([^']+)')`)

type fichierAsset struct {
	contenu     []byte
	contentType string
	etag        string
	modTime     time.Time
}

// catalogueAssets indexe les fichiers statiques sous web/, calcule une empreinte
// SHA-256 par contenu pour chaque ressource (CSS/JS/vendor…), réécrit les pages
// HTML avec ces URL hachées et applique des en-têtes de cache adaptés à Cloudflare.
type catalogueAssets struct {
	racine    string
	basePath  string
	parHache  map[string]*fichierAsset // ex. "js/app.<hash>.js"
	parOrig   map[string]*fichierAsset // ex. "js/app.js" (repli sans cache long)
	hacheDe   map[string]string        // ex. "js/app.js" -> "js/app.<hash>.js"
	pagesHTML map[string][]byte        // ex. "index.html" -> HTML réécrit
}

func resoudreDossierWeb(webDir, contentDir string) string {
	candidats := []string{}
	if webDir != "" {
		candidats = append(candidats, webDir)
	}
	candidats = append(candidats, "web")
	if contentDir != "" {
		candidats = append(candidats, filepath.Join(filepath.Dir(contentDir), "web"))
	}
	for _, c := range candidats {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			return c
		}
	}
	if webDir != "" {
		return webDir
	}
	return "web"
}

func chargerCatalogueAssets(racine, basePath string) (*catalogueAssets, error) {
	cat := &catalogueAssets{
		racine:    racine,
		basePath:  strings.TrimRight(basePath, "/"),
		parHache:  map[string]*fichierAsset{},
		parOrig:   map[string]*fichierAsset{},
		hacheDe:   map[string]string{},
		pagesHTML: map[string][]byte{},
	}

	var fichiersHTML []string
	err := filepath.WalkDir(racine, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != racine && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		relFS, err := filepath.Rel(racine, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relFS)
		if strings.EqualFold(path.Ext(rel), ".html") {
			fichiersHTML = append(fichiersHTML, rel)
			return nil
		}
		contenu, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var modTime time.Time
		if info, err := d.Info(); err == nil {
			modTime = info.ModTime().UTC()
		}
		somme := sha256.Sum256(contenu)
		empreinte := hex.EncodeToString(somme[:6]) // 12 caractères hex
		hache := ajouterEmpreinte(rel, empreinte)

		asset := &fichierAsset{
			contenu:     contenu,
			contentType: typeContenu(rel),
			etag:        `"` + empreinte + `"`,
			modTime:     modTime,
		}
		cat.parHache[hache] = asset
		cat.parOrig[rel] = asset
		cat.hacheDe[rel] = hache
		return nil
	})
	if err != nil {
		return nil, err
	}

	prefixe := cat.basePath + "/"
	for _, rel := range fichiersHTML {
		brut, err := os.ReadFile(filepath.Join(racine, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		cat.pagesHTML[rel] = cat.reecrireHTML(brut, prefixe)
	}
	return cat, nil
}

func ajouterEmpreinte(rel, empreinte string) string {
	ext := path.Ext(rel)
	if ext == "" {
		return rel + "." + empreinte
	}
	sansExt := strings.TrimSuffix(rel, ext)
	return sansExt + "." + empreinte + ext
}

func (c *catalogueAssets) reecrireHTML(brut []byte, prefixe string) []byte {
	return reAttrAsset.ReplaceAllFunc(brut, func(match []byte) []byte {
		sous := reAttrAsset.FindSubmatch(match)
		if len(sous) < 5 {
			return match
		}
		attr := string(sous[1])
		guillemet := `"`
		val := string(sous[3])
		if len(sous[4]) > 0 {
			guillemet = `'`
			val = string(sous[4])
		}
		cle := strings.TrimPrefix(strings.TrimPrefix(val, "./"), "/")
		hache, ok := c.hacheDe[cle]
		if !ok {
			return match
		}
		return []byte(attr + "=" + guillemet + prefixe + hache + guillemet)
	})
}

func (c *catalogueAssets) servirPageHTML(w http.ResponseWriter, r *http.Request, nom string) {
	page, ok := c.pagesHTML[nom]
	if !ok {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("CDN-Cache-Control", "no-store")
	w.Header().Set("Cloudflare-CDN-Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(page)
	}
}

func (c *catalogueAssets) servir(w http.ResponseWriter, r *http.Request, chemin string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "méthode non autorisée", http.StatusMethodNotAllowed)
		return
	}
	if chemin == "" || chemin == "/" {
		c.servirPageHTML(w, r, "index.html")
		return
	}
	if chemin == "/admin" || chemin == "/admin/" {
		c.servirPageHTML(w, r, "admin.html")
		return
	}
	if chemin == "/dashboard" || chemin == "/dashboard/" {
		c.servirPageHTML(w, r, "dashboard.html")
		return
	}

	rel := strings.TrimPrefix(path.Clean("/"+chemin), "/")
	if _, ok := c.pagesHTML[rel]; ok {
		c.servirPageHTML(w, r, rel)
		return
	}
	if asset, ok := c.parHache[rel]; ok {
		w.Header().Set("Content-Type", asset.contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("ETag", asset.etag)
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeContent(w, r, path.Base(rel), asset.modTime, bytes.NewReader(asset.contenu))
		return
	}
	if asset, ok := c.parOrig[rel]; ok {
		w.Header().Set("Content-Type", asset.contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("ETag", asset.etag)
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		w.Header().Set("CDN-Cache-Control", "no-store")
		w.Header().Set("Cloudflare-CDN-Cache-Control", "no-store")
		http.ServeContent(w, r, path.Base(rel), asset.modTime, bytes.NewReader(asset.contenu))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.NotFound(w, r)
}

func typeContenu(nom string) string {
	switch strings.ToLower(path.Ext(nom)) {
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json; charset=utf-8"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	default:
		if t := mime.TypeByExtension(path.Ext(nom)); t != "" {
			return t
		}
		return "application/octet-stream"
	}
}
