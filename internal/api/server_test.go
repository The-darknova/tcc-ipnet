package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/The-darknova/tcc-ipnet/internal/config"
	"github.com/The-darknova/tcc-ipnet/internal/scoring"
	"github.com/The-darknova/tcc-ipnet/internal/state"
	"github.com/The-darknova/tcc-ipnet/internal/volcache"
	"github.com/gorilla/websocket"
)

func nouveauServeurTest(t *testing.T) (*Serveur, *httptest.Server) {
	t.Helper()
	racine, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	contentDir := filepath.Join(racine, "content")
	depot, err := state.Nouveau(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	depot.ConfigurerLimites(20, 12*time.Hour)
	moteur, err := scoring.Charger(contentDir)
	if err != nil {
		t.Fatal(err)
	}
	vol, err := volcache.Nouveau(contentDir, false, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		BasePath:   "/tcc-ipnet",
		DataDir:    t.TempDir(),
		ContentDir: contentDir,
		AdminToken: "admin-test",
		KyvernoBin: filepath.Join(racine, "bin", "kyverno"),
		SessionTTL: 12 * time.Hour,
		MaxTeams:   20,
	}
	srv, err := Nouveau(cfg, depot, moteur, vol)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Gestionnaire())
	t.Cleanup(ts.Close)
	return srv, ts
}

