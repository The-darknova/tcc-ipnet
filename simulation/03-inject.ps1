#Requires -Version 5.1
<#
.SYNOPSIS
  Injection bénigne : alloue une page RWX dans notepad.exe et y écrit NOP + bannière ASCII.
.DESCRIPTION
  windows.malfind signalera cette région (Protection PAGE_EXECUTE_READWRITE, contenu non mappé
  à un fichier). Le code n'est JAMAIS exécuté (pas de CreateRemoteThread).
  Prérequis : droits de l'utilisateur courant sur son propre notepad (pas besoin d'admin).
#>
param(
  [string]$Banner = "LAB-INJECT:TCC-IPNET"
)

$ErrorActionPreference = "Stop"

Add-Type -TypeDefinition @"
using System;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Text;

public class LabInject {
  [DllImport("kernel32.dll", SetLastError=true)] public static extern IntPtr OpenProcess(uint a, bool b, int pid);
  [DllImport("kernel32.dll", SetLastError=true)] public static extern IntPtr VirtualAllocEx(IntPtr h, IntPtr a, uint s, uint t, uint p);
  [DllImport("kernel32.dll", SetLastError=true)] public static extern bool WriteProcessMemory(IntPtr h, IntPtr a, byte[] buf, uint n, out UIntPtr w);
  [DllImport("kernel32.dll")] public static extern bool CloseHandle(IntPtr h);
  const uint PROCESS_ALL = 0x001F0FFF;
  const uint MEM_COMMIT = 0x1000, MEM_RESERVE = 0x2000;
  const uint PAGE_EXECUTE_READWRITE = 0x40;

  public static string Inject(int pid, string banner) {
    IntPtr h = OpenProcess(PROCESS_ALL, false, pid);
    if (h == IntPtr.Zero) return "OpenProcess échoué: " + Marshal.GetLastWin32Error();
    // 1 page : 32 NOP (0x90) + bannière ASCII + padding
    byte[] buf = new byte[4096];
    for (int i = 0; i < 32; i++) buf[i] = 0x90;
    byte[] b = Encoding.ASCII.GetBytes(banner);
    Buffer.BlockCopy(b, 0, buf, 32, Math.Min(b.Length, 200));
    IntPtr remote = VirtualAllocEx(h, IntPtr.Zero, (uint)buf.Length, MEM_COMMIT | MEM_RESERVE, PAGE_EXECUTE_READWRITE);
    if (remote == IntPtr.Zero) { CloseHandle(h); return "VirtualAllocEx échoué: " + Marshal.GetLastWin32Error(); }
    UIntPtr written;
    if (!WriteProcessMemory(h, remote, buf, (uint)buf.Length, out written)) {
      CloseHandle(h); return "WriteProcessMemory échoué: " + Marshal.GetLastWin32Error();
    }
    CloseHandle(h);
    return string.Format("OK : {0} octets écrits dans PID {1} @ 0x{2:X}", written, pid, remote.ToInt64());
  }
}
"@

$np = Get-Process -Name notepad -ErrorAction SilentlyContinue
if (-not $np) {
  Start-Process notepad.exe
  Start-Sleep -Seconds 1
  $np = Get-Process -Name notepad | Select-Object -First 1
} else {
  $np = $np | Select-Object -First 1
}
Write-Host "[*] Cible : notepad.exe PID=$($np.Id)"
$result = [LabInject]::Inject($np.Id, $Banner)
Write-Host "[+] $result"
Write-Host "[*] Laissez notepad.exe ouvert jusqu'à la capture mémoire."
