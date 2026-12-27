# Changelog

## 0.1.5

- New options `connect_url` and `connect_token`: with a Connect API credential (scope `read`) a post carries the current picture of the printer's camera, read from `GET /api/v1/cameras/{camera}/snapshot`, whatever type of camera feeds it. The camera is found by its printer. Without a credential, or when that fails, the last stored picture is used as before.
- `egress` now also lists the address in `connect_url`, on ports 80, 443 and 8080.
- The license is now GPL-3.0-or-later (was MIT).

## 0.1.4

No functional change; version bump so the release tag matches `module.yaml`.

## 0.1.3

Change from Prusa's review of 0.1.2.

- `checkWebhook` refuses a host with any non-ASCII character before comparing it. `strings.ToLower` folds `İ` (U+0130) to `i`, so `https://dİscord.com/…` passed the check while Go connected to `xn--discord-7he.com`, which `egress` does not declare.

## 0.1.2

- `GET /status` and `POST /test` act as the caller: they read the host's principal (`routesapi.PrincipalOf`), list the printers as that person and cover only the printers they may see. A request without a principal is refused with `403 NO_PRINCIPAL`.
- `POST /test?printer=` respects the `printers` option: a printer it does not follow is answered as not found.
- The webhook URL no longer leaks: a failed post gives a fixed message (timeout, unreachable, or Discord's status code with a fixed reason) in `last_error` of `GET /status`, `detail` of `POST /test`, the log and `state.json`. Errors kept in `state.json` by older versions are dropped on start.
- Posts use the module's own HTTP client, which never follows a redirect.
- The webhook must use port 443 and carry no user name or password.
- The webhook must be a Discord webhook address: the path `/api[/v<n>]/…/<id>/<token>` and no query but `thread_id` (digits) and `wait` (`true`/`false`). Any other path on `discord.com` or `discordapp.com` is refused.
- The host's clients are built before the module serves its first request, so `GET /status` and `POST /test` no longer race with the start; before that `POST /test` answers `409 NOT_READY`.
- `POST /test` runs one post at a time together with the module's own posts, and at most once every 10 seconds; an earlier one is answered `429 RATE_LIMITED` with `Retry-After`. It reads the picture and asks Buddy3D as the caller.
- Pictures: only a whole JPEG of at most 8 MiB is attached. A larger picture, another format, or a read that failed part way leaves the picture out instead of attaching part of it. A post Discord answers with `413` is sent once more without the picture.
- A post Discord rate limits (`429`) is sent once more when `Retry-After` is at most 5 seconds.
- Printer and file names are escaped for Discord markdown, posts carry `allowed_mentions` with an empty `parse` list so a name never pings anyone, and title, description, fields and footer are cut to Discord's limits without splitting a character.
- Log lines quote printer names and states, so a name cannot forge a log line.
- Printers that are no longer in Connect's device list are dropped from `state.json` and the picture cache.
- A reading without a progress value no longer counts as a progress that went back, which posted a spurious restart.
- Corrected: the fresh-picture call to Buddy3D needs no `operate` right. The host lets the module's own call through on the manifest's `calls:` entry approved at install, and Buddy3D's snapshot route checks no rights of its own. The log now says why a call failed (calls entry not approved, Buddy3D not running, camera unknown, `401`/`403` from Buddy3D) and suggests approving the module's calls at install or switching `fresh_picture` off. The 0.1.0 note below about what to grant was wrong.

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
