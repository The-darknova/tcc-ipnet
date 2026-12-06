#Requires -Version 5.1
<#
.SYNOPSIS
  Prépare le « décor » de l'attaque bénigne sur la VM Windows victime.
.DESCRIPTION
  - Crée %APPDATA%\Microsoft\Updater\updater.exe (stub anodin, ou copie d'un binaire fourni)
  - Crée la valeur de persistance Run : OfficeSyncHelper
  - Crée un faux document Facture_Octobre_2026.docm (fichier texte renommé, suffisant pour le scénario)
  À exécuter EN TANT QUE l'utilisateur « victime » (ex. ratz), PAS en administrateur.

  Valeurs par défaut alignées sur les VM KVM locales : victime 11.0.0.231 (ratz),
  serveur C2 11.0.0.180 (mdfk-zeus) sur le réseau Priv0.
#>
param(
  [string]$PayloadName = "updater.exe",
  [string]$RunValue    = "OfficeSyncHelper",
  [string]$Document    = "Facture_Octobre_2026.docm",
  [string]$C2Ip        = "11.0.0.180",
  [int]   $C2Port      = 8443,
  [string]$SourcePayload = ""   # chemin d'un vrai binaire anodin (ex. nc64.exe) ; sinon stub
)

$ErrorActionPreference = "Stop"
$dir = Join-Path $env:APPDATA "Microsoft\Updater"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$payload = Join-Path $dir $PayloadName

if ($SourcePayload -and (Test-Path $SourcePayload)) {
  Copy-Item -Force $SourcePayload $payload
  Write-Host "[+] Charge utile copiée : $payload"
} else {
  # Stub MZ + bannière lisible. Suffisant pour filescan/dumpfiles + hash.
  $bytes = New-Object byte[] 1024
  $bytes[0] = 0x4D; $bytes[1] = 0x5A  # "MZ"
  $banner = [Text.Encoding]::ASCII.GetBytes("LAB-PAYLOAD:TCC-IPNET`n")
  [Array]::Copy($banner, 0, $bytes, 64, $banner.Length)
  [IO.File]::WriteAllBytes($payload, $bytes)
  Write-Host "[+] Stub créé : $payload ($($bytes.Length) octets)"
}

$runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
# La donnée pointe vers la charge utile + IP:port C2 (cohérent avec le scénario et content/flags.json).
$runData = "`"$payload`" $C2Ip $C2Port"
New-ItemProperty -Path $runKey -Name $RunValue -Value $runData -PropertyType String -Force | Out-Null
Write-Host "[+] Clé Run créée : $RunValue = $runData"

$docDir = Join-Path $env:USERPROFILE "Documents"
New-Item -ItemType Directory -Force -Path $docDir | Out-Null
$doc = Join-Path $docDir $Document
"LAB DOC (pas une vraie macro) - Facture fictive Nordik Logistics" | Set-Content -Path $doc -Encoding ASCII
Write-Host "[+] Document factice : $doc"

Write-Host ""
Write-Host "=== SHA-256 de la charge utile (8 premiers caractères = HASH8) ==="
$hash = (Get-FileHash -Algorithm SHA256 $payload).Hash.ToLower()
Write-Host $hash
Write-Host ("HASH8=" + $hash.Substring(0, 8))
Write-Host "Notez cette valeur pour l'alignement de content/flags.json."
