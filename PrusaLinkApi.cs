namespace PrusaDiscordNotify;

public class PrusaLinkApi
{
    public enum PrinterState
    {
        IDLE,
        BUSY,
        PRINTING,
        PAUSED,
        FINISHED,
        STOPPED,
        ERROR,
        ATTENTION,
        READY
    }
    public class StatusResponse
    {
        public StatusPrinter printer { get; set; }
        public StatusStorage storage { get; set; }
        public StatusJob? job { get; set; }
    }
    public class StatusStorage
    {
        public string path { get; set; }
        public string name { get; set; }
        public bool read_only { get; set; }
    }
    public class StatusPrinter
    {
        public PrinterState state { get; set; }
        public double axis_z { get; set; }
        public double axis_x { get; set; }
        public double axis_y { get; set; }
        
        public double temp_nozzle { get; set; }
        public double target_nozzle { get; set; }

        public double temp_bed { get; set; }
        public double target_bed { get; set; }

        public int flow { get; set; }
        public int speed { get; set; }
        public int fan_hotend { get; set; }
        public int fan_print { get; set; }
    }
    public class StatusJob
    {
        public int id { get; set; }
        public double progress { get; set; }
        public long time_remaining { get; set; }
        public long time_printing { get; set; }
        public PrintFile? file { get; set; }
    }

    public class PrintFile
    {
        public string display_name { get; set; }
        public ulong m_timestamp { get; set; }
    }



}