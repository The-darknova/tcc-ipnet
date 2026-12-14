package volcache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecuterCacheEtArgsVides(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "evidence", "vol-cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(cacheDir, "index.json"), []byte(`{"windows.info":"windows.info.txt"}`), 0o644)
	_ = os.WriteFile(filepath.Join(cacheDir, "windows.info.txt"), []byte("NTBuildLab 19041\n"), 0o644)

	c, err := Nouveau(dir, false, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Executer(nil); err == nil {
		t.Fatal("erreur attendue pour une commande sans argument")
	}
	out, err := c.Executer([]string{"windows.info"})
	if err != nil || !strings.Contains(out, "19041") {
		t.Fatalf("sortie cache invalide : %v %q", err, out)
	}
	if _, err := c.Executer([]string{"windows.inexistant"}); err == nil {
		t.Fatal("erreur attendue pour un plugin absent du cache")
	}
}

func TestFiltragePIDEtDrapeaux(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "evidence", "vol-cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(cacheDir, "index.json"), []byte(`{
	  "windows.envars":"windows.envars.txt",
	  "windows.netscan":"windows.netscan.txt",
	  "windows.pstree":"windows.pstree.txt"
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(cacheDir, "windows.envars.txt"), []byte(
		"Volatility 3 Framework 2.28.2\n\n"+
			"PID\tProcess\tBlock\tVariable\tValue\n\n"+
			"328\tsmss.exe\t0x100\tSystemDrive\tC:\n"+
			"4600\tkubectl.exe\t0x200\tKUBECONFIG\tC:\\Users\\ratz\\.kube\\config\n",
	), 0o644)
	_ = os.WriteFile(filepath.Join(cacheDir, "windows.netscan.txt"), []byte(
		"Volatility 3 Framework 2.28.2\n\n"+
			"Offset\tProto\tLocalAddr\tLocalPort\tForeignAddr\tForeignPort\tState\tPID\tOwner\tCreated\n\n"+
			"0x1\tTCPv4\t0.0.0.0\t445\t0.0.0.0\t0\tLISTENING\t4\tSystem\t2026-12-06 19:59:14.000000 UTC\n"+
			"0x2\tTCPv4\t11.0.0.231\t49741\t11.0.0.180\t8443\tESTABLISHED\t5676\tupdater.exe\t2026-12-07 00:51:02.000000 UTC\n",
	), 0o644)
	_ = os.WriteFile(filepath.Join(cacheDir, "windows.pstree.txt"), []byte(
		"Volatility 3 Framework 2.28.2\n\n"+
			"PID\tPPID\tImageFileName\tCmd\n\n"+
			"*** 2268\t4592\tcmd.exe\tcmd.exe\n"+
			"**** 3576\t2268\tpowershell.exe\tpowershell -EncodedCommand AAAA\n"+
			"4600\t5160\tkubectl.exe\tkubectl.exe get pods\n",
	), 0o644)

	c, err := Nouveau(dir, false, "", 1)
	if err != nil {
		t.Fatal(err)
	}

	// Filtrage envars par PID (colonne 0)
	out, err := c.Executer([]string{"windows.envars", "--pid", "4600"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "KUBECONFIG") || strings.Contains(out, "smss.exe") || !strings.Contains(out, "PID\tProcess") {
		t.Fatalf("filtrage envars --pid 4600 invalide : %q", out)
	}

	// Filtrage netscan par PID (colonne 7)
	out, err = c.Executer([]string{"windows.netscan", "--pid", "5676"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "11.0.0.180") || strings.Contains(out, "LISTENING") {
		t.Fatalf("filtrage netscan --pid 5676 invalide : %q", out)
	}

	// Filtrage pstree (PID avec préfixe * et enfants PPID)
	out, err = c.Executer([]string{"windows.pstree", "--pid", "2268"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "cmd.exe") || !strings.Contains(out, "powershell.exe") || strings.Contains(out, "kubectl.exe") {
		t.Fatalf("filtrage pstree --pid 2268 invalide : %q", out)
	}

	// --full et --raw passent le lookup de cache sans erreur
	if out, err := c.Executer([]string{"windows.pstree", "--full"}); err != nil || !strings.Contains(out, "powershell.exe") {
		t.Fatalf("--full refusé : %v %q", err, out)
	}
	if _, err := c.Executer([]string{"windows.envars", "--pid", "abc"}); err == nil {
		t.Fatal("PID non numérique devait être rejeté")
	}
}

func TestValiderArgsVol(t *testing.T) {
	casValides := [][]string{
		{"windows.pstree"},
		{"windows.cmdline", "--pid", "1234"},
		{"windows.envars", "--pid", "42", "--pid", "99"},
	}
	for _, args := range casValides {
		if err := validerArgsVol(args); err != nil {
			t.Fatalf("args valides refusés %v : %v", args, err)
		}
	}
	casInvalides := [][]string{
		nil,
		{"windows.dumpfiles"},
		{"windows.pstree", "--output-dir", "/tmp"},
		{"windows.pstree", "--pid"},
		{"windows.pstree", "--pid", "abc"},
		{"windows.pstree", "extra"},
	}
	for _, args := range casInvalides {
		if err := validerArgsVol(args); err == nil {
			t.Fatalf("args dangereux acceptés %v", args)
		}
	}
}
