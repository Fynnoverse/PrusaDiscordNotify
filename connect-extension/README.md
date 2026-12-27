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

```sh
make core      # Prusa Connect v0.1.0-beta.3 into .core/ (the SDK)
make check     # go vet and tests
make release   # release/ with module.yaml and the binaries
```

Install by hand on the Connect machine:

```sh
cd /var/lib/prusa-connect
sudo -u prusa-connect prusa-connect module add github.com/fynnoverse/discordnotify-connect@0.1.3 -from /path/to/release -approve
```

### Publishing

Releases are published only through GitHub Actions (`../.github/workflows/release.yml`): Prusa's builder builds the
extension from source, signs it and uploads it. A version appears in the marketplace only after Prusa has reviewed it.
One-time setup:

1. Repository `Fynnoverse/PrusaDiscordNotify` must be **public**.
2. Repository settings → Environments → `release`: allow only `main` under *Deployment branches* and store the secret
   `PRUSA_CONNECT_EXTENSION_SIGNING_KEY` there.
3. Marketplace → *Trusted publishing*: an entry for this repository, workflow `release.yml`, environment `release`.
4. Make the check `only-from-rc` required in the branch rules for `main`, then `main` accepts pull requests from `rc` only.

New version, always through the branch `rc` (release candidate):

1. In `rc`: raise `version` in `module.yaml` (a plain `x.y.z`) and add the section `## <version>` to `CHANGELOG.md`.
   Every push to `rc` and every pull request to `main` checks this and builds the extension as a trial
   (`../.github/workflows/rc.yml`), but publishes nothing.
2. Open a pull request from `rc` to `main` and merge it. Only this publishes: `release.yml` publishes the extension to
   the marketplace and then creates the tag `v<version>` with a GitHub release (notes from the changelog). Do not create
   the tag or the release by hand: a version that already has a tag is refused.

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

```sh
make core      # Prusa Connect v0.1.0-beta.3 nach .core/ (das SDK)
make check     # go vet und Tests
make release   # release/ mit module.yaml und den Programmen
```

Von Hand auf dem Connect-Rechner installieren:

```sh
cd /var/lib/prusa-connect
sudo -u prusa-connect prusa-connect module add github.com/fynnoverse/discordnotify-connect@0.1.3 -from /pfad/zu/release -approve
```

### Veröffentlichen

Veröffentlicht wird nur über GitHub Actions (`../.github/workflows/release.yml`): Prusas Builder baut die Erweiterung
aus dem Quellcode, signiert sie und lädt sie hoch. Im Marketplace erscheint eine Version erst, wenn Prusa sie geprüft
hat. Einmalig einrichten:

1. Repository `Fynnoverse/PrusaDiscordNotify` muss **öffentlich** sein.
2. Repository-Einstellungen → Environments → `release`: unter *Deployment branches* nur `main` zulassen und dort das
   Secret `PRUSA_CONNECT_EXTENSION_SIGNING_KEY` hinterlegen.
3. Marketplace → *Trusted publishing*: ein Eintrag für dieses Repository, Workflow `release.yml`, Environment `release`.
4. In den Branch-Regeln für `main` den Check `only-from-rc` als Pflicht setzen, dann nimmt `main` nur Pull Requests von
   `rc` an.

Neue Version, immer über den Branch `rc` (Release Candidate):

1. In `rc`: `version` in `module.yaml` erhöhen (schlichtes `x.y.z`) und den Abschnitt `## <version>` im `CHANGELOG.md`
   ergänzen. Jeder Push auf `rc` und jeder Pull Request nach `main` prüft das und baut die Erweiterung probeweise
   (`../.github/workflows/rc.yml`), veröffentlicht aber nichts.
2. Pull Request von `rc` nach `main` öffnen und mergen. Nur so wird veröffentlicht: `release.yml` veröffentlicht die
   Erweiterung im Marketplace und legt danach den Tag `v<version>` samt GitHub-Release (Notizen aus dem CHANGELOG) an.
   Tag und Release nicht von Hand anlegen: eine Version, deren Tag es schon gibt, wird abgelehnt.

### Lizenz

[GPL-3.0-or-later](LICENSE) © 2026 Fynnoverse. Rechtlich verbindlich ist der englische Text.
