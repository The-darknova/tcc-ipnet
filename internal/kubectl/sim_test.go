package kubectl

import (
	"strings"
	"testing"

	"github.com/The-darknova/tcc-ipnet/internal/state"
)

func TestGetEtConfinement(t *testing.T) {
	eq := &state.Equipe{Cluster: state.VueCluster{
		JetonValide: true,
		Pods: []map[string]any{
			{"name": "node-exporter-sync", "ns": "finance", "status": "Running", "image": "x", "privileged": true, "sa": "compta-backup", "hostPath": "/"},
			{"name": "report-runner", "ns": "finance", "status": "Running", "image": "y", "privileged": false, "sa": "report-runner"},
		},
		Secrets:        []map[string]any{{"name": "compta-backup-token-lab", "ns": "finance", "type": "kubernetes.io/service-account-token"}},
		ComptesService: []map[string]any{{"name": "compta-backup", "ns": "finance"}},
	}}
	sortie, _, err := Executer(eq, []string{"get", "pods", "-n", "finance"})
	if err != nil || !strings.Contains(sortie, "node-exporter-sync") {
		t.Fatalf("get pods : %v %s", err, sortie)
	}
	// Supprimer le pod légitime ne doit pas valider le confinement
	sortie, action, err := Executer(eq, []string{"delete", "pod", "report-runner", "-n", "finance"})
	if err != nil || action != "" || eq.Confinement.PodSupprime {
		t.Fatalf("suppression pod légitime invalide : err=%v action=%q confinement=%+v sortie=%s", err, action, eq.Confinement, sortie)
	}
	_, action, err = Executer(eq, []string{"delete", "pod", "node-exporter-sync", "-n", "finance"})
	if err != nil || action != "POD_DELETED" || !eq.Confinement.PodSupprime {
		t.Fatalf("suppression : %v %s", err, action)
	}
	// apply doit lire NetpolYaml sans toucher PolitiqueYaml et dédupliquer
	eq.PolitiqueYaml = "kind: ClusterPolicy"
	eq.NetpolYaml = "apiVersion: networking.k8s.io/v1\nkind: NetworkPolicy\nmetadata:\n  name: deny\n"
	if _, action, err = Executer(eq, []string{"apply", "-f", "netpol.yaml"}); err != nil || action != "NETPOL_APPLIED" {
		t.Fatalf("apply netpol : %v %s", err, action)
	}
	if _, _, err = Executer(eq, []string{"apply", "-f", "netpol.yaml"}); err != nil {
		t.Fatalf("2e apply netpol : %v", err)
	}
	if len(eq.Cluster.PolitiquesReseau) != 1 || eq.PolitiqueYaml != "kind: ClusterPolicy" {
		t.Fatalf("netpol non dédupliquée ou PolitiqueYaml écrasée : np=%v pol=%q", eq.Cluster.PolitiquesReseau, eq.PolitiqueYaml)
	}
	_, action, err = Executer(eq, []string{"delete", "secret", "compta-backup-token-lab", "-n", "finance"})
	if err != nil || action != "TOKEN_REVOKED" {
		t.Fatalf("révocation : %v %s", err, action)
	}
	_, _, err = Executer(eq, []string{"get", "pods"})
	if err == nil {
		t.Fatal("une erreur d'autorisation était attendue après révocation")
	}
}
