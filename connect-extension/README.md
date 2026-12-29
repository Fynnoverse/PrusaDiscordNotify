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
| Camera picture | ffmpeg on the camera's RTSP stream | the camera's current picture from Connect, or the last one it stored (no ffmpeg) |
| Runs as | its own program | a process Connect starts and stops |

Both stay. Use the bot where there is no Connect Local.

### Installation

#### From the Plugin Marketplace (recommended)

Open the [extension's page in the Plugin Marketplace](https://plugin-marketplace.prusa3d.com/connect/extensions/com.github.aux.fynnoverse.discordnotify-connect)
and choose **Install in Connect Local**. Your Connect opens and installs the extension once you confirm. Then enter the
[webhook](#settings) in the extension's settings.

> [!NOTE]
> The marketplace offers only the latest version that **Prusa has reviewed**. It can be older than this repository and
> its [releases](https://github.com/Fynnoverse/PrusaDiscordNotify/releases), so functions described here may still be
> missing there. What each version brought is in the [changelog](CHANGELOG.md).

#### By hand (newest state)

> [!WARNING]
> Installing by hand **bypasses Prusa's review**. What you build from this repository, from `main` as well as from `rc`,
> is not the package Prusa checked for the marketplace. You install it at your own risk. If you want the reviewed
> version, use the [marketplace](#from-the-plugin-marketplace-recommended).

The GitHub releases contain the source, not a built extension, so you build it yourself, on the server or on another
computer.

**1. Get the source.** You need [Git](https://git-scm.com/downloads) and the tools listed under [Building](#building).

```sh
git clone https://github.com/Fynnoverse/PrusaDiscordNotify.git
cd PrusaDiscordNotify/connect-extension
```

**2. Choose the branch.** After cloning you are on `main`.

| Branch | What it is | Switch to it |
|---|---|---|
| `main` | the last release; it may still be waiting for Prusa's review | `git switch main` |
| `rc` | release candidate: the next version, newer but less tested, may have bugs | `git switch rc` |

**3. Build.** This creates the folder `release/` (without `make`, see [Building](#building)):

```sh
make release
```

**4. Copy to the server.** Only if you built on another computer; `release/` lands in your home folder on the server:

```sh
scp -r release USER@SERVER:
```

**5. Install.** Run this on the server, in the folder that contains `release/`. The first line takes the version from
`release/module.yaml`.

If Connect runs as a systemd service (`prusa-connect.service`), install as the service user, from the service's folder
and with the same configuration file the service starts with (`systemctl cat prusa-connect` shows it after `-config`):

```sh
VERSION=$(sed -n 's/^version: *//p' release/module.yaml | tr -d '\r')
sudo rm -rf /tmp/discordnotify-release
sudo cp -r release /tmp/discordnotify-release
sudo chown -R prusa-connect: /tmp/discordnotify-release
cd /var/lib/prusa-connect
sudo -u prusa-connect ./bin/prusa-connect module add github.com/fynnoverse/discordnotify-connect@$VERSION -config /etc/prusa-connect/config.yaml -from /tmp/discordnotify-release -approve
sudo systemctl restart prusa-connect
```

Otherwise, run this and then restart Connect (on Windows in Git Bash). If you start Connect with `-config <file>`, add
the same option here:

```sh
VERSION=$(sed -n 's/^version: *//p' release/module.yaml | tr -d '\r')
prusa-connect module add github.com/fynnoverse/discordnotify-connect@$VERSION -from ./release -approve
```

`-approve` enables the extension and grants what it asks for (see [Permissions](#permissions)).

**6. Set the webhook.** Reload the Connect page, open the settings of **Discord Notify** and enter your Discord webhook
address as `webhook`. Nothing is posted before that. All other options are under [Settings](#settings).

**Updating:** in the folder `connect-extension`, fetch the new state of your branch and build again, then repeat steps 4
and 5. Your settings are kept. If you copy to the server, delete the old `release/` there first.

```sh
git pull
rm -rf release
make release
```

If the update changed `CORE_REF` in the [`Makefile`](Makefile), delete the folder `.core/` before building, so that the
matching Prusa Connect source is fetched.

### What is posted, and when

The same as the bot:

- every change of a printer's state (IDLE, PRINTING, PAUSED, FINISHED, STOPPED, ERROR, READY),
- a new print,
- while printing: every `progress_step` percent or after `time_trigger` minutes, but at most every
  `min_post_interval` minutes. A print shorter than twice `min_post_interval` posts on progress steps only.

BUSY and ATTENTION are not posted, as in the bot. The first reading of a printer after the install is
remembered and not posted.

### Camera picture

**Current picture (recommended):** create a credential with the scope `read` in Connect under **Settings**,
**API credentials**, and enter it as `connect_token`. The extension then finds the printer's camera by
itself and reads its current picture from Connect, whether a Buddy3D camera or another type feeds it.
`connect_url` only needs a change when Connect does not listen on port 8080 of the same machine; the
certificate of an `https` address must be valid. Connect hands an extension no current picture without a
credential, so there is no way around it.

The camera needs a still image in Connect. Connect takes none out of an RTSP stream: set `snapshot_url` on
an RTSP camera, or let the camera send its pictures to Connect.

**Stored picture:** without `connect_token`, or when the current picture cannot be read (the log says why
once), the post carries the newest picture Connect stored for the printer. Connect stores pictures only
with periodic capture on (`snapshot_every` in the camera's settings).

With `fresh_picture` on and the [Buddy3D camera](https://github.com/prusa3d/prusa-connect/tree/HEAD/extensions/buddy3d-camera)
extension installed, the extension asks the camera for a new picture right before a post and waits up to
`picture_wait` seconds for it. Without a picture the post goes out without one.

The extension asks as itself. Connect lets that call through because of the Buddy3D entry under `calls:`
in the manifest, which you approve at install; no further right on Buddy3D is needed. If the call fails –
the calls entry was not approved, Buddy3D is not running, does not know the camera, or answers `403`/`401`
– the extension logs one line saying why and posts the last stored picture. Approve the extension's calls
at install (add it again with `-approve`), or switch `fresh_picture` off. A camera that sends a picture
every few seconds needs no fresh one either: switch `fresh_picture` off.

A picture that cannot be read never stops a post: the post goes out without it. Only a whole JPEG of at
most 8 MiB is attached; a larger picture, any other format, or a picture that could not be read completely
is left out. If Discord finds a post too large (`413`), it is sent once more without the picture.

Printer and file names are shown as written: Discord markdown in them is escaped, and the post never
pings anyone (`@everyone`, `@here`, users and roles stay plain text). Overlong texts are cut to Discord's
limits.

### Settings

| Key | Default | Meaning |
|---|---|---|
| `webhook` | – | Webhook URL from the Discord channel settings (Integrations, Webhooks). Nothing is posted while it is empty. It must be a Discord webhook address as Discord shows it: `https` on `discord.com` or `discordapp.com`, port 443, the path `/api/…/<id>/<token>`, and no query but `thread_id` (a number) and `wait` (`true`/`false`). Anything else is refused. |
| `language` | `en` | `en`, `de`, `cz`, `pl`, `lt`, `tlh`, `sindarin`, `goauld` |
| `printers` | empty | Comma-separated printer names or ids. Empty: every printer. |
| `min_post_interval` | `15` | Minutes at least between two progress posts |
| `time_trigger` | `5` | Minutes after which a progress post is due |
| `progress_step` | `10` | Percent after which a progress post is due |
| `fresh_picture` | `true` | Ask a Buddy3D camera for a new picture first |
| `picture_wait` | `4` | Seconds to wait for that picture |
| `connect_url` | `http://127.0.0.1:8080` | Address of this Connect server, as the extension reaches it |
| `connect_token` | – | Connect API credential with the scope `read`. Empty: the last stored picture is used. |
| `footer` | `Fynnovation` | Text after the date in the footer |

### Permissions

At install Connect shows what the extension asks for:

- `observe` – printer state, telemetry and the event stream,
- `read_storage` – the camera pictures Connect stores,
- egress to `discord.com` and `discordapp.com` – the posts,
- egress to the address in `connect_url` – the camera's current picture, only with `connect_token` set,
- a call to the Buddy3D extension – "take a picture now".

Grant the viewer role on the organization (every printer) or on single printers only. The viewer role on
the organization also lets the extension read every storage of the server.

### Checking it

- `GET /api/v1/modules/com.github.aux.fynnoverse.discordnotify-connect/status` – webhook set, the
  followed printers you may see, last post and last error per printer.
- `POST /api/v1/modules/com.github.aux.fynnoverse.discordnotify-connect/test?printer=<name>` – posts
  the printer's current state now. Only a followed printer you may see. At most one test post every
  10 seconds (for all users together); an earlier one is answered `429` with `Retry-After`. The test
  asks Buddy3D as you, so the fresh picture needs your **operate** right on the Buddy3D extension; without
  it the camera's last picture is used. A stored picture is read as you, the current one with `connect_token`.

### Building

Needs [Go](https://go.dev/dl/) ≥ 1.26.11, Git and `make`:

```sh
make core      # Prusa Connect v0.1.0-beta.3 into .core/ (the SDK)
make check     # go vet and tests
make release   # release/ with module.yaml and the binaries
```

Without `make` (for example in Git Bash on Windows), build by hand. The tag after `--branch` is `CORE_REF` in the
[`Makefile`](Makefile); skip the first line if `.core/` already exists:

```sh
git clone --depth 1 --branch v0.1.0-beta.3 https://github.com/prusa3d/prusa-connect.git .core
mkdir -p release
cp module.yaml openapi.json LICENSE README.md CHANGELOG.md release/
export CGO_ENABLED=0
GOOS=linux GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o release/discord-notify_linux_arm64 .
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o release/discord-notify_linux_amd64 .
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o release/discord-notify_windows_amd64.exe .
```

### License

[GPL-3.0-or-later](LICENSE) © 2026 Fynnoverse.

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
| Kamerabild | ffmpeg auf den RTSP-Stream der Kamera | das aktuelle Kamerabild aus Connect oder das zuletzt gespeicherte (kein ffmpeg) |
| Läuft als | eigenes Programm | Prozess, den Connect startet und stoppt |

Beide bleiben. Wo es kein Connect Local gibt, nimm den Bot.

### Installation

#### Aus dem Plugin Marketplace (empfohlen)

Die [Seite der Erweiterung im Plugin Marketplace](https://plugin-marketplace.prusa3d.com/connect/extensions/com.github.aux.fynnoverse.discordnotify-connect)
öffnen und **Install in Connect Local** wählen. Dein Connect öffnet sich und installiert die Erweiterung, sobald du
bestätigst. Danach in den Einstellungen der Erweiterung den [Webhook](#einstellungen) eintragen.

> [!NOTE]
> Im Marketplace gibt es nur die letzte Version, die **Prusa geprüft hat**. Sie kann älter sein als dieses Repository und
> seine [Releases](https://github.com/Fynnoverse/PrusaDiscordNotify/releases); hier beschriebene Funktionen können dort
> also noch fehlen. Was welche Version gebracht hat, steht im [Changelog](CHANGELOG.md).

#### Von Hand (neuester Stand)

> [!WARNING]
> Die Installation von Hand **geht an der Prüfung durch Prusa vorbei**. Was du aus diesem Repository baust, aus `main`
> genauso wie aus `rc`, ist nicht das Paket, das Prusa für den Marketplace geprüft hat. Du installierst es auf eigenes
> Risiko. Für die geprüfte Version den [Marketplace](#aus-dem-plugin-marketplace-empfohlen) nehmen.

Die GitHub-Releases enthalten den Quellcode, keine fertig gebaute Erweiterung. Du baust sie also selbst, auf dem Server
oder auf einem anderen Rechner.

**1. Quellcode holen.** Nötig sind [Git](https://git-scm.com/downloads) und die Werkzeuge unter [Bauen](#bauen).

```sh
git clone https://github.com/Fynnoverse/PrusaDiscordNotify.git
cd PrusaDiscordNotify/connect-extension
```

**2. Branch wählen.** Nach dem Klonen bist du auf `main`.

| Branch | Was es ist | Dorthin wechseln |
|---|---|---|
| `main` | die letzte Veröffentlichung; die Prüfung durch Prusa kann noch ausstehen | `git switch main` |
| `rc` | Vorabversion (Release Candidate): die nächste Version, neuer, aber weniger getestet, kann Fehler haben | `git switch rc` |

**3. Bauen.** Dabei entsteht der Ordner `release/` (ohne `make` siehe [Bauen](#bauen)):

```sh
make release
```

**4. Auf den Server kopieren.** Nur nötig, wenn du auf einem anderen Rechner gebaut hast; `release/` landet auf dem Server
in deinem Home-Ordner:

```sh
scp -r release BENUTZER@SERVER:
```

**5. Installieren.** Auf dem Server ausführen, in dem Ordner, in dem `release/` liegt. Die erste Zeile liest die Version
aus `release/module.yaml`.

Läuft Connect als systemd-Dienst (`prusa-connect.service`), als Dienst-Benutzer installieren, aus dem Ordner des Dienstes
und mit derselben Konfigurationsdatei, mit der der Dienst startet (`systemctl cat prusa-connect` zeigt sie hinter
`-config`):

```sh
VERSION=$(sed -n 's/^version: *//p' release/module.yaml | tr -d '\r')
sudo rm -rf /tmp/discordnotify-release
sudo cp -r release /tmp/discordnotify-release
sudo chown -R prusa-connect: /tmp/discordnotify-release
cd /var/lib/prusa-connect
sudo -u prusa-connect ./bin/prusa-connect module add github.com/fynnoverse/discordnotify-connect@$VERSION -config /etc/prusa-connect/config.yaml -from /tmp/discordnotify-release -approve
sudo systemctl restart prusa-connect
```

Sonst diese Zeilen ausführen und danach Connect neu starten (unter Windows in Git Bash). Startest du Connect mit
`-config <Datei>`, dieselbe Option hier ergänzen:

```sh
VERSION=$(sed -n 's/^version: *//p' release/module.yaml | tr -d '\r')
prusa-connect module add github.com/fynnoverse/discordnotify-connect@$VERSION -from ./release -approve
```

`-approve` schaltet die Erweiterung ein und erlaubt ihr, was sie anfordert (siehe [Berechtigungen](#berechtigungen)).

**6. Webhook eintragen.** Die Connect-Seite neu laden, die Einstellungen von **Discord Notify** öffnen und deine
Discord-Webhook-Adresse als `webhook` eintragen. Vorher wird nichts gepostet. Alle weiteren Optionen stehen unter
[Einstellungen](#einstellungen).

**Aktualisieren:** im Ordner `connect-extension` den neuen Stand deines Branches holen und neu bauen, dann Schritt 4 und 5
wiederholen. Deine Einstellungen bleiben erhalten. Wenn du auf den Server kopierst, dort vorher das alte `release/` löschen.

```sh
git pull
rm -rf release
make release
```

Hat das Update `CORE_REF` im [`Makefile`](Makefile) geändert, vor dem Bauen den Ordner `.core/` löschen, damit der passende
Quellcode von Prusa Connect geholt wird.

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

**Aktuelles Bild (empfohlen):** Lege in Connect unter **Settings**, **API credentials** einen Zugang mit dem
Umfang `read` an und trage ihn als `connect_token` ein. Die Erweiterung findet die Kamera des Druckers dann
selbst und liest ihr aktuelles Bild aus Connect, egal ob es von einer Buddy3D-Kamera oder einer anderen
stammt. `connect_url` musst du nur ändern, wenn Connect nicht auf Port 8080 desselben Rechners läuft; bei
einer `https`-Adresse muss das Zertifikat gültig sein. Ohne Zugang gibt Connect einer Erweiterung kein
aktuelles Bild, daher geht es nicht ohne.

Die Kamera braucht in Connect ein Standbild. Aus einem RTSP-Stream erzeugt Connect keines: Setze bei einer
RTSP-Kamera `snapshot_url` oder lass die Kamera ihre Bilder an Connect senden.

**Gespeichertes Bild:** Ohne `connect_token`, oder wenn sich das aktuelle Bild nicht lesen lässt (den Grund
nennt das Log einmal), enthält der Post das neueste Bild, das Connect für den Drucker gespeichert hat.
Connect speichert Bilder nur mit eingeschalteter regelmäßiger Aufnahme (`snapshot_every` in den
Kamera-Einstellungen).

Ist `fresh_picture` an und die Erweiterung
[Buddy3D camera](https://github.com/prusa3d/prusa-connect/tree/HEAD/extensions/buddy3d-camera) installiert,
fordert die Erweiterung direkt vor einem Post ein neues Bild an und wartet bis zu `picture_wait` Sekunden.
Ohne Bild geht der Post ohne Bild raus.

Die Erweiterung fragt in eigenem Namen. Connect lässt diesen Aufruf wegen des Buddy3D-Eintrags unter
`calls:` im Manifest durch, den du bei der Installation genehmigst; ein weiteres Recht auf Buddy3D ist nicht
nötig. Scheitert der Aufruf – der calls-Eintrag wurde nicht genehmigt, Buddy3D läuft nicht, kennt die
Kamera nicht oder antwortet mit `403`/`401` –, schreibt die Erweiterung einmal den Grund ins Log und postet
das letzte gespeicherte Bild. Genehmige die Aufrufe der Erweiterung bei der Installation (erneut mit
`-approve` hinzufügen) oder schalte `fresh_picture` aus. Schickt die Kamera ohnehin alle paar Sekunden ein
Bild, braucht es ebenfalls kein frisches: `fresh_picture` ausschalten.

Ein Bild, das sich nicht lesen lässt, hält keinen Post auf: Der Post geht dann ohne Bild raus. Angehängt
wird nur ein vollständiges JPEG von höchstens 8 MiB; ein größeres Bild, ein anderes Format oder ein Bild,
das nicht vollständig gelesen werden konnte, bleibt weg. Ist Discord ein Post zu groß (`413`), wird er
einmal ohne Bild erneut gesendet.

Drucker- und Dateinamen erscheinen so, wie sie geschrieben sind: Discord-Markdown darin wird maskiert, und
ein Post erwähnt niemanden (`@everyone`, `@here`, Nutzer und Rollen bleiben reiner Text). Zu lange Texte
werden auf die Grenzen von Discord gekürzt.

### Einstellungen

| Schlüssel | Standard | Bedeutung |
|---|---|---|
| `webhook` | – | Webhook-URL aus den Discord-Kanaleinstellungen (Integrationen, Webhooks). Solange leer, wird nichts gepostet. Sie muss eine Discord-Webhook-Adresse sein, wie Discord sie anzeigt: `https` auf `discord.com` oder `discordapp.com`, Port 443, der Pfad `/api/…/<ID>/<Token>` und keine Query außer `thread_id` (eine Zahl) und `wait` (`true`/`false`). Alles andere wird abgelehnt. |
| `language` | `en` | `en`, `de`, `cz`, `pl`, `lt`, `tlh`, `sindarin`, `goauld` |
| `printers` | leer | Druckernamen oder IDs, durch Komma getrennt. Leer: alle Drucker. |
| `min_post_interval` | `15` | Mindestens so viele Minuten zwischen zwei Fortschrittsposts |
| `time_trigger` | `5` | Nach so vielen Minuten ist ein Fortschrittspost fällig |
| `progress_step` | `10` | Nach so vielen Prozent ist ein Fortschrittspost fällig |
| `fresh_picture` | `true` | Buddy3D-Kamera vorher um ein neues Bild bitten |
| `picture_wait` | `4` | Sekunden Wartezeit auf dieses Bild |
| `connect_url` | `http://127.0.0.1:8080` | Adresse dieses Connect-Servers, wie die Erweiterung ihn erreicht |
| `connect_token` | – | Connect-API-Zugang mit dem Umfang `read`. Leer: Das zuletzt gespeicherte Bild wird genommen. |
| `footer` | `Fynnovation` | Text nach dem Datum in der Fußzeile |

### Berechtigungen

Bei der Installation zeigt Connect, was die Erweiterung verlangt:

- `observe` – Druckerzustand, Telemetrie und Ereignisstrom,
- `read_storage` – die Kamerabilder, die Connect speichert,
- Verbindungen nach `discord.com` und `discordapp.com` – die Posts,
- Verbindung zur Adresse in `connect_url` – das aktuelle Kamerabild, nur mit gesetztem `connect_token`,
- ein Aufruf der Buddy3D-Erweiterung – „Bild jetzt aufnehmen“.

Gib ihr die Viewer-Rolle auf die Organisation (alle Drucker) oder nur auf einzelne Drucker. Die Viewer-Rolle
auf die Organisation erlaubt ihr auch, alle Speicher des Servers zu lesen.

### Prüfen

- `GET /api/v1/modules/com.github.aux.fynnoverse.discordnotify-connect/status` – Webhook gesetzt,
  verfolgte Drucker, die du sehen darfst, letzter Post und letzter Fehler je Drucker.
- `POST /api/v1/modules/com.github.aux.fynnoverse.discordnotify-connect/test?printer=<Name>` – postet
  den aktuellen Zustand des Druckers sofort. Nur ein verfolgter Drucker, den du sehen darfst. Höchstens
  ein Testpost alle 10 Sekunden (für alle Nutzer zusammen); ein früherer wird mit `429` und `Retry-After`
  beantwortet. Der Test fragt Buddy3D in deinem Namen: Das frische Bild braucht dein Recht **operate**
  auf die Buddy3D-Erweiterung; ohne es wird das letzte Bild der Kamera genommen. Ein gespeichertes Bild
  liest er in deinem Namen, das aktuelle mit `connect_token`.

### Bauen

Benötigt [Go](https://go.dev/dl/) ≥ 1.26.11, Git und `make`:

```sh
make core      # Prusa Connect v0.1.0-beta.3 nach .core/ (das SDK)
make check     # go vet und Tests
make release   # release/ mit module.yaml und den Programmen
```

Ohne `make` (zum Beispiel in Git Bash unter Windows) von Hand bauen. Der Tag hinter `--branch` ist `CORE_REF` im
[`Makefile`](Makefile); die erste Zeile weglassen, wenn es `.core/` schon gibt:

```sh
git clone --depth 1 --branch v0.1.0-beta.3 https://github.com/prusa3d/prusa-connect.git .core
mkdir -p release
cp module.yaml openapi.json LICENSE README.md CHANGELOG.md release/
export CGO_ENABLED=0
GOOS=linux GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o release/discord-notify_linux_arm64 .
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o release/discord-notify_linux_amd64 .
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o release/discord-notify_windows_amd64.exe .
```

### Lizenz

[GPL-3.0-or-later](LICENSE) © 2026 Fynnoverse. Rechtlich verbindlich ist der englische Text.
