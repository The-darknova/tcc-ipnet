// Stub benin nomme kubectl.exe : reste vivant pour apparaitre dans
// windows.pstree / windows.cmdline / windows.envars du dump.
// Compile : csc /nologo /out:kubectl.exe kubectl-stub.cs
// Usage   : kubectl.exe --kubeconfig C:\Users\ratz\.kube\config get pods -n finance
using System;
using System.Threading;

class KubectlStub {
  static int Main(string[] args) {
    // Affiche les arguments (visibles dans windows.cmdline) puis reste actif.
    Console.WriteLine("kubectl-stub (lab tcc-ipnet)");
    foreach (var a in args) Console.WriteLine("  arg: " + a);
    // Connexion vers l'API fictive pour creer une ligne netscan ESTABLISHED.
    try {
      var c = new System.Net.Sockets.TcpClient();
      c.Connect("11.0.0.240", 6443);
      Thread.Sleep(TimeSpan.FromHours(2));
    } catch {
      // Sans API joignable, on reste vivant quand meme.
      Thread.Sleep(TimeSpan.FromHours(2));
    }
    return 0;
  }
}