func postJSON(t *testing.T, url string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestConfigSansFuites(t *testing.T) {
	srv, ts := nouveauServeurTest(t)
	resp, err := http.Get(ts.URL + "/tcc-ipnet/api/config")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var raw bytes.Buffer
	_, _ = raw.ReadFrom(resp.Body)
	corps := raw.String()
	corpsMin := strings.ToLower(corps)

	// Aucune réponse de flags.json ne doit apparaître dans /api/config
	for id, st := range srv.Moteur.Bareme.Etapes {
		for _, rep := range st.Reponses {
			if strings.Contains(corpsMin, strings.ToLower(rep)) {
				t.Fatalf("/api/config expose la réponse %q de l'étape %s", rep, id)
			}
		}
	}

	// Aucun IOC sensible ne doit apparaître (sauf les 4 clés publiques et le namespace finance déjà dans l'énoncé)
	publics := map[string]bool{
		"ENTREPRISE": true, "HOTE": true, "UTILISATEUR": true, "PARENT": true, "K8S_NS": true,
	}
	for k, v := range srv.Moteur.Bareme.IOCs {
		if publics[k] {
			continue
		}
		if strings.Contains(corpsMin, strings.ToLower(v)) {
			t.Fatalf("/api/config expose l'IOC sensible %s=%q", k, v)
		}
	}

	// Aucun indice, explication, attaque ni résumé d'attaque verrouillé
	for _, marqueur := range []string{`"indices":[`, `"explication":`, `"resumeAttaque":`, `"modeleNetpol":`, `"attaque":[`} {
		if strings.Contains(corps, marqueur) {
			t.Fatalf("/api/config expose un champ verrouillé %s", marqueur)
		}
	}
}

func TestParcoursCompletEtScoring(t *testing.T) {
	srv, ts := nouveauServeurTest(t)
	base := ts.URL + "/tcc-ipnet"
	codeAcces := srv.Depot.Code()

	status, eq := postJSON(t, base+"/api/join", map[string]string{"code": codeAcces, "nom": "Sentinelles"})
	if status != 200 {
		t.Fatalf("join status=%d body=%+v", status, eq)
	}
	session := eq["code"].(string)

	// Révéler un indice sur a1-1 puis répondre juste -> 85 pts
	status, eq = postJSON(t, base+"/api/hint", map[string]string{"code": session, "etape": "a1-1"})
	if status != 200 {
		t.Fatalf("hint status=%d", status)
	}
	indicesDevoiles := eq["indicesDevoiles"].(map[string]any)
	if len(indicesDevoiles["a1-1"].([]any)) != 1 {
		t.Fatalf("indice non révélé : %+v", indicesDevoiles)
	}
	// La réponse d'une étape manuelle résolue débloque son explication et bloque d'autres indices
	reponses := []struct{ etape, rep string }{
		{"a1-1", "powershell.exe"},
		{"a1-2", "updater.exe"},
		{"a1-3", "11.0.0.180:8443"},
		{"a1-4", "compta-backup"},
		{"a2-1", "node-exporter-sync"},
		{"a2-2", "registry.nordik.internal/tools/xmrig-lab:3.2"},
		{"a2-3", "Privileged Container Launched"},
		{"a2-4", "nordik-postgres-uri"},
	}
	for _, r := range reponses {
		st, rep := postJSON(t, base+"/api/answer", map[string]string{"code": session, "etape": r.etape, "reponse": r.rep})
		if st != 200 || rep["ok"] != true {
			t.Fatalf("answer %s : status=%d rep=%+v", r.etape, st, rep)
		}
	}

	// Indice supplémentaire après résolution sur a1-1 : refusé silencieusement (reste à 1)
	_, eq = postJSON(t, base+"/api/hint", map[string]string{"code": session, "etape": "a1-1"})
	if len(eq["indicesDevoiles"].(map[string]any)["a1-1"].([]any)) != 1 {
		t.Fatal("un indice a été ajouté après résolution")
	}
	// Plafond d'indices sur une étape inexistante -> 400
	stErr, _ := postJSON(t, base+"/api/hint", map[string]string{"code": session, "etape": "inexistante"})
	if stErr != 400 {
		t.Fatalf("étape inconnue attendue 400, obtenu %d", stErr)
	}

	// Politique faible puis politique modèle (avant confinement pour vérifier FinLe dans n'importe quel ordre)
	faible, _ := os.ReadFile(filepath.Join(srv.Cfg.ContentDir, "policies", "weak-policy.yaml"))
	st, polRes := postJSON(t, base+"/api/policy", map[string]string{"code": session, "yaml": string(faible)})
	if st != 200 {
		t.Fatalf("policy weak status=%d", st)
	}
	ptsFaible := int(polRes["resultat"].(map[string]any)["points"].(float64))

	modele, _ := os.ReadFile(filepath.Join(srv.Cfg.ContentDir, "policies", "template-kyverno.yaml"))
	st, polRes = postJSON(t, base+"/api/policy", map[string]string{"code": session, "yaml": string(modele)})
	if st != 200 {
		t.Fatalf("policy strong status=%d", st)
	}
	ptsModele := int(polRes["resultat"].(map[string]any)["points"].(float64))
	if ptsModele <= ptsFaible {
		t.Fatalf("la politique modèle doit dépasser la faible : faible=%d modèle=%d", ptsFaible, ptsModele)
	}
	eqApresPol := polRes["equipe"].(map[string]any)
	a34 := eqApresPol["etapes"].(map[string]any)["a3-4"].(map[string]any)
	if int(a34["points"].(float64)) != ptsModele {
		t.Fatalf("a3-4 non mis à jour : %d != %d", int(a34["points"].(float64)), ptsModele)
	}

	// Confinement + doublon netpol -> finLe doit être renseigné après la 3e action
	for _, action := range []string{"delete-pod", "revoke", "netpol", "netpol"} {
		st, cRes := postJSON(t, base+"/api/contain", map[string]string{"code": session, "action": action})
		if st != 200 {
			t.Fatalf("contain %s status=%d", action, st)
		}
		eq = cRes["equipe"].(map[string]any)
	}
	if eq["finLe"] == nil || eq["finLe"].(float64) == 0 {
		t.Fatalf("finLe non renseigné après confinement post-politique : %+v", eq)
	}
	if len(eq["cluster"].(map[string]any)["politiquesReseau"].([]any)) != 1 {
		t.Fatalf("netpol dupliquée : %+v", eq["cluster"])
	}
	if eq["resumeAttaque"] == nil {
		t.Fatal("resumeAttaque attendu à la fin du parcours")
	}

	// Vérifier le classement sans double comptage : 85 + 7*100 + 3*50 + ptsModele = 935 + ptsModele
	lb := srv.Depot.Classement()
	attendu := 85 + 7*100 + 3*50 + ptsModele
	if len(lb) != 1 || lb[0]["points"].(int) != attendu {
		t.Fatalf("score classement attendu %d, obtenu %+v", attendu, lb)
	}
}

func TestAdminAuthEtMethodes(t *testing.T) {
	_, ts := nouveauServeurTest(t)
	base := ts.URL + "/tcc-ipnet"

	// Sans jeton ou jeton en query string -> 403
	for _, u := range []string{base + "/api/admin/codes", base + "/api/admin/codes?token=admin-test"} {
		r, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("%s : attendu 403, obtenu %d", u, r.StatusCode)
		}
	}

	// Avec en-tête valide -> 200
	req, _ := http.NewRequest(http.MethodGet, base+"/api/admin/codes", nil)
	req.Header.Set("X-Admin-Token", "admin-test")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatalf("admin valid header : status=%d", r.StatusCode)
	}

	// Méthodes HTTP interdites -> 405
	for _, ep := range []string{"/api/join", "/api/answer", "/api/hint", "/api/contain", "/api/policy"} {
		resp, err := http.Get(base + ep)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s : attendu 405, obtenu %d", ep, resp.StatusCode)
		}
	}
	st, _ := postJSON(t, base+"/api/config", map[string]string{})
	if st != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/config : attendu 405, obtenu %d", st)
	}
}

