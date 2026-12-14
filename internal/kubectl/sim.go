package kubectl

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/The-darknova/tcc-ipnet/internal/state"
)

// Executer exécute une commande kubectl simulée contre l'état d'une équipe.
// Retourne (sortie standard, actionAuto, erreur).
// actionAuto : TOKEN_REVOKED | POD_DELETED | NETPOL_APPLIED | ""
func Executer(eq *state.Equipe, args []string) (string, string, error) {
	if len(args) == 0 {
		return aide(), "", nil
	}
	if !eq.Cluster.JetonValide {
		// Après révocation : get/describe/logs/apply échouent.
		// delete pod reste autorisé (canal de secours formateur / réponse à incident).
		autorise := args[0] == "delete" || args[0] == "version" || args[0] == "help" || args[0] == "--help"
		if !autorise {
			return "", "", fmt.Errorf("error: You must be logged in to the server (Unauthorized) — jeton révoqué ou invalide")
		}
	}
	switch args[0] {
	case "get":
		return cmdGet(eq, args[1:])
	case "describe":
		return cmdDescribe(eq, args[1:])
	case "logs":
		return cmdLogs(eq, args[1:])
	case "delete":
		return cmdDelete(eq, args[1:])
	case "apply":
		return cmdApply(eq, args[1:])
	case "auth":
		return "yes\n", "", nil
	case "config":
		return "Current context: finance-compta\n", "", nil
	case "version", "--help", "help":
		return aide(), "", nil
	default:
		return "", "", fmt.Errorf("kubectl : commande non prise en charge dans ce lab : %s\n%s", args[0], aide())
	}
}

func aide() string {
	return `kubectl (simulé tcc-ipnet) — commandes autorisées :
  kubectl get pods [-n finance] [-o json|wide]
  kubectl get sa,secrets,networkpolicies [-n finance]
  kubectl describe pod <nom> [-n finance]
  kubectl logs <pod> [-n finance]
  kubectl delete pod <nom> [-n finance]
  kubectl delete secret compta-backup-token-lab -n finance   # révoque le jeton
  kubectl apply -f -   # colle une NetworkPolicy (via terminal : kubectl apply -f netpol.yaml)
`
}

func namespaceDepuis(args []string) (string, []string) {
	ns := "finance"
	restants := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "-n" || args[i] == "--namespace" {
			if i+1 < len(args) {
				ns = args[i+1]
				i++
			}
			continue
		}
		restants = append(restants, args[i])
	}
	return ns, restants
}

func sortieJSON(args []string) bool {
	for _, a := range args {
		if a == "-ojson" || a == "-o=json" || a == "json" {
			return true
		}
		if strings.HasPrefix(a, "-o") && strings.Contains(a, "json") {
			return true
		}
	}
	return false
}

func cmdGet(eq *state.Equipe, args []string) (string, string, error) {
	ns, args := namespaceDepuis(args)
	if len(args) == 0 {
		return "", "", fmt.Errorf("kubectl get : ressource manquante")
	}
	ressource := strings.ToLower(args[0])
	enJSON := sortieJSON(args)
	switch {
	case ressource == "pods" || ressource == "pod" || ressource == "po":
		lignes := []map[string]any{}
		for _, p := range eq.Cluster.Pods {
			if p["ns"] == ns {
				lignes = append(lignes, p)
			}
		}
		if enJSON {
			b, _ := json.MarshalIndent(map[string]any{"items": lignes}, "", "  ")
			return string(b) + "\n", "", nil
		}
		var b strings.Builder
		b.WriteString("NAME                 READY   STATUS    PRIVILEGED   SERVICEACCOUNT    IMAGE\n")
		for _, p := range lignes {
			b.WriteString(fmt.Sprintf("%-20s 1/1     %-8s  %-12v %-17s %s\n",
				p["name"], p["status"], p["privileged"], p["sa"], p["image"]))
		}
		return b.String(), "", nil
	case ressource == "sa" || ressource == "serviceaccounts" || ressource == "serviceaccount":
		var b strings.Builder
		b.WriteString("NAME             SECRETS\n")
		for _, sa := range eq.Cluster.ComptesService {
			if sa["ns"] == ns {
				b.WriteString(fmt.Sprintf("%-16s 1\n", sa["name"]))
			}
		}
		return b.String(), "", nil
	case ressource == "secrets" || ressource == "secret":
		var b strings.Builder
		b.WriteString("NAME                        TYPE                                  \n")
		for _, s := range eq.Cluster.Secrets {
			if s["ns"] == ns {
				b.WriteString(fmt.Sprintf("%-27s %s\n", s["name"], s["type"]))
			}
		}
		return b.String(), "", nil
	case ressource == "networkpolicies" || ressource == "networkpolicy" || ressource == "netpol":
		if len(eq.Cluster.PolitiquesReseau) == 0 {
			return "No resources found in finance namespace.\n", "", nil
		}
		var b strings.Builder
		b.WriteString("NAME                POD-SELECTOR   AGE\n")
		for _, n := range eq.Cluster.PolitiquesReseau {
			b.WriteString(fmt.Sprintf("%-19s %v            1m\n", n["name"], n["selector"]))
		}
		return b.String(), "", nil
	case strings.Contains(ressource, ","):
		// get sa,secrets
		parties := strings.Split(ressource, ",")
		var b strings.Builder
		for _, p := range parties {
			out, _, err := cmdGet(eq, append([]string{strings.TrimSpace(p)}, args[1:]...))
			if err != nil {
				return "", "", err
			}
			b.WriteString(out)
			b.WriteString("\n")
		}
		return b.String(), "", nil
	default:
		return "", "", fmt.Errorf("ressource non prise en charge : %s", ressource)
	}
}

