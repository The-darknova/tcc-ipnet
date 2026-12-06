// Charge utile bénigne « updater.exe » pour le lab tcc-ipnet / Nordik Logistics.
// À compiler sur la VM Windows (invite de commandes développeur ou chemin .NET Framework) :
//   C:\Windows\Microsoft.NET\Framework64\v4.0.30319\csc.exe /nologo /out:%APPDATA%\Microsoft\Updater\updater.exe payload-stub.cs
// Utilisation : updater.exe <ip> <port>
// Comportement : ouvre une connexion TCP, envoie "LAB-PAYLOAD:TCC-IPNET\n", puis dort
// (garde la connexion ESTABLISHED pour windows.netscan). Aucune commande n'est exécutée.
using System;
using System.Net.Sockets;
using System.Text;
using System.Threading;

class LabPayload {
  static int Main(string[] args) {
    string ip = args.Length > 0 ? args[0] : "11.0.0.180";
    int port = 8443;
    if (args.Length > 1) int.TryParse(args[1], out port);
    try {
      using (var c = new TcpClient()) {
        c.Connect(ip, port);
        var s = c.GetStream();
        var hello = Encoding.ASCII.GetBytes("LAB-PAYLOAD:TCC-IPNET\n");
        s.Write(hello, 0, hello.Length);
        // Garde la session ouverte ~2 h (largement assez pour la capture).
        Thread.Sleep(TimeSpan.FromHours(2));
      }
    } catch (Exception e) {
      Console.Error.WriteLine("stub-lab : " + e.Message);
      // On reste vivant quand même, pour qu'un processus updater.exe apparaisse dans pslist.
      Thread.Sleep(TimeSpan.FromHours(2));
      return 1;
    }
    return 0;
  }
}
