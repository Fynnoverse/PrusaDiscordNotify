using System.Text.Json;

namespace PrusaDiscordNotify;

public class Config
{
    public string printer_name { get; set; } = "Prusa Printer";
    public string language { get; set; } = "en";
    public string api_base_url { get; set; } = "http://YOUR_PRINTER_IP/api/v1/";
    public string api_key { get; set; } = "PrusaLinkPassword";
    public string DC_Webhook { get; set; } = "DiscordWebhoolURL";
    public string rtspUrl { get; set; } = "rtsp://YOUR_BUDDYCAM_IP/live";
    // Bildquelle: "rtsp" (Standard, auch für die Prusa-Cloud) oder "connect" (Prusa Connect Local).
    public string camera_source { get; set; } = "rtsp";
    public string connect_url { get; set; } = "http://YOUR_CONNECT_HOST:8080/";
    public string connect_token { get; set; } = "";   // API-Token aus Connect Local, Scope "operate"
    // true = selbstsigniertes HTTPS-Zertifikat von Connect Local akzeptieren (nur für connect_url).
    public bool connect_allow_self_signed { get; set; } = false;
    public string connect_camera { get; set; } = "";  // Kameraname wie in Connect
    // Modul, das ein frisches Bild anfordern kann; leer = nur das letzte vorhandene Bild holen.
    public string connect_camera_module { get; set; } = "com.github.aux.prusa3d.buddy3d-camera";
    public int connect_snapshot_wait { get; set; } = 3; // Sekunden, bis das angeforderte Bild da ist
    public string output { get; set; } = "snapshot.jpg";
    public bool delete { get; set; } = true;
    public int MinPostInterval { get; set; } = 15;   // Buffer: mindestens X Minuten zwischen Posts
    public int TimeTrigger { get; set; } = 5;        // Zusätzlicher Zeit-Trigger: spätestens alle X Minuten posten
    public double ProgressStep { get; set; } = 10.0; // Fortschritt-Trigger: alle X% posten
    internal static Config ConfigLoader()
    {
        if (!File.Exists("config.json"))
        {
            File.WriteAllText("config.json", JsonSerializer.Serialize(new Config(), new JsonSerializerOptions { WriteIndented = true }));
            throw new Exception("config.json not found (created default)\nPlease edit.");
        }
        var config = JsonSerializer.Deserialize<Config>(File.ReadAllText("config.json"));
        return config ?? throw new Exception("Failed to load config.json");
    }
}