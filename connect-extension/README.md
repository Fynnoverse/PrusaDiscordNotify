# Discord Notify for Prusa Connect

[English](#english) · [Deutsch](#deutsch)

## English

PrusaDiscordNotify as a **Prusa Connect Local** extension: posts the state of your printers to a Discord
channel through a webhook – with the print, progress, times, temperatures, axes, fans and a camera picture.

### Stand-alone bot or extension?

| | Stand-alone bot (`../`) | This extension |
|---|---|---|
| Works with | PrusaLink, Prusa Connect cloud, no Connect | Prusa Connect **Local** only |
| Printers | one | every printer in Connect, or the ones you name |
| Printer data | polls PrusaLink every 5 s | Connect's event stream, and Connect's device list every 15 s |
| Camera picture | ffmpeg on the camera's RTSP stream | the pictures Connect stores (no ffmpeg) |
| Runs as | its own program | a process Connect starts and stops |

Both stay. Use the bot where there is no Connect Local.

### What is posted, and when

The same as the bot:

- every change of a printer's state (IDLE, PRINTING, PAUSED, FINISHED, STOPPED, ERROR, READY),
- a new print,
- while printing: every `progress_step` percent or after `time_trigger` minutes, but at most every
  `min_post_interval` minutes. A print shorter than twice `min_post_interval` posts on progress steps only.

BUSY and ATTENTION are not posted, as in the bot. The first reading of a printer after the install is
remembered and not posted.

### Camera picture

The post carries the newest picture Connect stored for the printer. Connect stores pictures when the
camera is set up under the printer's **Cameras** tab and sends pictures (a Buddy3D camera through Prusa's
Buddy3D extension, or a camera with periodic capture on).