func cmdDescribe(eq *state.Equipe, args []string) (string, string, error) {
	ns, args := namespaceDepuis(args)
	if len(args) < 2 {
		return "", "", fmt.Errorf("usage : kubectl describe pod <nom>")
	}
	genre, nom := strings.ToLower(args[0]), args[1]
	if genre != "pod" && genre != "pods" {
		return "", "", fmt.Errorf("describe n'est pris en charge que pour pod")
	}
	for _, p := range eq.Cluster.Pods {
		if p["name"] == nom && p["ns"] == ns {
			hp := ""
			if v, ok := p["hostPath"]; ok {
				hp = fmt.Sprintf("\nVolumes:\n  host-root:\n    Type: HostPath (path %v)\n", v)
			}
			return fmt.Sprintf(`Name:         %s
Namespace:    %s
Status:       %v
Service Account: %v
Containers:
  sync:
    Image:      %v
    Privileged: %v
%s
`, p["name"], p["ns"], p["status"], p["sa"], p["image"], p["privileged"], hp), "", nil
		}
	}
	return "", "", fmt.Errorf("Error from server (NotFound): pods %q not found", nom)
}

func cmdLogs(eq *state.Equipe, args []string) (string, string, error) {
	_, args = namespaceDepuis(args)
	if len(args) < 1 {
		return "", "", fmt.Errorf("usage : kubectl logs <pod>")
	}
	nom := args[0]
	for _, p := range eq.Cluster.Pods {
		if p["name"] == nom {
			if nom == "node-exporter-sync" {
				return `[lab] xmrig-lab stub starting (NO real mining)
[lab] mounted hostPath / -> /host
[lab] reading /host/var/run/secrets/kubernetes.io/serviceaccount/token
[lab] fetched secret finance/nordik-postgres-uri (exfil stub -> 11.0.0.180)
[lab] idle
`, "", nil
			}
			return "report-runner: OK heartbeat\n", "", nil
		}
	}
	return "", "", fmt.Errorf("pod %q introuvable", nom)
}

func cmdDelete(eq *state.Equipe, args []string) (string, string, error) {
	ns, args := namespaceDepuis(args)
	if len(args) < 2 {
		return "", "", fmt.Errorf("usage : kubectl delete pod|secret <nom> -n finance")
	}
	genre, nom := strings.ToLower(args[0]), args[1]
	switch genre {
	case "pod", "pods":
		trouve := false
		conserves := eq.Cluster.Pods[:0]
		for _, p := range eq.Cluster.Pods {
			if p["name"] == nom && p["ns"] == ns {
				trouve = true
				continue
			}
			conserves = append(conserves, p)
		}
		if !trouve {
			return "", "", fmt.Errorf("Error from server (NotFound): pods %q not found", nom)
		}
		eq.Cluster.Pods = conserves
		if nom == "node-exporter-sync" {
			eq.Confinement.PodSupprime = true
			return fmt.Sprintf("pod %q deleted\n", nom), "POD_DELETED", nil
		}
		return fmt.Sprintf("pod %q deleted (attention : pod légitime, pas la cible malveillante)\n", nom), "", nil
	case "secret", "secrets":
		trouve := false
		conserves := eq.Cluster.Secrets[:0]
		for _, s := range eq.Cluster.Secrets {
			if s["name"] == nom && s["ns"] == ns {
				trouve = true
				continue
			}
			conserves = append(conserves, s)
		}
		if !trouve {
			return "", "", fmt.Errorf("Error from server (NotFound): secrets %q not found", nom)
		}
		eq.Cluster.Secrets = conserves
		if strings.Contains(nom, "token") || nom == "compta-backup-token-lab" {
			eq.Cluster.JetonValide = false
			eq.Confinement.JetonRevoque = true
			return fmt.Sprintf("secret %q deleted\njeton du compte de service invalidé (lab)\n", nom), "TOKEN_REVOKED", nil
		}
		return fmt.Sprintf("secret %q deleted\n", nom), "", nil
	default:
		return "", "", fmt.Errorf("delete : seuls pod et secret sont pris en charge")
	}
}

func cmdApply(eq *state.Equipe, args []string) (string, string, error) {
	// kubectl apply -f -  ou  apply -f netpol.yaml (contenu déjà fourni via fichier virtuel)
	joint := strings.Join(args, " ")
	if !strings.Contains(joint, "-f") {
		return "", "", fmt.Errorf("usage : kubectl apply -f <fichier|->")
	}
	yaml := eq.NetpolYaml
	if !strings.Contains(yaml, "kind: NetworkPolicy") {
		// accepte aussi une netpol minimale injectée
		if !strings.Contains(strings.ToLower(yaml), "networkpolicy") {
			return "", "", fmt.Errorf("apply : fournissez une NetworkPolicy (créez d'abord le fichier avec : cat > netpol.yaml <<'EOF' ...)")
		}
	}
	nom := "deny-exfil-node-exporter"
	existe := false
	for _, np := range eq.Cluster.PolitiquesReseau {
		if np["name"] == nom && np["ns"] == "finance" {
			existe = true
			break
		}
	}
	if !existe {
		eq.Cluster.PolitiquesReseau = append(eq.Cluster.PolitiquesReseau, map[string]any{
			"name": nom, "ns": "finance", "selector": "app=node-exporter-sync",
		})
	}
	eq.Confinement.NetpolAppliquee = true
	return fmt.Sprintf("networkpolicy.networking.k8s.io/%s created\n", nom), "NETPOL_APPLIED", nil
}
