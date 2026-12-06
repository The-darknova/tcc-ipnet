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
	_, action, err := Executer(eq, []string{"delete", "pod", "node-exporter-sync", "-n", "finance"})
	if err != nil || action != "POD_DELETED" {
		t.Fatalf("suppression : %v %s", err, action)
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