With `fresh_picture` on and the [Buddy3D camera](https://github.com/prusa3d/prusa-connect/tree/HEAD/extensions/buddy3d-camera)
extension installed, the extension asks the camera for a new picture right before a post and waits up to
`picture_wait` seconds for it. Without a picture the post goes out without one.

The extension asks as itself, so it needs **operate** on the Buddy3D extension. Without it Buddy3D answers
`403`; the extension then logs one line saying so and posts the last stored picture. A camera that sends a
picture every few seconds needs no fresh one: switch `fresh_picture` off.

A picture that cannot be read never stops a post: the post goes out without it.

### Settings

| Key | Default | Meaning |
|---|---|---|
| `webhook` | – | Discord webhook URL (`https://discord.com/api/webhooks/...`). Nothing is posted while it is empty. |
| `language` | `en` | `en`, `de`, `cz`, `pl`, `lt`, `tlh`, `sindarin`, `goauld` |
| `printers` | empty | Comma-separated printer names or ids. Empty: every printer. |
| `min_post_interval` | `15` | Minutes at least between two progress posts |
| `time_trigger` | `5` | Minutes after which a progress post is due |
| `progress_step` | `10` | Percent after which a progress post is due |
| `fresh_picture` | `true` | Ask a Buddy3D camera for a new picture first |
| `picture_wait` | `4` | Seconds to wait for that picture |
| `footer` | `Fynnovation` | Text after the date in the footer |

### Permissions

At install Connect shows what the extension asks for:

- `observe` – printer state, telemetry and the event stream,
- `read_storage` – the camera pictures Connect stores,
- egress to `discord.com` and `discordapp.com` – the posts,
- a call to the Buddy3D extension – "take a picture now".

Grant the viewer role on the organization (every printer) or on single printers only. The viewer role on
the organization also lets the extension read every storage of the server.

### Checking it

- `GET /api/v1/modules/com.github.aux.fynnoverse.prusadiscordnotify-connect/status` – webhook set, the
  printers followed, last post and last error per printer.
- `POST /api/v1/modules/com.github.aux.fynnoverse.prusadiscordnotify-connect/test?printer=<name>` – posts
  the printer's current state now.

### Building

```sh
make core      # Prusa Connect v0.1.0-beta.3 into .core/ (the SDK)
make check     # go vet and tests
make release   # release/ with module.yaml and the binaries
```

Install by hand on the Connect machine:

```sh
cd /var/lib/prusa-connect
sudo -u prusa-connect prusa-connect module add github.com/fynnoverse/prusadiscordnotify-connect@0.1.0 -from /path/to/release -approve
```

### Publishing

`../.github/workflows/release-connect.yml` hands a GitHub release tagged `v<version>` to Prusa's marketplace
builder, as for OpenPrintTag: public repository, environment `release` with the secret
`PRUSA_CONNECT_EXTENSION_SIGNING_KEY`, and a trusted publishing entry for this repository and workflow.

---

## Deutsch

PrusaDiscordNotify als Erweiterung für **Prusa Connect Local**: postet den Zustand deiner Drucker per Webhook
in einen Discord-Kanal – mit Druck, Fortschritt, Zeiten, Temperaturen, Achsen, Lüftern und einem Kamerabild.

### Eigenständiger Bot oder Erweiterung?

| | Eigenständiger Bot (`../`) | Diese Erweiterung |
|---|---|---|
| Funktioniert mit | PrusaLink, Prusa-Connect-Cloud, ohne Connect | nur Prusa Connect **Local** |
| Drucker | einer | alle Drucker in Connect oder die, die du nennst |
| Druckerdaten | fragt PrusaLink alle 5 s ab | Ereignisstrom von Connect, dazu alle 15 s die Geräteliste |
| Kamerabild | ffmpeg auf den RTSP-Stream der Kamera | die Bilder, die Connect speichert (kein ffmpeg) |
| Läuft als | eigenes Programm | Prozess, den Connect startet und stoppt |

Beide bleiben. Wo es kein Connect Local gibt, nimm den Bot.

### Was wann gepostet wird

Wie beim Bot:

- jeder Zustandswechsel eines Druckers (IDLE, PRINTING, PAUSED, FINISHED, STOPPED, ERROR, READY),
- ein neuer Druck,
- während des Drucks: alle `progress_step` Prozent oder nach `time_trigger` Minuten, aber höchstens alle
  `min_post_interval` Minuten. Ein Druck, der kürzer als zweimal `min_post_interval` ist, postet nur bei
  Fortschrittsschritten.

BUSY und ATTENTION werden wie beim Bot nicht gepostet. Die erste Messung eines Druckers nach der
Installation wird gemerkt und nicht gepostet.

### Kamerabild

Der Post enthält das neueste Bild, das Connect für den Drucker gespeichert hat. Connect speichert Bilder,
wenn die Kamera im Reiter **Kameras** des Druckers eingerichtet ist und Bilder liefert (eine Buddy3D-Kamera
über Prusas Buddy3D-Erweiterung oder eine Kamera mit eingeschalteter regelmäßiger Aufnahme).

Ist `fresh_picture` an und die Erweiterung
[Buddy3D camera](https://github.com/prusa3d/prusa-connect/tree/HEAD/extensions/buddy3d-camera) installiert,
fordert die Erweiterung direkt vor einem Post ein neues Bild an und wartet bis zu `picture_wait` Sekunden.
Ohne Bild geht der Post ohne Bild raus.

Die Erweiterung fragt in eigenem Namen, sie braucht deshalb **operate** auf die Buddy3D-Erweiterung. Ohne
dieses Recht antwortet Buddy3D mit `403`; die Erweiterung schreibt das einmal ins Log und postet das letzte
gespeicherte Bild. Schickt die Kamera ohnehin alle paar Sekunden ein Bild, braucht es kein frisches:
`fresh_picture` ausschalten.

Ein Bild, das sich nicht lesen lässt, hält keinen Post auf: Der Post geht dann ohne Bild raus.

### Einstellungen

| Schlüssel | Standard | Bedeutung |
|---|---|---|
| `webhook` | – | Discord-Webhook-URL (`https://discord.com/api/webhooks/...`). Solange leer, wird nichts gepostet. |
| `language` | `en` | `en`, `de`, `cz`, `pl`, `lt`, `tlh`, `sindarin`, `goauld` |
| `printers` | leer | Druckernamen oder IDs, durch Komma getrennt. Leer: alle Drucker. |
| `min_post_interval` | `15` | Mindestens so viele Minuten zwischen zwei Fortschrittsposts |
| `time_trigger` | `5` | Nach so vielen Minuten ist ein Fortschrittspost fällig |
| `progress_step` | `10` | Nach so vielen Prozent ist ein Fortschrittspost fällig |
| `fresh_picture` | `true` | Buddy3D-Kamera vorher um ein neues Bild bitten |
| `picture_wait` | `4` | Sekunden Wartezeit auf dieses Bild |
| `footer` | `Fynnovation` | Text nach dem Datum in der Fußzeile |

### Berechtigungen

Bei der Installation zeigt Connect, was die Erweiterung verlangt:

- `observe` – Druckerzustand, Telemetrie und Ereignisstrom,
- `read_storage` – die Kamerabilder, die Connect speichert,
- Verbindungen nach `discord.com` und `discordapp.com` – die Posts,
- ein Aufruf der Buddy3D-Erweiterung – „Bild jetzt aufnehmen“.

Gib ihr die Viewer-Rolle auf die Organisation (alle Drucker) oder nur auf einzelne Drucker. Die Viewer-Rolle
auf die Organisation erlaubt ihr auch, alle Speicher des Servers zu lesen.

### Prüfen

- `GET /api/v1/modules/com.github.aux.fynnoverse.prusadiscordnotify-connect/status` – Webhook gesetzt,
  verfolgte Drucker, letzter Post und letzter Fehler je Drucker.
- `POST /api/v1/modules/com.github.aux.fynnoverse.prusadiscordnotify-connect/test?printer=<Name>` – postet
  den aktuellen Zustand des Druckers sofort.

### Bauen

```sh
make core      # Prusa Connect v0.1.0-beta.3 nach .core/ (das SDK)
make check     # go vet und Tests
make release   # release/ mit module.yaml und den Programmen
```

Von Hand auf dem Connect-Rechner installieren:

```sh
cd /var/lib/prusa-connect
sudo -u prusa-connect prusa-connect module add github.com/fynnoverse/prusadiscordnotify-connect@0.1.0 -from /pfad/zu/release -approve
```

### Veröffentlichen

`../.github/workflows/release-connect.yml` gibt ein GitHub-Release mit dem Tag `v<Version>` an Prusas
Marktplatz-Builder, wie bei OpenPrintTag: öffentliches Repository, Environment `release` mit dem Secret
`PRUSA_CONNECT_EXTENSION_SIGNING_KEY` und ein Trusted-Publishing-Eintrag für dieses Repository und diesen
Workflow.
