using System.Text.Json;

namespace PrusaDiscordNotify;

internal static class I18n
{
    public enum LKey
    {
        PrinterIs,
        PrintingFile,
        Progress,
        EstimatedTime,
        RunningTime,
        NozzleTemp,
        BedTemp,
        XAxis,
        YAxis,
        ZAxis,
        PrintFan,
        HotendFan
    }
    
    private static Dictionary<LKey, string> _strings = new();
    private static Dictionary<LKey, string> _fallback = new();

    public static void Load(string lang)
    {
        _fallback = LoadFile("en");          // immer Englisch als Fallback
        _strings = LoadFile(lang);
    }

    private static Dictionary<LKey, string> LoadFile(string lang)
    {
        var path = Path.Combine(AppContext.BaseDirectory, "lang", $"{lang.ToLower()}.json");

        if (!File.Exists(path))
            return new Dictionary<LKey, string>();

        var json = File.ReadAllText(path);
        var raw = JsonSerializer.Deserialize<Dictionary<string, string>>(json)!;
        var dict = new Dictionary<LKey, string>();
        foreach (var kv in raw)
        {
            if (Enum.TryParse<LKey>(kv.Key, out var key))
                dict[key] = kv.Value;
        }
        return dict;
    }

    public static string T(LKey key)
    {
        if (_strings.TryGetValue(key, out var val) || _fallback.TryGetValue(key, out val)) return val;
        return key.ToString();
    }
}