// Charge légère : N équipes rejoignent, répondent, confinent, puis appliquent une politique.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	base := env("BASE", "http://127.0.0.1:8080/tcc-ipnet")
	admin := env("ADMIN_TOKEN", "dev")
	n := 20
	// réinitialisation + codes
	req, _ := http.NewRequest("POST", base+"/api/admin/reset", bytes.NewReader([]byte("{}")))
	req.Header.Set("X-Admin-Token", admin)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	var reinit struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&reinit)
	resp.Body.Close()
	pol, _ := os.ReadFile("content/policies/template-kyverno.yaml")
	var okN, errN atomic.Int64
	var wg sync.WaitGroup
	debut := time.Now()
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			nom := fmt.Sprintf("ÉquipeCharge-%02d", i+1)
			var inscrit struct {
				Code string `json:"code"`
			}
			if err := post(base+"/api/join", map[string]string{"code": reinit.Code, "nom": nom}, &inscrit); err != nil {
				errN.Add(1)
				return
			}
			code := inscrit.Code
			reponses := map[string]string{
				"a1-1": "powershell.exe", "a1-2": "updater.exe", "a1-3": "11.0.0.180:8443", "a1-4": "compta-backup",
				"a2-1": "node-exporter-sync", "a2-2": "registry.nordik.internal/tools/xmrig-lab:3.2",
				"a2-3": "Privileged Container Launched", "a2-4": "nordik-postgres-uri",
			}
			for etape, reponse := range reponses {
				if err := post(base+"/api/answer", map[string]string{"code": code, "etape": etape, "reponse": reponse}, nil); err != nil {
					errN.Add(1)
					return
				}
			}
			for _, a := range []string{"delete-pod", "revoke", "netpol"} {
				if err := post(base+"/api/contain", map[string]string{"code": code, "action": a}, nil); err != nil {
					errN.Add(1)
					return
				}
			}
			if err := post(base+"/api/policy", map[string]any{"code": code, "yaml": string(pol)}, nil); err != nil {
				errN.Add(1)
				return
			}
			okN.Add(1)
		}(i)
	}
	wg.Wait()
	fmt.Printf("charge : %d OK, %d erreurs, %d équipes, durée %s\n", okN.Load(), errN.Load(), n, time.Since(debut))
}

func post(url string, corps any, sortie any) error {
	b, _ := json.Marshal(corps)
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	donnees, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s : %s", resp.Status, donnees)
	}
	if sortie != nil {
		return json.Unmarshal(donnees, sortie)
	}
	return nil
}
func env(cle, defaut string) string {
	if v := os.Getenv(cle); v != "" {
		return v
	}
	return defaut
}
