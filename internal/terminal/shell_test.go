package terminal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/The-darknova/tcc-ipnet/internal/state"
	"github.com/The-darknova/tcc-ipnet/internal/volcache"
)

func setupShell(t *testing.T) (*Shell, *state.Depot, string, string) {
	t.Helper()
	dir := t.TempDir()
	evidenceDir := filepath.Join(dir, "evidence")
	cacheDir := filepath.Join(evidenceDir, "vol-cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(evidenceDir, "falco-alerts.json"), []byte(`[{"rule":"Privileged Container Launched"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(evidenceDir, "k8s-audit.jsonl"), []byte(
		"{\"verb\":\"create\",\"objectRef\":{\"name\":\"node-exporter-sync\"}}\n"+
			"{\"verb\":\"get\",\"objectRef\":{\"name\":\"nordik-postgres-uri\"}}\n",
	), 0o644)
	_ = os.WriteFile(filepath.Join(cacheDir, "index.json"), []byte(`{
	  "windows.pstree":"windows.pstree.txt",
	  "windows.netscan":"windows.netscan.txt"
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(cacheDir, "windows.pstree.txt"), []byte(
		"Volatility 3 Framework 2.28.2\n\n"+
			"PID\tPPID\tImageFileName\tOffset(V)\tThreads\tHandles\tSessionId\tWow64\tCreateTime\tExitTime\tAudit\tCmd\tPath\n\n"+
			"*** 2268\t4592\tcmd.exe\t0x1\t1\t-\t1\tFalse\t2026-12-07 00:25:14.000000 UTC\tN/A\t\\cmd.exe\t\"C:\\Windows\\system32\\cmd.exe\"\tC:\\Windows\\system32\\cmd.exe\n"+
			"**** 3576\t2268\tpowershell.exe\t0x2\t13\t-\t1\tFalse\t2026-12-07 00:51:00.000000 UTC\tN/A\t\\ps.exe\tpowershell -NoProfile -WindowStyle Hidden -EncodedCommand AAAA\tC:\\ps.exe\n",
	), 0o644)
	_ = os.WriteFile(filepath.Join(cacheDir, "windows.netscan.txt"), []byte(
		"Volatility 3 Framework 2.28.2\n\n"+
			"Offset\tProto\tLocalAddr\tLocalPort\tForeignAddr\tForeignPort\tState\tPID\tOwner\tCreated\n\n"+
			"0x1\tTCPv4\t0.0.0.0\t445\t0.0.0.0\t0\tLISTENING\t4\tSystem\t2026-12-06 19:59:14.000000 UTC\n"+
			"0x2\tTCPv4\t11.0.0.231\t49741\t11.0.0.180\t8443\tESTABLISHED\t5676\tupdater.exe\t2026-12-07 00:51:02.000000 UTC\n",
	), 0o644)
	// Répertoire voisin avec le même préfixe pour tester la faille de préfixe
	voisin := filepath.Join(dir, "evidence-secret")
	if err := os.MkdirAll(voisin, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(voisin, "flag.txt"), []byte("SECRET"), 0o644)

	depot, err := state.Nouveau(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	eq, err := depot.Inscrire(depot.Code(), "TestShell", []string{"a3-3"})
	if err != nil {
		t.Fatal(err)
	}
	vol, err := volcache.Nouveau(dir, false, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	return NouveauShell(eq.Code, dir, vol, depot), depot, eq.Code, dir
}

func TestShellSecuriteEtCommandes(t *testing.T) {
	sh, _, _, _ := setupShell(t)

	// Traversée de chemin et préfixe voisin
	for _, chemin := range []string{"../evidence-secret/flag.txt", "/etc/passwd", ".."} {
		if _, _, err := sh.Executer("cat " + chemin); err == nil {
			t.Fatalf("accès non autorisé toléré pour %q", chemin)
		}
	}

	// Commande v sans argument : erreur propre, pas de panic
	if _, _, err := sh.Executer("v"); err == nil {
		t.Fatal("v sans plugin doit renvoyer une erreur")
	}
	out, _, err := sh.Executer("v windows.pstree")
	if err != nil || !strings.Contains(out, "powershell.exe") {
		t.Fatalf("v windows.pstree : err=%v out=%q", err, out)
	}
}

func TestShellEcrireFichierEtApplyPreserveKyverno(t *testing.T) {
	sh, depot, code, _ := setupShell(t)

	_, err := depot.MettreAJour(code, func(eq *state.Equipe) error {
		eq.PolitiqueYaml = "kind: ClusterPolicy\nmetadata:\n  name: nordik-baseline\n"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Plafond taille fichier (64 Ko)
	if err := sh.EcrireFichier("gros.yaml", strings.Repeat("a", maxTailleFichier+1)); err == nil {
		t.Fatal("un fichier > 64 Ko doit être refusé")
	}

	// Plafond nombre de fichiers virtuels (10)
	for i := 0; i < maxFichiersVirtuels; i++ {
		if err := sh.EcrireFichier("f"+string(rune('0'+i))+".yaml", "ok\n"); err != nil {
			t.Fatalf("écriture fichier %d : %v", i, err)
		}
	}
	if err := sh.EcrireFichier("onzieme.yaml", "ok\n"); err == nil {
		t.Fatal("un 11e fichier virtuel doit être refusé")
	}

	// Écraser un fichier existant reste autorisé
	netpol := "apiVersion: networking.k8s.io/v1\nkind: NetworkPolicy\n"
	if err := sh.EcrireFichier("f0.yaml", netpol); err != nil {
		t.Fatalf("mise à jour fichier existant refusée : %v", err)
	}

	out, autos, err := sh.Executer("kubectl apply -f f0.yaml")
	if err != nil || len(autos) != 1 || autos[0] != "NETPOL_APPLIED" {
		t.Fatalf("apply netpol : err=%v autos=%v out=%q", err, autos, out)
	}

	eq, err := depot.Obtenir(code)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(eq.PolitiqueYaml, "ClusterPolicy") || eq.NetpolYaml != netpol {
		t.Fatalf("PolitiqueYaml écrasée ou NetpolYaml manquante : pol=%q netpol=%q", eq.PolitiqueYaml, eq.NetpolYaml)
	}
}

func TestShellTubesFormatageEtGrepDrapeaux(t *testing.T) {
	sh, _, _, _ := setupShell(t)

	// Sortie Volatility formatée en tableau aligné sans tabulations brutes ni colonnes bruitées
	out, _, err := sh.Executer("v windows.pstree")
	if err != nil {
		t.Fatal(err)
	}
	propre := retirerANSI(out)
	if strings.Contains(propre, "\t") || strings.Contains(propre, "0x1") || !strings.Contains(propre, "powershell.exe") || !strings.Contains(propre, "-EncodedCommand AAAA") {
		t.Fatalf("formatage pstree inattendu : %q", propre)
	}

	// --raw conserve les tabulations et l'offset
	raw, _, err := sh.Executer("v windows.pstree --raw")
	if err != nil || !strings.Contains(raw, "\t") || !strings.Contains(raw, "0x1") {
		t.Fatalf("--raw invalide : err=%v out=%q", err, raw)
	}

	// netscan projette LOCAL et FOREIGN en ip:port
	netOut, _, err := sh.Executer("v windows.netscan")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(retirerANSI(netOut), "11.0.0.180:8443") || !strings.Contains(retirerANSI(netOut), "11.0.0.231:49741") {
		t.Fatalf("formatage netscan inattendu : %q", netOut)
	}

	// Tubes : grep -i, wc -l, head, tail, jq
	out, _, err = sh.Executer("v windows.pstree | grep -i powershell")
	if err != nil || !strings.Contains(retirerANSI(out), "powershell.exe") || strings.Contains(retirerANSI(out), "cmd.exe") {
		t.Fatalf("pipe grep -i : err=%v out=%q", err, out)
	}

	out, _, err = sh.Executer("v windows.netscan | grep established | wc -l")
	if err != nil || strings.TrimSpace(out) != "1" {
		t.Fatalf("pipe netscan | grep | wc -l attendu 1, obtenu err=%v out=%q", err, out)
	}

	out, _, err = sh.Executer("v windows.pstree | head -n 3")
	if err != nil || strings.Count(strings.TrimSpace(out), "\n")+1 != 3 {
		t.Fatalf("pipe head -n 3 : err=%v out=%q", err, out)
	}

	out, _, err = sh.Executer("v windows.pstree | tail -n 1")
	if err != nil || !strings.Contains(out, "powershell.exe") {
		t.Fatalf("pipe tail -n 1 : err=%v out=%q", err, out)
	}

	// grep autonome avec drapeaux -n et -i
	out, _, err = sh.Executer("grep -in privileged falco-alerts.json")
	if err != nil || !strings.HasPrefix(out, "1:") || !strings.Contains(retirerANSI(out), "Privileged Container Launched") {
		t.Fatalf("grep autonome -in : err=%v out=%q", err, out)
	}

	// JSONL mis en forme via tube jq .
	out, _, err = sh.Executer("cat k8s-audit.jsonl | jq .")
	if err != nil || !strings.Contains(out, "\n  \"verb\": \"create\"") {
		t.Fatalf("cat k8s-audit.jsonl | jq . invalide : err=%v out=%q", err, out)
	}

	// Commande interdite dans un tube
	if _, _, err := sh.Executer("cat falco-alerts.json | rm"); err == nil {
		t.Fatal("commande non autorisée dans un tube devait échouer")
	}
}
