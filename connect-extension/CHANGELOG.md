# Changelog

## 0.1.1

- The `webhook` option and the README no longer show an example Discord webhook address; they say where to find the URL in Discord. Nothing else changed.

## 0.1.0

First version: PrusaDiscordNotify as a Prusa Connect extension.

- Follows every printer in Connect (or the ones named in `printers`) through Connect's event stream and device list instead of polling one PrusaLink printer.
- Same triggers as the stand-alone bot: state changes, new prints, progress steps, time trigger, minimum interval, short prints.
- Camera picture from the pictures Connect stores; asks a Buddy3D camera for a fresh one first when the Buddy3D extension is installed.
- Same embed and the same languages as the stand-alone bot.
- `GET /status` and `POST /test` for checking the setup.
- A picture that cannot be read never stops a post; it goes out without one.
- A refused fresh-picture request (`403` from Buddy3D) is logged once with what to grant, and the last stored picture is used.
