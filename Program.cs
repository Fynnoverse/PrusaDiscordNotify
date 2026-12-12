using System.Diagnostics;
using System.Drawing;
using System.Net;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using Xabe.FFmpeg;
using Xabe.FFmpeg.Downloader;

namespace PrusaDiscordNotify;

static class PrusaDiscordNotify
{

    private static HttpClient client;
    private static Config _config;

    public static PrusaLinkApi.StatusPrinter? Printer;
    public static PrusaLinkApi.StatusJob? Job;
    
    private static readonly TimeSpan PollInterval = TimeSpan.FromSeconds(5);
    private static readonly double ProgressStepDefault = 10.0;

    static async Task Main(string[] args)
    {
        var cts = new CancellationTokenSource();
        
        Console.CancelKeyPress += (sender, e) =>
        {
            Console.WriteLine("Shutdown requested...");
            e.Cancel = true;
            cts.Cancel();
        };

        AppDomain.CurrentDomain.ProcessExit += (_, _) =>
        {
            Console.WriteLine("Process exit requested...");
            cts.Cancel();
        };
        var ffmpegPath = AppContext.BaseDirectory;

        if (!File.Exists(Path.Combine(ffmpegPath, "ffmpeg")))
        {
            //ffmpeg should be installed as a requirement
            //await FFmpegDownloader.GetLatestVersion(FFmpegVersion.Official,ffmpegPath);
        }
        _config = Config.ConfigLoader();
        I18n.Load(_config.language.ToLower());
        PersistentState.LoadState();
        
        PersistentState.LastPrinterState = PersistentState.State.LastPrinterState;
        PersistentState.LastJobId = PersistentState.State.LastJobId;
        PersistentState.LastProgress = PersistentState.State.LastProgress;
        PersistentState.LastProgressPostTime = PersistentState.State.LastProgressPostTime;

        var hanlder = new HttpClientHandler()
        {
            Credentials = new NetworkCredential("maker", _config.api_key),
            PreAuthenticate = false,
            UseCookies = true
        };

        client = new HttpClient(hanlder)
        {
            BaseAddress = new Uri(_config.api_base_url),
            Timeout = TimeSpan.FromSeconds(10)
        };

        client.DefaultRequestHeaders.Accept.Clear();
        client.DefaultRequestHeaders.Accept.ParseAdd("application/json");

        try
        {
            while (!cts.Token.IsCancellationRequested)
            {
                try
                {
                    await PollPrinterAsync(cts.Token);
                }
                catch (OperationCanceledException)
                {
                    break;
                }
                catch (Exception ex)
                {
                    // Fehler melden und weiterlaufen, statt still zu beenden.
                    Console.WriteLine($"Error: {Describe(ex)}");
                }

                await Task.Delay(PollInterval, cts.Token);
            }
        }
        finally
        {
            Console.WriteLine("Shutdown complete.");
        }
    }

    static async Task PollPrinterAsync(CancellationToken ct)
    {
        ct.ThrowIfCancellationRequested();
        var options = new JsonSerializerOptions
        {
            PropertyNameCaseInsensitive = true,
            Converters = { new JsonStringEnumConverter() }
        };

        var statusJson = await GetData("status", ct);
        if(statusJson == "ERROR")return;
        var status = JsonSerializer.Deserialize<PrusaLinkApi.StatusResponse>(statusJson, options);
        if (status?.printer == null)
            return;

        Printer = status.printer;
        if(Printer.state is PrusaLinkApi.PrinterState.BUSY or PrusaLinkApi.PrinterState.ATTENTION)return;
        if (status.job != null)
        {
            var jobstring = await GetData("job", ct);
            if(jobstring != "ERROR")Job = JsonSerializer.Deserialize<PrusaLinkApi.StatusJob>(
                jobstring, options);
        }
        else
        {
            Job = null;
        }
        var shouldSend = false;
        shouldSend = PersistentState.ValidateAndApplyState(Printer, Job);
        
        var minPostInterval = TimeSpan.FromMinutes(_config.MinPostInterval);
        var timeTriggerInterval = TimeSpan.FromMinutes(_config.TimeTrigger);
        var progressStep = _config.ProgressStep > 0 ? _config.ProgressStep : ProgressStepDefault;
        
        var now = DateTime.UtcNow;
        
        if (PersistentState.LastPrinterState != Printer.state)
        {
            Console.WriteLine($"State changed: {PersistentState.LastPrinterState} → {Printer.state}");
            shouldSend = true;
            PersistentState.LastPrinterState = Printer.state;
        }
        if (Printer.state is PrusaLinkApi.PrinterState.PRINTING
            or PrusaLinkApi.PrinterState.PAUSED)
        {
            if (Job?.id != null)
            {
                if (PersistentState.LastJobId != Job.id)
                {
                    Console.WriteLine("New job detected");
                    shouldSend = true;

                    PersistentState.LastJobId = Job.id;
                    PersistentState.LastProgress = Job.progress;
                    PersistentState.LastProgressPostTime = now;
                }
                else
                {
                    var estimatedTotalSeconds = Job.time_printing + Job.time_remaining;
                    var isShortPrint = estimatedTotalSeconds > 0 && TimeSpan.FromSeconds(estimatedTotalSeconds) < minPostInterval * 2;
                    var progressTrigger = Job.progress >= PersistentState.LastProgress + progressStep - 0.01;
                    if (isShortPrint)
                    {
                        if (progressTrigger)
                        {
                            Console.WriteLine("Short print → progress trigger only");
                            shouldSend = true;

                            PersistentState.LastProgress = Job.progress;
                            PersistentState.LastProgressPostTime = now;
                        }
                    }
                    else
                    {
                        var bufferElapsed =
                            now - PersistentState.LastProgressPostTime >= minPostInterval;

                        var timeTrigger =
                            now - PersistentState.LastProgressPostTime >= timeTriggerInterval;

                        if (bufferElapsed && (progressTrigger || timeTrigger))
                        {
                            Console.WriteLine(
                                $"Buffered trigger → {(progressTrigger ? "progress" : "time")}"
                            );

                            shouldSend = true;
                            PersistentState.LastProgress = Job.progress;
                            PersistentState.LastProgressPostTime = now;
                        }
                    }
                }
            }
        }
        if (shouldSend)
        {
            byte[] img;
            try
            {
                img = await GetImageAsync(ct);
            }
            catch (Exception ex) when (ex is not OperationCanceledException)
            {
                // Ohne Bild posten, statt den ganzen Post zu verlieren.
                Console.WriteLine($"No camera picture ({_config.camera_source}): {Describe(ex)}");
                img = [];
            }
            await SendToDiscord(img);
            // Persisted State updaten
            PersistentState.State.LastPrinterState = PersistentState.LastPrinterState;
            PersistentState.State.LastJobId = PersistentState.LastJobId;
            PersistentState.State.LastProgress = PersistentState.LastProgress;
            PersistentState.State.LastProgressPostTime = PersistentState.LastProgressPostTime;
            PersistentState.SaveState();
        }
    }