func TestWebSocketTerminal(t *testing.T) {
	srv, ts := nouveauServeurTest(t)
	base := ts.URL + "/tcc-ipnet"
	_, eq := postJSON(t, base+"/api/join", map[string]string{"code": srv.Depot.Code(), "nom": "WSBot"})
	session := eq["code"].(string)

	// Injecte une PolitiqueYaml préalable pour vérifier qu'elle reste intacte après apply netpol
	_, _ = srv.Depot.MettreAJour(session, func(e *state.Equipe) error {
		e.PolitiqueYaml = "kind: ClusterPolicy\n"
		return nil
	})

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/tcc-ipnet/api/ws?code=" + session

	// Cross-origin refusé (403)
	hdr := http.Header{}
	hdr.Set("Origin", "https://evil.example")
	if c, resp, err := websocket.DefaultDialer.Dial(wsURL, hdr); err == nil {
		c.Close()
		t.Fatal("WS cross-origin devait être refusée")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("WS cross-origin status=%v err=%v", resp, err)
	}

	// Client sans Origin autorisé
	c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial WS : %v", err)
	}
	defer c.Close()

	// Bannière initiale
	if _, _, err := c.ReadMessage(); err != nil {
		t.Fatal(err)
	}

	// Commande v sans argument : ne doit pas paniquer ni couper la connexion
	_ = c.WriteMessage(websocket.TextMessage, []byte("v"))
	_, msg, err := c.ReadMessage()
	if err != nil || !strings.Contains(string(msg), "usage") {
		t.Fatalf("v vide : err=%v msg=%q", err, string(msg))
	}

	// Heredoc mal formé (cat > <<) : pas de panic
	_ = c.WriteMessage(websocket.TextMessage, []byte("cat > <<"))
	_, msg, err = c.ReadMessage()
	if err != nil || !strings.Contains(string(msg), "EOF") {
		t.Fatalf("heredoc malformé : err=%v msg=%q", err, string(msg))
	}
	_ = c.WriteMessage(websocket.TextMessage, []byte("EOF"))
	if _, _, err := c.ReadMessage(); err != nil {
		t.Fatal(err)
	}

	// Heredoc valide + kubectl apply -f netpol.yaml
	_ = c.WriteMessage(websocket.TextMessage, []byte("cat > netpol.yaml <<'EOF'"))
	if _, _, err := c.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	for _, ligne := range []string{
		"apiVersion: networking.k8s.io/v1",
		"kind: NetworkPolicy",
		"EOF",
	} {
		_ = c.WriteMessage(websocket.TextMessage, []byte(ligne))
	}
	if _, msg, err = c.ReadMessage(); err != nil || !strings.Contains(string(msg), "fichier écrit") {
		t.Fatalf("fin heredoc : err=%v msg=%q", err, string(msg))
	}
	_ = c.WriteMessage(websocket.TextMessage, []byte("kubectl apply -f netpol.yaml"))
	_, msg, err = c.ReadMessage()
	if err != nil || !strings.Contains(string(msg), "NETPOL_APPLIED") {
		t.Fatalf("apply WS : err=%v msg=%q", err, string(msg))
	}

	eMaj, err := srv.Depot.Obtenir(session)
	if err != nil {
		t.Fatal(err)
	}
	if eMaj.PolitiqueYaml != "kind: ClusterPolicy\n" || !eMaj.Confinement.NetpolAppliquee {
		t.Fatalf("état final invalide : pol=%q netpol=%v", eMaj.PolitiqueYaml, eMaj.Confinement.NetpolAppliquee)
	}
}

