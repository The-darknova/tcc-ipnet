package scoring

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormaliserEtVerifier(t *testing.T) {
	dir := t.TempDir()
	contenu := filepath.Join(dir, "flags.json")
	_ = os.WriteFile(contenu, []byte(`{
	  "sel":"sel-de-test",
	  "parametres":{"pointsParEtape":100,"coutsIndices":[15,25],"tentativesGratuites":2,"penaliteMauvaiseReponse":5,"pointsMinimumParEtape":20},
	  "iocs":{
	    "ENTREPRISE":"Nordik Logistics",
	    "HOTE":"ratz",
	    "UTILISATEUR":"ratz",
	    "PARENT":"cmd.exe",
	    "K8S_SA":"compta-backup",
	    "C2_IP":"11.0.0.180",
	    "MAL_POD":"node-exporter-sync",
	    "MAL_SECRET":"nordik-postgres-uri"
	  },
	  "etapes":{"a1-1":{"acte":1,"reponses":["powershell.exe","powershell"]}}
	}`), 0o644)
	// Charger attend contentDir/flags.json
	m, err := Charger(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Verifier("a1-1", "  PowerShell.EXE ") {
		t.Fatal("correspondance attendue")
	}
	if m.Verifier("a1-1", "cmd.exe") {
		t.Fatal("non-correspondance attendue")
	}
	if !m.EtapeExiste("a1-1") || m.EtapeExiste("inconnue") {
		t.Fatal("EtapeExiste invalide")
	}
	if p := m.PointsEtape(1, 0); p != 85 {
		t.Fatalf("points=%d", p)
	}
	// la configuration publique ne doit jamais exposer les réponses ni les IOC sensibles
	pubBytes, _ := json.Marshal(m.ConfigPublique())
	pub := string(pubBytes)
	for _, secret := range []string{"powershell.exe", "compta-backup", "11.0.0.180", "node-exporter-sync", "nordik-postgres-uri"} {
		if strings.Contains(pub, secret) {
			t.Fatalf("la configuration publique expose %q : %s", secret, pub)
		}
	}
	for _, attendu := range []string{"Nordik Logistics", "ratz", "cmd.exe"} {
		if !strings.Contains(pub, attendu) {
			t.Fatalf("IOC public manquant %q dans %s", attendu, pub)
		}
	}
}