    static async Task<string> GetData(string request, CancellationToken ct)
    {
        try
        {
            var respone = await client.GetAsync(request, ct);
            var pak = await respone.Content.ReadAsStringAsync();
            return pak;
        }
        catch
        {
            //Console.WriteLine(ex.Message);
            return "ERROR";
        }
    }

    // Bildquelle nach config.json: "connect" = Prusa Connect Local, sonst RTSP per ffmpeg.
    static Task<byte[]> GetImageAsync(CancellationToken ct) =>
        string.Equals(_config.camera_source, "connect", StringComparison.OrdinalIgnoreCase)
            ? GetConnectSnapshotAsync(ct)
            : GetSnapshotAsync(_config.rtspUrl);

    // Holt das letzte Kamerabild aus Prusa Connect Local. Ist connect_camera_module gesetzt,
    // wird die Kamera vorher über das Modul (z. B. Buddy3D) um ein frisches Bild gebeten.
    static async Task<byte[]> GetConnectSnapshotAsync(CancellationToken ct)
    {
        // Connect Local mit eigenem (selbstsigniertem) Zertifikat: nur bei connect_allow_self_signed = true
        // akzeptieren, und nur für connect_url. Discord wird weiter normal geprüft.
        var tls = new HttpClientHandler();
        if (_config.connect_allow_self_signed)
            tls.ServerCertificateCustomValidationCallback = HttpClientHandler.DangerousAcceptAnyServerCertificateValidator;
        using var http = new HttpClient(tls)
        {
            BaseAddress = new Uri(_config.connect_url),
            Timeout = TimeSpan.FromSeconds(15)
        };
        http.DefaultRequestHeaders.Authorization =
            new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", _config.connect_token);
        var camera = Uri.EscapeDataString(_config.connect_camera);

        if (!string.IsNullOrWhiteSpace(_config.connect_camera_module))
        {
            try
            {
                var asked = await http.PostAsync(
                    $"api/v1/modules/{_config.connect_camera_module}/cameras/{camera}/snapshot", null, ct);
                if (asked.IsSuccessStatusCode)
                    await Task.Delay(TimeSpan.FromSeconds(Math.Max(0, _config.connect_snapshot_wait)), ct);
                else
                    Console.WriteLine($"Connect: no fresh picture ({(int)asked.StatusCode}), using the last one");
            }
            catch (Exception ex) when (ex is not OperationCanceledException)
            {
                Console.WriteLine($"Connect: no fresh picture ({Describe(ex)}), using the last one");
            }
        }

        var resp = await http.GetAsync($"api/v1/cameras/{camera}/snapshot", ct);
        if (resp.StatusCode == HttpStatusCode.NoContent)
            throw new Exception("Connect: the camera has no picture yet");
        if (!resp.IsSuccessStatusCode)
            throw new Exception($"Connect snapshot error {(int)resp.StatusCode}: {await resp.Content.ReadAsStringAsync(ct)}");

        var bytes = await resp.Content.ReadAsByteArrayAsync(ct);
        if (!_config.delete) await File.WriteAllBytesAsync(_config.output, bytes, ct);
        return bytes;
    }

