#Requires -Version 5.1
<#
.SYNOPSIS
  Capture la mémoire vive avec WinPmem (à télécharger séparément).
.DESCRIPTION
  1. Téléchargez WinPmem : https://github.com/Velocidex/WinPmem/releases
     (ex. winpmem_mini_x64.exe) — placez-le à côté de ce script ou passez -WinpmemPath.
  2. Exécutez ce script EN ADMINISTRATEUR (nécessaire pour le driver).
  3. Le fichier memory.raw est écrit sur le Bureau (ou -OutFile).
  Alternative sans WinPmem : snapshot VirtualBox/VMware puis conversion — voir docs/build-the-dump.md.
#>
param(
  [string]$WinpmemPath = ".\winpmem_mini_x64.exe",
  [string]$OutFile = "$env:USERPROFILE\Desktop\memory.raw"
)

$ErrorActionPreference = "Stop"
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).
  IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) { throw "Relancez PowerShell en Administrateur pour WinPmem." }
if (-not (Test-Path $WinpmemPath)) {
  throw "WinPmem introuvable ($WinpmemPath). Téléchargez-le depuis https://github.com/Velocidex/WinPmem/releases"
}

Write-Host "[*] Capture en cours → $OutFile"
Write-Host "    (ne touchez plus à la VM : laissez Word/PowerShell/updater/notepad actifs)"
& $WinpmemPath $OutFile
if ($LASTEXITCODE -ne 0 -and -not (Test-Path $OutFile)) { throw "WinPmem a échoué (code $LASTEXITCODE)" }
$item = Get-Item $OutFile
Write-Host "[+] Dump écrit : $($item.FullName) ($([math]::Round($item.Length/1GB, 2)) Go)"
Write-Host "    Copiez-le vers evidence/memory.raw sur la machine formateur, puis suivez la checklist de docs/build-the-dump.md"
