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
	  "iocs":{},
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
	if p := m.PointsEtape(1, 0); p != 85 {
		t.Fatalf("points=%d", p)
	}
	// la configuration publique ne doit jamais exposer les réponses en clair
	pub, _ := json.Marshal(m.ConfigPublique())
	if strings.Contains(string(pub), "powershell.exe") {
		t.Fatalf("la configuration publique expose une réponse : %s", pub)
	}
}