    // Fehlermeldung samt innerer Ursachen in einer Zeile, z. B. der genaue TLS-Grund.
    static string Describe(Exception ex)
    {
        var parts = new List<string>();
        for (var e = ex; e != null; e = e.InnerException)
            parts.Add($"{e.GetType().Name}: {e.Message}");
        return string.Join(" -> ", parts);
    }

    static async Task<byte[]> GetSnapshotAsync(string rtspUrl)
    {
        var conversion = FFmpeg.Conversions.New()
            .AddParameter("-rtsp_transport tcp", ParameterPosition.PreInput)
            .AddParameter($"-i \"{rtspUrl}\"", ParameterPosition.PreInput)
            .AddParameter("-frames:v 1")
            .AddParameter("-q:v 2")
            .SetOutput(_config.output);

        await conversion.Start();

        var bytes = await File.ReadAllBytesAsync(_config.output);
        if (_config.delete) File.Delete(_config.output);
        return bytes;
    }

    static async Task SendToDiscord(byte[] jpegBytes)
    {
        using var client = new HttpClient();
        using var form = new MultipartFormDataContent();

        var fields = new List<object>();
        //var desc = $"Der Drucker-Status ist **``{Printer.state.ToString()}``**";
        var desc = "";

        if (Job?.id != null)
        {
            desc += $"\n{I18n.T(I18n.LKey.PrintingFile)}:\n**{Job.file.display_name.Replace(".bgcode", "").Replace(".gcode", "")}**";
            fields.Add(new { name = $"{I18n.T(I18n.LKey.Progress)}", value = $"{Job?.progress ?? 0}%", inline = true });
            fields.Add(new { name = $"{I18n.T(I18n.LKey.EstimatedTime)}", value = $"{TimeSpan.FromSeconds(Job.time_remaining):g}", inline = true });
            fields.Add(new { name = $"{I18n.T(I18n.LKey.RunningTime)}", value = $"{TimeSpan.FromSeconds(Job.time_printing):g}", inline = true });
        }

        fields.Add(new { name = $"{I18n.T(I18n.LKey.NozzleTemp)}", value = $"{Printer?.temp_nozzle ?? 0}/{Printer?.target_nozzle ?? 0}°C", inline = true });
        fields.Add(new { name = $"{I18n.T(I18n.LKey.BedTemp)}", value = $"{Printer?.temp_bed ?? 0}/{Printer?.target_bed ?? 0}°C", inline = true });
        fields.Add(new { name = "\u200b", value = "\u200b", inline = true });
        if (Job?.id != null)
        {
            fields.Add(new { name = $"{I18n.T(I18n.LKey.ZAxis)}", value = $"{Printer?.axis_z ?? 0}mm", inline = true });
            fields.Add(new { name = "\u200b", value = "\u200b", inline = true });
            fields.Add(new { name = "\u200b", value = "\u200b", inline = true });
        }
        else
        {
            fields.Add(new { name = $"{I18n.T(I18n.LKey.XAxis)}", value = $"{Printer?.axis_x ?? 0}mm", inline = true });
            fields.Add(new { name = $"{I18n.T(I18n.LKey.YAxis)}", value = $"{Printer?.axis_y ?? 0}mm", inline = true });
            fields.Add(new { name = $"{I18n.T(I18n.LKey.ZAxis)}", value = $"{Printer?.axis_z ?? 0}mm", inline = true });
        }
        fields.Add(new { name = $"{I18n.T(I18n.LKey.PrintFan)}", value = $"{Printer?.fan_print ?? 0}RPM", inline = true });
        fields.Add(new { name = $"{I18n.T(I18n.LKey.HotendFan)}", value = $"{Printer?.fan_hotend ?? 0}RPM", inline = true });
        fields.Add(new { name = "\u200b", value = "\u200b", inline = true });
        var color = Colors.GetColorByState(Printer?.state);
        var payload = new
        {
            embeds = new[]
            {
                new
                {
                    title = $"{_config.printer_name} {I18n.T(I18n.LKey.PrinterIs)} {Printer?.state}",
                    description = desc,
                    color,
                    image = jpegBytes.Length > 0 ? new { url = $"attachment://{_config.output}" } : null,
                    footer = new { text = $"{DateTime.Now:dd.MM.yyyy HH:mm}h - Fynnovation" },
                    fields = fields.ToArray()
                }
            }
        };

        var json = JsonSerializer.Serialize(payload,
            new JsonSerializerOptions { DefaultIgnoreCondition = JsonIgnoreCondition.WhenWritingNull });
        form.Add(new StringContent(json, Encoding.UTF8, "application/json"), "payload_json");

        if (jpegBytes.Length > 0)
        {
            var img = new ByteArrayContent(jpegBytes);
            img.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("image/jpeg");
            form.Add(img, "files[0]", _config.output);
        }

        var resp = await client.PostAsync(_config.DC_Webhook, form);

        if (!resp.IsSuccessStatusCode)
        {
            var err = await resp.Content.ReadAsStringAsync();
            throw new Exception($"Discord error {resp.StatusCode}: {err}");
        }
    }
}
