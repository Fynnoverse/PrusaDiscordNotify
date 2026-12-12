using System.Drawing;

namespace PrusaDiscordNotify;

class Colors
{
    static int blue { get; set; } = 0x3498DB;
    static int red { get; set; } = 0xE74C3C;
    static int green { get; set; } = 0x2ECC71;
    static int yellow { get; set; } = 0xF1C40F;
    static int ember { get; set; } = 0xE67E22;
    static int gray { get; set; } = 0x95A5A6;
    static int lightblue { get; set; } = 0x5DADE2;
    static int lightgreen { get; set; } = 0x58D68D;
    static int magenta { get; set; } = 0x9B59B6;

    internal static int GetColor(string color)
    {
        return color switch
        {
            "blue" => blue,
            "red" => red,
            "green" => green,
            "yellow" => yellow,
            "ember" => ember,
            "lightblue" => lightblue,
            "lightgreen" => lightgreen,
            "magenta" => magenta,
            _ => gray
        };
    }

    internal static int GetColorByState(PrusaLinkApi.PrinterState? printerState)
    {
        return printerState switch
        {
            PrusaLinkApi.PrinterState.IDLE => blue,
            PrusaLinkApi.PrinterState.BUSY => gray,
            PrusaLinkApi.PrinterState.PRINTING => yellow,
            PrusaLinkApi.PrinterState.PAUSED => blue,
            PrusaLinkApi.PrinterState.FINISHED => green,
            PrusaLinkApi.PrinterState.STOPPED => magenta,
            PrusaLinkApi.PrinterState.ERROR => red,
            PrusaLinkApi.PrinterState.ATTENTION => ember,
            PrusaLinkApi.PrinterState.READY => lightblue,
            _ => gray
        };
    }
}