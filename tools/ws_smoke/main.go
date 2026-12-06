// Vérification de bout en bout du WebSocket et du terminal restreint.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

func main() {
	base := "http://127.0.0.1:8080/tcc-ipnet"
	req, _ := http.NewRequest("POST", base+"/api/admin/reset", bytes.NewReader([]byte("{}")))
	req.Header.Set("X-Admin-Token", "dev")
	resp, _ := http.DefaultClient.Do(req)
	var reinit struct {
		Code string `json:"code"`
	}
	json.NewDecoder(resp.Body).Decode(&reinit)
	resp.Body.Close()
	inscription, err := http.Post(base+"/api/join", "application/json", bytes.NewReader([]byte(`{"code":"`+reinit.Code+`","nom":"WS"}`)))
	if err != nil {
		panic(err)
	}
	var equipe struct {
		Code string `json:"code"`
	}
	json.NewDecoder(inscription.Body).Decode(&equipe)
	inscription.Body.Close()
	wsURL := "ws://127.0.0.1:8080/tcc-ipnet/api/ws?code=" + equipe.Code
	c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		panic(err)
	}
	defer c.Close()
	_, msg, _ := c.ReadMessage()
	doitContenir(string(msg), "tcc-ipnet")
	for _, cas := range []struct{ entree, attendu string }{
		{"help", "kubectl"},
		{"v windows.pstree", "powershell.exe"},
		{"kubectl get pods -n finance", "node-exporter-sync"},
		{"cat falco-alerts.json", "Privileged Container Launched"},
	} {
		_ = c.WriteMessage(websocket.TextMessage, []byte(cas.entree))
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, msg, err = c.ReadMessage()
		if err != nil {
			panic(err)
		}
		doitContenir(string(msg), cas.attendu)
		fmt.Println("OK", cas.entree)
	}
	fmt.Println("Test WebSocket OK")
}

func doitContenir(s, sous string) {
	if !strings.Contains(s, sous) {
		fmt.Fprintf(os.Stderr, "attendu %q dans %q\n", sous, s[:min(200, len(s))])
		os.Exit(1)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