func TestWebSocketKeepaliveEtReconnexion(t *testing.T) {
	srv, ts := nouveauServeurTest(t)
	srv.wsPingPeriod = 30 * time.Millisecond
	srv.wsPongWait = 120 * time.Millisecond
	srv.wsWriteWait = 2 * time.Second

	base := ts.URL + "/tcc-ipnet"
	_, eq := postJSON(t, base+"/api/join", map[string]string{"code": srv.Depot.Code(), "nom": "KeepaliveBot"})
	session := eq["code"].(string)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/tcc-ipnet/api/ws?code=" + session

	c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial WS : %v", err)
	}
	pingsRecus := 0
	defaultPing := c.PingHandler()
	c.SetPingHandler(func(appData string) error {
		pingsRecus++
		return defaultPing(appData)
	})

	// Bannière initiale sur la première connexion
	_, banniere, err := c.ReadMessage()
	if err != nil || !strings.Contains(string(banniere), "tcc-ipnet") {
		t.Fatalf("bannière attendue : err=%v msg=%q", err, string(banniere))
	}

	// Le client répond aux Pings du serveur pendant plus longtemps que wsPongWait
	// en échangeant des [[PING]] applicatifs : la connexion doit rester active.
	fin := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(fin) {
		if err := c.WriteMessage(websocket.TextMessage, []byte("[[PING]]")); err != nil {
			t.Fatalf("écriture [[PING]] : %v", err)
		}
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, msg, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("lecture [[PONG]] : %v", err)
		}
		if string(msg) != "[[PONG]]" {
			t.Fatalf("attendu [[PONG]], obtenu %q", string(msg))
		}
		time.Sleep(25 * time.Millisecond)
	}
	if pingsRecus == 0 {
		t.Fatal("aucun Ping WebSocket reçu du serveur pendant la période d'inactivité")
	}

	// [[PING]] pendant un heredoc ne doit pas polluer le fichier créé
	_ = c.WriteMessage(websocket.TextMessage, []byte("cat > keep.yaml <<'EOF'"))
	if _, _, err := c.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	_ = c.WriteMessage(websocket.TextMessage, []byte("ligne-1"))
	_ = c.WriteMessage(websocket.TextMessage, []byte("[[PING]]"))
	_, pong, err := c.ReadMessage()
	if err != nil || string(pong) != "[[PONG]]" {
		t.Fatalf("[[PONG]] attendu en heredoc : err=%v msg=%q", err, string(pong))
	}
	_ = c.WriteMessage(websocket.TextMessage, []byte("ligne-2"))
	_ = c.WriteMessage(websocket.TextMessage, []byte("EOF"))
	if _, msg, err := c.ReadMessage(); err != nil || !strings.Contains(string(msg), "keep.yaml") {
		t.Fatalf("écriture keep.yaml : err=%v msg=%q", err, string(msg))
	}
	c.Close()

	// Reconnexion avec reconnect=1 : pas de bannière répétée, mais fichiers virtuels préservés
	c2, _, err := websocket.DefaultDialer.Dial(wsURL+"&reconnect=1", nil)
	if err != nil {
		t.Fatalf("dial reconnect : %v", err)
	}
	defer c2.Close()

	_, invite, err := c2.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(invite), "commandes restreintes") {
		t.Fatalf("la reconnexion ne doit pas renvoyer la bannière : %q", string(invite))
	}
	if !strings.Contains(string(invite), "analyste@tcc-ipnet:/evidence$") {
		t.Fatalf("invite attendue à la reconnexion, obtenu %q", string(invite))
	}

	_ = c2.WriteMessage(websocket.TextMessage, []byte("cat keep.yaml"))
	_, contenu, err := c2.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contenu), "ligne-1\nligne-2\n") || strings.Contains(string(contenu), "[[PING]]") {
		t.Fatalf("contenu keep.yaml inattendu après reconnexion : %q", string(contenu))
	}

	// Après réinitialisation admin, un [[PING]] sur l'ancienne session doit fermer le WS
	reqReset, _ := http.NewRequest(http.MethodPost, base+"/api/admin/reset", strings.NewReader("{}"))
	reqReset.Header.Set("X-Admin-Token", "admin-test")
	respReset, err := http.DefaultClient.Do(reqReset)
	if err != nil {
		t.Fatal(err)
	}
	respReset.Body.Close()
	if respReset.StatusCode != http.StatusOK {
		t.Fatalf("reset status=%d", respReset.StatusCode)
	}
	_ = c2.WriteMessage(websocket.TextMessage, []byte("[[PING]]"))
	_ = c2.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	if _, _, err := c2.ReadMessage(); err == nil {
		t.Fatal("le WS d'une session réinitialisée devait se fermer sur [[PING]]")
	}
}

