using System.Text.Json;
using System.Text.Json.Serialization;

namespace PrusaDiscordNotify;

internal static class PersistentState
{
    internal static PrusaLinkApi.PrinterState? LastPrinterState = null;
    internal static int? LastJobId = null;
    internal static double LastProgress = 0;
    internal static DateTime LastProgressPostTime = DateTime.MinValue;
    
    internal static BotState State = new();
    private static readonly string StateFile = "state.json";
    public class BotState
    {
        public PrusaLinkApi.PrinterState? LastPrinterState { get; set; }
        public int? LastJobId { get; set; }
        public double LastProgress { get; set; }
        public DateTime LastProgressPostTime { get; set; }
    }

    internal static void LoadState()
    {
        if (!File.Exists(StateFile))
            return;

        State = JsonSerializer.Deserialize<BotState>(
            File.ReadAllText(StateFile),
            new JsonSerializerOptions { Converters = { new JsonStringEnumConverter() } }
        ) ?? new BotState();
    }

    internal static void SaveState()
    {
        File.WriteAllText(
            StateFile,
            JsonSerializer.Serialize(State, new JsonSerializerOptions { WriteIndented = true })
        );
    }

    internal static bool ValidateAndApplyState(PrusaLinkApi.StatusPrinter printer, PrusaLinkApi.StatusJob? job)
    {
        var reset =
            State.LastPrinterState != printer.state ||
            (job != null && State.LastJobId != null && job.id != State.LastJobId) ||
            (job != null && job.progress < State.LastProgress);

        if (reset)
        {
            Console.WriteLine("Persisted state mismatch → resetting state");

            LastPrinterState = printer.state;
            LastJobId = job?.id;
            LastProgress = job?.progress ?? 0;
            LastProgressPostTime = DateTime.MinValue;

            State = new BotState
            {
                LastPrinterState = LastPrinterState,
                LastJobId = LastJobId,
                LastProgress = LastProgress,
                LastProgressPostTime = LastProgressPostTime
            };

            SaveState();
        }
        else
        {
            LastPrinterState = State.LastPrinterState;
            LastJobId = State.LastJobId;
            LastProgress = State.LastProgress;
            LastProgressPostTime = State.LastProgressPostTime;
        }
        return reset;
    }
}