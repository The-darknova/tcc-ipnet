// Lance un processus enfant en forçant le PID parent (usurpation pédagogique).
// Compilation :
//   C:\Windows\Microsoft.NET\Framework64\v4.0.30319\csc.exe /nologo /out:parent-spawn.exe parent-spawn.cs
// Utilisation :
//   parent-spawn.exe <pidParent> <cheminExe> <arguments...>
// Permet d'obtenir dans pstree : winword.exe → powershell.exe
using System;
using System.Runtime.InteropServices;

class ParentSpawn {
  const uint EXTENDED_STARTUPINFO_PRESENT = 0x00080000;
  const int PROC_THREAD_ATTRIBUTE_PARENT_PROCESS = 0x00020000;

  [StructLayout(LayoutKind.Sequential)]
  struct STARTUPINFO {
    public int cb; public IntPtr lpReserved, lpDesktop, lpTitle;
    public int dwX, dwY, dwXSize, dwYSize, dwXCountChars, dwYCountChars, dwFillAttribute, dwFlags;
    public short wShowWindow, cbReserved2; public IntPtr lpReserved2, hStdInput, hStdOutput, hStdError;
  }
  [StructLayout(LayoutKind.Sequential)]
  struct STARTUPINFOEX { public STARTUPINFO StartupInfo; public IntPtr lpAttributeList; }
  [StructLayout(LayoutKind.Sequential)]
  struct PROCESS_INFORMATION { public IntPtr hProcess, hThread; public int dwProcessId, dwThreadId; }
  [StructLayout(LayoutKind.Sequential)]
  struct SECURITY_ATTRIBUTES { public int nLength; public IntPtr lpSecurityDescriptor; public bool bInheritHandle; }

  [DllImport("kernel32.dll", SetLastError = true)]
  static extern bool InitializeProcThreadAttributeList(IntPtr lpAttributeList, int dwAttributeCount, int dwFlags, ref IntPtr lpSize);
  [DllImport("kernel32.dll", SetLastError = true)]
  static extern bool UpdateProcThreadAttribute(IntPtr lpAttributeList, uint dwFlags, IntPtr Attribute, IntPtr lpValue,
    IntPtr cbSize, IntPtr lpPreviousValue, IntPtr lpReturnSize);
  [DllImport("kernel32.dll", SetLastError = true)]
  static extern void DeleteProcThreadAttributeList(IntPtr lpAttributeList);
  [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
  static extern bool CreateProcessW(string lpApplicationName, string lpCommandLine, IntPtr lpProcessAttributes,
    IntPtr lpThreadAttributes, bool bInheritHandles, uint dwCreationFlags, IntPtr lpEnvironment,
    string lpCurrentDirectory, ref STARTUPINFOEX lpStartupInfo, out PROCESS_INFORMATION lpProcessInformation);
  [DllImport("kernel32.dll", SetLastError = true)]
  static extern IntPtr OpenProcess(uint dwDesiredAccess, bool bInheritHandle, int dwProcessId);
  [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr h);

  const uint PROCESS_CREATE_PROCESS = 0x0080;

  static int Main(string[] args) {
    if (args.Length < 2) {
      Console.Error.WriteLine("Utilisation : parent-spawn.exe <pidParent> <exe> [args...]");
      return 2;
    }
    int ppid = int.Parse(args[0]);
    string exe = args[1];
    string cmd = "\"" + exe + "\"";
    for (int i = 2; i < args.Length; i++) cmd += " " + args[i];

    IntPtr hParent = OpenProcess(PROCESS_CREATE_PROCESS, false, ppid);
    if (hParent == IntPtr.Zero) { Console.Error.WriteLine("OpenProcess parent : échec " + Marshal.GetLastWin32Error()); return 1; }

    IntPtr size = IntPtr.Zero;
    InitializeProcThreadAttributeList(IntPtr.Zero, 1, 0, ref size);
    IntPtr list = Marshal.AllocHGlobal(size);
    InitializeProcThreadAttributeList(list, 1, 0, ref size);

    IntPtr parentPtr = Marshal.AllocHGlobal(IntPtr.Size);
    Marshal.WriteIntPtr(parentPtr, hParent);
    UpdateProcThreadAttribute(list, 0, (IntPtr)PROC_THREAD_ATTRIBUTE_PARENT_PROCESS, parentPtr,
      (IntPtr)IntPtr.Size, IntPtr.Zero, IntPtr.Zero);

    var si = new STARTUPINFOEX();
    si.StartupInfo.cb = Marshal.SizeOf(typeof(STARTUPINFOEX));
    si.lpAttributeList = list;
    PROCESS_INFORMATION pi;
    bool ok = CreateProcessW(null, cmd, IntPtr.Zero, IntPtr.Zero, false, EXTENDED_STARTUPINFO_PRESENT,
      IntPtr.Zero, null, ref si, out pi);

    DeleteProcThreadAttributeList(list);
    Marshal.FreeHGlobal(list); Marshal.FreeHGlobal(parentPtr); CloseHandle(hParent);
    if (!ok) { Console.Error.WriteLine("CreateProcess : échec " + Marshal.GetLastWin32Error()); return 1; }
    Console.WriteLine("OK : enfant PID=" + pi.dwProcessId + ", parent usurpé=" + ppid);
    CloseHandle(pi.hThread); CloseHandle(pi.hProcess);
    return 0;
  }
}