func TestWebSocketDeconnexionClientMuet(t *testing.T) {
	srv, ts := nouveauServeurTest(t)
	srv.wsPingPeriod = 25 * time.Millisecond
	srv.wsPongWait = 80 * time.Millisecond
	srv.wsWriteWait = 2 * time.Second

	base := ts.URL + "/tcc-ipnet"
	_, eq := postJSON(t, base+"/api/join", map[string]string{"code": srv.Depot.Code(), "nom": "SilentBot"})
	session := eq["code"].(string)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/tcc-ipnet/api/ws?code=" + session

	c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial WS : %v", err)
	}
	defer c.Close()

	// Simule un client qui ne répond plus aux Pings (connexion fantôme)
	c.SetPingHandler(func(string) error { return nil })

	// Lit la bannière initiale
	if _, _, err := c.ReadMessage(); err != nil {
		t.Fatal(err)
	}

	// Le serveur doit couper la connexion après wsPongWait sans Pong
	_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	if _, _, err := c.ReadMessage(); err == nil {
		t.Fatal("le serveur devait fermer une connexion sans réponse Pong")
	}
}

func TestAssetsHachesEtEnTetesCache(t *testing.T) {
	srv, ts := nouveauServeurTest(t)
	base := ts.URL + "/tcc-ipnet"

	// Vérifie que toutes les pages HTML réécrivent leurs assets et désactivent le cache CDN
	for _, route := range []string{"/", "/admin", "/admin/", "/dashboard", "/dashboard/"} {
		resp, err := http.Get(base + route)
		if err != nil {
			t.Fatalf("GET %s : %v", route, err)
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s : status=%d", route, resp.StatusCode)
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Fatalf("GET %s : Cache-Control=%q doit contenir no-store", route, cc)
		}
		if cf := resp.Header.Get("Cloudflare-CDN-Cache-Control"); cf != "no-store" {
			t.Fatalf("GET %s : Cloudflare-CDN-Cache-Control=%q attendu no-store", route, cf)
		}
		html := buf.String()
		if strings.Contains(html, `href="css/style.css"`) || strings.Contains(html, `src="js/app.js"`) {
			t.Fatalf("GET %s : référence non hachée restante dans le HTML", route)
		}
		styleHache := "/tcc-ipnet/" + srv.assets.hacheDe["css/style.css"]
		if !strings.Contains(html, `href="`+styleHache+`"`) {
			t.Fatalf("GET %s : attendu %q dans le HTML", route, styleHache)
		}
		if route == "/" {
			for _, orig := range []string{"js/app.js", "vendor/xterm.css", "vendor/xterm.js", "vendor/xterm-addon-fit.js"} {
				hache := "/tcc-ipnet/" + srv.assets.hacheDe[orig]
				if !strings.Contains(html, hache) {
					t.Fatalf("GET / : asset haché manquant pour %s (%s)", orig, hache)
				}
			}
		}
	}

	// Vérifie chaque asset haché : 200, Cache-Control immutable, ETag + 304
	for orig, hache := range srv.assets.hacheDe {
		u := base + "/" + hache
		resp, err := http.Get(u)
		if err != nil {
			t.Fatalf("GET %s : %v", u, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s (%s) : status=%d", u, orig, resp.StatusCode)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Fatalf("GET %s : Cache-Control=%q", u, cc)
		}
		etag := resp.Header.Get("ETag")
		if etag == "" {
			t.Fatalf("GET %s : ETag manquant", u)
		}
		req, _ := http.NewRequest(http.MethodGet, u, nil)
		req.Header.Set("If-None-Match", etag)
		r304, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r304.Body.Close()
		if r304.StatusCode != http.StatusNotModified {
			t.Fatalf("GET %s If-None-Match : attendu 304, obtenu %d", u, r304.StatusCode)
		}
	}

	// Un chemin non haché reste accessible sans cache CDN long
	respOrig, err := http.Get(base + "/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	respOrig.Body.Close()
	if respOrig.StatusCode != http.StatusOK || respOrig.Header.Get("Cloudflare-CDN-Cache-Control") != "no-store" {
		t.Fatalf("fallback /js/app.js : status=%d cf=%q", respOrig.StatusCode, respOrig.Header.Get("Cloudflare-CDN-Cache-Control"))
	}

	// Un hash inconnu retourne 404 sans mise en cache
	resp404, err := http.Get(base + "/js/app.000000000000.js")
	if err != nil {
		t.Fatal(err)
	}
	resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound || resp404.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("hash invalide : status=%d cc=%q", resp404.StatusCode, resp404.Header.Get("Cache-Control"))
	}

	// Modifier le contenu d'un fichier doit produire un nouveau nom haché (bypass Cloudflare)
	tmpWeb := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmpWeb, "js"), 0o755)
	_ = os.WriteFile(filepath.Join(tmpWeb, "index.html"), []byte(`<script src="js/app.js"></script>`), 0o644)
	_ = os.WriteFile(filepath.Join(tmpWeb, "js", "app.js"), []byte(`console.log("v1");`), 0o644)
	cat1, err := chargerCatalogueAssets(tmpWeb, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(tmpWeb, "js", "app.js"), []byte(`console.log("v2");`), 0o644)
	cat2, err := chargerCatalogueAssets(tmpWeb, "")
	if err != nil {
		t.Fatal(err)
	}
	if cat1.hacheDe["js/app.js"] == cat2.hacheDe["js/app.js"] {
		t.Fatalf("le hash devait changer après modification : %q", cat1.hacheDe["js/app.js"])
	}
	if !strings.Contains(string(cat2.pagesHTML["index.html"]), `src="/`+cat2.hacheDe["js/app.js"]+`"`) {
		t.Fatalf("HTML racine mal réécrit : %q", string(cat2.pagesHTML["index.html"]))
	}
}
