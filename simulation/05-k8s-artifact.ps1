#Requires -Version 5.1
<#
.SYNOPSIS
  Dépose un kubeconfig factice + lance kubectl.exe pour empreinte mémoire (envars/cmdline).
#>
param(
  [string]$ApiServer = "https://11.0.0.240:6443",
  [string]$SaName = "compta-backup",
  [string]$KubectlExe = "kubectl.exe"
)
$ErrorActionPreference = "Stop"
$kube = Join-Path $env:USERPROFILE ".kube"
New-Item -ItemType Directory -Force -Path $kube | Out-Null
$config = @"
apiVersion: v1
kind: Config
clusters:
- name: nordik-prod
  cluster:
    server: $ApiServer
    insecure-skip-tls-verify: true
users:
- name: $SaName
  user:
    token: eyJhbGciOiJSUzI1NiIsImtpZCI6ImxhYi1ub3JkaWsifQ.eyJzdWIiOiJzeXN0ZW06c2VydmljZWFjY291bnQ6ZmluYW5jZTpjb21wdGEtYmFja3VwIn0.lab
contexts:
- name: finance-compta
  context: { cluster: nordik-prod, namespace: finance, user: $SaName }
current-context: finance-compta
"@
Set-Content -Path (Join-Path $kube "config") -Value $config -Encoding ASCII
Write-Host "[+] kubeconfig écrit"
$env:KUBECONFIG = Join-Path $kube "config"
if (Get-Command $KubectlExe -ErrorAction SilentlyContinue) {
  Start-Process -FilePath $KubectlExe -ArgumentList @("--kubeconfig", $env:KUBECONFIG, "get", "pods", "-n", "finance") -WindowStyle Minimized
  Write-Host "[+] kubectl lancé (échouera hors ligne : OK pour la mémoire)"
} else {
  Write-Warning "kubectl.exe introuvable — placez-le dans PATH avant capture"
}
